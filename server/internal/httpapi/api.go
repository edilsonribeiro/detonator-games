// Package httpapi is the server's HTTP API: accounts, sessions and device pairing.
// Every error is a stable machine code ({"error":"invalid_login"}); the page translates it.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"mime"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/edilsonribeiro/detonator-games/server/internal/auth"
	"github.com/edilsonribeiro/detonator-games/server/internal/games"
	"github.com/edilsonribeiro/detonator-games/server/internal/live"
	"github.com/edilsonribeiro/detonator-games/server/internal/store"
)

const (
	sessionCookie = "detonator_session"
	sessionTTL    = 30 * 24 * time.Hour
	pairingTTL    = 10 * time.Minute
	pollInterval  = 3 * time.Second
)

var usernameRE = regexp.MustCompile(`^[a-z0-9_-]{3,32}$`)

type Options struct {
	// InsecureCookies drops the Secure flag, for local development over plain HTTP.
	InsecureCookies bool
	// ClientIPHeader names the header a trusted reverse proxy sets with the real client address
	// (for example CF-Connecting-IP). Empty: use the connection's address.
	ClientIPHeader string
	// SourceURL is where this server's source code is published (AGPL section 13).
	SourceURL string
	// Data is the data pack with the games' own names, or nil (answers then carry ids only).
	Data *games.Data
	Now  func() time.Time
}

type Server struct {
	store store.Store
	hub   *live.Hub
	opt   Options

	loginByIP, loginByUser, signupByIP, pairByIP, claimByUser *auth.Limiter
}

func New(st store.Store, opt Options) *Server {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	return &Server{
		store: st, hub: live.NewHub(), opt: opt,
		loginByIP:   auth.NewLimiter(30, 15*time.Minute),
		loginByUser: auth.NewLimiter(10, 15*time.Minute),
		signupByIP:  auth.NewLimiter(10, time.Hour),
		pairByIP:    auth.NewLimiter(20, time.Hour),
		claimByUser: auth.NewLimiter(10, 15*time.Minute),
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok\n")) })
	mux.HandleFunc("GET /v0/about", s.about)
	mux.HandleFunc("POST /v0/signup", s.signup)
	mux.HandleFunc("POST /v0/login", s.login)
	mux.HandleFunc("POST /v0/recover", s.recover)
	mux.HandleFunc("POST /v0/logout", s.logout)
	mux.HandleFunc("GET /v0/me", s.withUser(s.me))
	mux.HandleFunc("GET /v0/devices", s.withUser(s.devices))
	mux.HandleFunc("DELETE /v0/devices/{id}", s.withUser(s.revokeDevice))
	mux.HandleFunc("POST /v0/devices/claim", s.withUser(s.claim))
	mux.HandleFunc("POST /v0/devices/pairings", s.startPairing)
	mux.HandleFunc("POST /v0/devices/pairings/poll", s.pollPairing)
	mux.HandleFunc("GET /v0/device", s.device)
	mux.HandleFunc("GET /v0/devices/{id}/live", s.withUser(s.liveStatus))
	mux.HandleFunc("GET /v0/devices/{id}/state", s.withUser(s.gameState))
	mux.HandleFunc("POST /v0/agent/sync", s.sync)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		mux.ServeHTTP(w, r)
	})
}

// ---- helpers

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

func (s *Server) internal(w http.ResponseWriter, err error) {
	log.Printf("internal error: %v", err)
	writeError(w, http.StatusInternalServerError, "internal")
}

// decode reads a small JSON body. Requiring the JSON content type also blocks cross-site form posts:
// a browser cannot send it to another origin without a CORS preflight, which this server never grants.
func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "json_required")
		return false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request")
		return false
	}
	return true
}

func (s *Server) clientIP(r *http.Request) string {
	if s.opt.ClientIPHeader != "" {
		if v := strings.TrimSpace(strings.Split(r.Header.Get(s.opt.ClientIPHeader), ",")[0]); v != "" {
			return v
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func validPassword(p string) bool {
	n := utf8.RuneCountInString(p)
	return n >= 8 && n <= 128
}

func (s *Server) startSession(ctx context.Context, w http.ResponseWriter, userID int64) error {
	token := auth.NewToken()
	if err := s.store.CreateSession(ctx, auth.HashToken(token), userID, s.opt.Now().Add(sessionTTL)); err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", MaxAge: int(sessionTTL.Seconds()),
		HttpOnly: true, Secure: !s.opt.InsecureCookies, SameSite: http.SameSiteStrictMode})
	return nil
}

func (s *Server) clearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: !s.opt.InsecureCookies, SameSite: http.SameSiteStrictMode})
}

func (s *Server) withUser(next func(http.ResponseWriter, *http.Request, store.User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil || c.Value == "" {
			writeError(w, http.StatusUnauthorized, "not_signed_in")
			return
		}
		u, err := s.store.SessionUser(r.Context(), auth.HashToken(c.Value), s.opt.Now())
		if errors.Is(err, store.ErrNotFound) {
			s.clearSession(w)
			writeError(w, http.StatusUnauthorized, "not_signed_in")
			return
		}
		if err != nil {
			s.internal(w, err)
			return
		}
		next(w, r, u)
	}
}

// ---- accounts

func (s *Server) about(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"name": "detonator-games", "license": "AGPL-3.0", "source": s.opt.SourceURL})
}

type credentials struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (c *credentials) normalize() { c.Username = strings.ToLower(strings.TrimSpace(c.Username)) }

func (s *Server) signup(w http.ResponseWriter, r *http.Request) {
	now, ip := s.opt.Now(), "ip:"+s.clientIP(r)
	if !s.signupByIP.Allow(ip, now) {
		writeError(w, http.StatusTooManyRequests, "too_many_attempts")
		return
	}
	var in credentials
	if !decode(w, r, &in) {
		return
	}
	in.normalize()
	if !usernameRE.MatchString(in.Username) {
		writeError(w, http.StatusBadRequest, "invalid_username")
		return
	}
	if !validPassword(in.Password) {
		writeError(w, http.StatusBadRequest, "invalid_password")
		return
	}
	s.signupByIP.Count(ip, now)
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		s.internal(w, err)
		return
	}
	recovery := auth.NewRecoveryCode()
	u, err := s.store.CreateUser(r.Context(), in.Username, hash, auth.HashToken(auth.NormalizeCode(recovery)), now)
	if errors.Is(err, store.ErrUsernameTaken) {
		writeError(w, http.StatusConflict, "username_taken")
		return
	}
	if err == nil {
		err = s.startSession(r.Context(), w, u.ID)
	}
	if err != nil {
		s.internal(w, err)
		return
	}
	// The recovery code is shown this once and never again.
	writeJSON(w, http.StatusCreated, map[string]string{"username": u.Username, "recovery_code": recovery})
}

// attempt applies the shared login and recovery limits. It returns false after answering 429.
func (s *Server) attempt(w http.ResponseWriter, ip, user string, now time.Time) bool {
	if !s.loginByIP.Allow(ip, now) || !s.loginByUser.Allow(user, now) {
		writeError(w, http.StatusTooManyRequests, "too_many_attempts")
		return false
	}
	return true
}

func (s *Server) failed(ip, user string, now time.Time) {
	s.loginByIP.Count(ip, now)
	s.loginByUser.Count(user, now)
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if !decode(w, r, &in) {
		return
	}
	in.normalize()
	now, ip, key := s.opt.Now(), "ip:"+s.clientIP(r), "user:"+in.Username
	if !s.attempt(w, ip, key, now) {
		return
	}
	u, err := s.store.UserByUsername(r.Context(), in.Username)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.internal(w, err)
		return
	}
	ok := false
	if err == nil {
		ok = auth.VerifyPassword(in.Password, u.PasswordHash)
	} else {
		auth.VerifyDummy(in.Password) // same time and same answer as a wrong password
	}
	if !ok {
		s.failed(ip, key, now)
		writeError(w, http.StatusUnauthorized, "invalid_login")
		return
	}
	s.loginByUser.Reset(key)
	if err := s.startSession(r.Context(), w, u.ID); err != nil {
		s.internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"username": u.Username})
}

func (s *Server) recover(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Username     string `json:"username"`
		RecoveryCode string `json:"recovery_code"`
		NewPassword  string `json:"new_password"`
	}
	if !decode(w, r, &in) {
		return
	}
	in.Username = strings.ToLower(strings.TrimSpace(in.Username))
	if !validPassword(in.NewPassword) {
		writeError(w, http.StatusBadRequest, "invalid_password")
		return
	}
	now, ip, key := s.opt.Now(), "ip:"+s.clientIP(r), "user:"+in.Username
	if !s.attempt(w, ip, key, now) {
		return
	}
	u, err := s.store.UserByUsername(r.Context(), in.Username)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.internal(w, err)
		return
	}
	given := auth.HashToken(auth.NormalizeCode(in.RecoveryCode))
	if err != nil || !auth.SameHash(given, u.RecoveryHash) {
		s.failed(ip, key, now)
		writeError(w, http.StatusUnauthorized, "invalid_recovery")
		return
	}
	hash, err := auth.HashPassword(in.NewPassword)
	if err != nil {
		s.internal(w, err)
		return
	}
	recovery := auth.NewRecoveryCode() // the used code dies; a new one replaces it
	if err := s.store.UpdateCredentials(r.Context(), u.ID, hash, auth.HashToken(auth.NormalizeCode(recovery))); err != nil {
		s.internal(w, err)
		return
	}
	s.loginByUser.Reset(key)
	if err := s.startSession(r.Context(), w, u.ID); err != nil {
		s.internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"username": u.Username, "recovery_code": recovery})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		if err := s.store.DeleteSession(r.Context(), auth.HashToken(c.Value)); err != nil {
			s.internal(w, err)
			return
		}
	}
	s.clearSession(w)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) me(w http.ResponseWriter, _ *http.Request, u store.User) {
	writeJSON(w, http.StatusOK, map[string]string{"username": u.Username})
}

// ---- devices

type deviceJSON struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	CreatedAt string  `json:"created_at"`
	LastSeen  *string `json:"last_seen"`
	Online    bool    `json:"online"`
	Game      *string `json:"game"` // what is running now, when online
}

func toJSON(d store.Device) deviceJSON {
	out := deviceJSON{ID: d.ID, Name: d.Name, CreatedAt: d.CreatedAt.UTC().Format(time.RFC3339)}
	if d.LastSeen != nil {
		t := d.LastSeen.UTC().Format(time.RFC3339)
		out.LastSeen = &t
	}
	return out
}

func (s *Server) devices(w http.ResponseWriter, r *http.Request, u store.User) {
	list, err := s.store.Devices(r.Context(), u.ID)
	if err != nil {
		s.internal(w, err)
		return
	}
	out := make([]deviceJSON, 0, len(list))
	for _, d := range list {
		j := toJSON(d)
		if snap := s.hub.Snapshot(d.ID, s.opt.Now()); snap.Online {
			j.Online = true
			if snap.Game != nil {
				j.Game = &snap.Game.Name
			}
		}
		out = append(out, j)
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": out})
}

func (s *Server) revokeDevice(w http.ResponseWriter, r *http.Request, u store.User) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err == nil {
		err = s.store.RevokeDevice(r.Context(), u.ID, id, s.opt.Now())
	}
	switch {
	case err == nil:
		s.hub.Drop(id) // what a revoked handheld sent is forgotten at once
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, store.ErrNotFound) || errors.Is(err, strconv.ErrSyntax) || errors.Is(err, strconv.ErrRange):
		writeError(w, http.StatusNotFound, "not_found") // someone else's device looks the same as a missing one
	default:
		s.internal(w, err)
	}
}

// Pairing: the handheld shows a code and the person types it on the site, where typing is easy (ADR 0015).

// startPairing is called by the agent. It answers with the code to show and a secret to poll with.
func (s *Server) startPairing(w http.ResponseWriter, r *http.Request) {
	now, ip := s.opt.Now(), "ip:"+s.clientIP(r)
	if !s.pairByIP.Allow(ip, now) {
		writeError(w, http.StatusTooManyRequests, "too_many_attempts")
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = "handheld"
	}
	if utf8.RuneCountInString(name) > 40 {
		writeError(w, http.StatusBadRequest, "invalid_name")
		return
	}
	s.pairByIP.Count(ip, now) // every pairing started counts: they take space until they expire
	code, poll, expires := auth.NewPairingCode(), auth.NewToken(), now.Add(pairingTTL)
	if err := s.store.StartPairing(r.Context(), auth.HashToken(code), auth.HashToken(poll), name, expires); err != nil {
		s.internal(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"code": code[:4] + "-" + code[4:], "poll_token": poll,
		"expires_at": expires.UTC().Format(time.RFC3339), "interval_seconds": int(pollInterval.Seconds())})
}

// claim is called by the signed-in person with the code the handheld is showing.
func (s *Server) claim(w http.ResponseWriter, r *http.Request, u store.User) {
	now, key := s.opt.Now(), "user:"+u.Username
	if !s.claimByUser.Allow(key, now) {
		writeError(w, http.StatusTooManyRequests, "too_many_attempts")
		return
	}
	var in struct {
		Code string `json:"code"`
	}
	if !decode(w, r, &in) {
		return
	}
	name, err := s.store.ClaimPairing(r.Context(), auth.HashToken(auth.NormalizeCode(in.Code)), u.ID, now)
	switch {
	case errors.Is(err, store.ErrNotFound):
		s.claimByUser.Count(key, now) // guessing codes could capture someone else's handheld
		writeError(w, http.StatusBadRequest, "invalid_code")
	case errors.Is(err, store.ErrTooManyDevices):
		writeError(w, http.StatusConflict, "too_many_devices")
	case err != nil:
		s.internal(w, err)
	default:
		writeJSON(w, http.StatusOK, map[string]string{"name": name})
	}
}

// pollPairing is called by the agent until the person claims the code; then it hands out the device token, once.
func (s *Server) pollPairing(w http.ResponseWriter, r *http.Request) {
	var in struct {
		PollToken string `json:"poll_token"`
	}
	if !decode(w, r, &in) {
		return
	}
	token := auth.NewToken()
	d, err := s.store.FinishPairing(r.Context(), auth.HashToken(in.PollToken), auth.HashToken(token), s.opt.Now())
	switch {
	case errors.Is(err, store.ErrPairingPending):
		writeJSON(w, http.StatusAccepted, map[string]string{"status": "pending"})
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "invalid_pairing") // unknown, expired or already finished
	case err != nil:
		s.internal(w, err)
	default:
		// The token is shown this once; the agent stores it.
		writeJSON(w, http.StatusCreated, map[string]any{"device_id": d.ID, "name": d.Name, "token": token})
	}
}

func bearer(r *http.Request) (string, bool) {
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return token, ok && token != ""
}

// deviceFromRequest authenticates an agent by its bearer token.
func (s *Server) deviceFromRequest(r *http.Request) (store.Device, error) {
	token, ok := bearer(r)
	if !ok {
		return store.Device{}, store.ErrNotFound
	}
	return s.store.TouchDevice(r.Context(), auth.HashToken(token), s.opt.Now())
}

// device lets the agent check that its token still works.
func (s *Server) device(w http.ResponseWriter, r *http.Request) {
	d, err := s.deviceFromRequest(r)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusUnauthorized, "invalid_device_token")
		return
	}
	if err != nil {
		s.internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"device_id": d.ID, "name": d.Name})
}
