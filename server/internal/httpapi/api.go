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
	"sync"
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
	// PageInterval is how often an open page is refreshed over server-sent events. Zero: one second.
	PageInterval time.Duration
	Now          func() time.Time
}

type Server struct {
	store store.Store
	hub   *live.Hub
	opt   Options
	site  *site
	// closed ends the open live pages when the server shuts down.
	closed    chan struct{}
	closeOnce sync.Once

	loginByIP, loginByUser, signupByIP, pairByIP, claimByUser *auth.Limiter
}

func New(st store.Store, opt Options) *Server {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.PageInterval <= 0 {
		opt.PageInterval = time.Second
	}
	return &Server{
		store: st, hub: live.NewHub(), opt: opt, site: newSite(), closed: make(chan struct{}),
		loginByIP:   auth.NewLimiter(30, 15*time.Minute),
		loginByUser: auth.NewLimiter(10, 15*time.Minute),
		signupByIP:  auth.NewLimiter(10, time.Hour),
		pairByIP:    auth.NewLimiter(20, time.Hour),
		claimByUser: auth.NewLimiter(10, 15*time.Minute),
	}
}

// Close ends the open live pages, which otherwise never finish. Call it when shutting down.
func (s *Server) Close() { s.closeOnce.Do(func() { close(s.closed) }) }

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
	s.registerSite(mux)
	// Requests that change something must come from this site itself (a browser says so in
	// Sec-Fetch-Site or Origin). Programs that are not browsers, like the agent, send neither and pass.
	guarded := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		guarded.ServeHTTP(w, r)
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

// failure is a refused operation: an HTTP status and a stable code that the page translates.
// The JSON API and the HTML pages share the operations below and differ only in how they answer.
type failure struct {
	status int
	code   string
}

func (s *Server) broken(err error) *failure {
	log.Printf("internal error: %v", err)
	return &failure{http.StatusInternalServerError, "internal"}
}

func normalizeUsername(v string) string { return strings.ToLower(strings.TrimSpace(v)) }

func (s *Server) doSignup(r *http.Request, username, password string) (store.User, string, *failure) {
	now, ip := s.opt.Now(), "ip:"+s.clientIP(r)
	if !s.signupByIP.Allow(ip, now) {
		return store.User{}, "", &failure{http.StatusTooManyRequests, "too_many_attempts"}
	}
	username = normalizeUsername(username)
	if !usernameRE.MatchString(username) {
		return store.User{}, "", &failure{http.StatusBadRequest, "invalid_username"}
	}
	if !validPassword(password) {
		return store.User{}, "", &failure{http.StatusBadRequest, "invalid_password"}
	}
	s.signupByIP.Count(ip, now)
	hash, err := auth.HashPassword(password)
	if err != nil {
		return store.User{}, "", s.broken(err)
	}
	recovery := auth.NewRecoveryCode()
	u, err := s.store.CreateUser(r.Context(), username, hash, auth.HashToken(auth.NormalizeCode(recovery)), now)
	if errors.Is(err, store.ErrUsernameTaken) {
		return store.User{}, "", &failure{http.StatusConflict, "username_taken"}
	}
	if err != nil {
		return store.User{}, "", s.broken(err)
	}
	return u, recovery, nil
}

// attempt applies the shared login and recovery limits.
func (s *Server) attempt(ip, user string, now time.Time) *failure {
	if !s.loginByIP.Allow(ip, now) || !s.loginByUser.Allow(user, now) {
		return &failure{http.StatusTooManyRequests, "too_many_attempts"}
	}
	return nil
}

func (s *Server) failed(ip, user string, now time.Time) {
	s.loginByIP.Count(ip, now)
	s.loginByUser.Count(user, now)
}

func (s *Server) doLogin(r *http.Request, username, password string) (store.User, *failure) {
	username = normalizeUsername(username)
	now, ip, key := s.opt.Now(), "ip:"+s.clientIP(r), "user:"+username
	if f := s.attempt(ip, key, now); f != nil {
		return store.User{}, f
	}
	u, err := s.store.UserByUsername(r.Context(), username)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return store.User{}, s.broken(err)
	}
	ok := false
	if err == nil {
		ok = auth.VerifyPassword(password, u.PasswordHash)
	} else {
		auth.VerifyDummy(password) // same time and same answer as a wrong password
	}
	if !ok {
		s.failed(ip, key, now)
		return store.User{}, &failure{http.StatusUnauthorized, "invalid_login"}
	}
	s.loginByUser.Reset(key)
	return u, nil
}

// doRecover sets a new password with the recovery code and returns the code that replaces it.
func (s *Server) doRecover(r *http.Request, username, code, newPassword string) (store.User, string, *failure) {
	username = normalizeUsername(username)
	if !validPassword(newPassword) {
		return store.User{}, "", &failure{http.StatusBadRequest, "invalid_password"}
	}
	now, ip, key := s.opt.Now(), "ip:"+s.clientIP(r), "user:"+username
	if f := s.attempt(ip, key, now); f != nil {
		return store.User{}, "", f
	}
	u, err := s.store.UserByUsername(r.Context(), username)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return store.User{}, "", s.broken(err)
	}
	given := auth.HashToken(auth.NormalizeCode(code))
	if err != nil || !auth.SameHash(given, u.RecoveryHash) {
		s.failed(ip, key, now)
		return store.User{}, "", &failure{http.StatusUnauthorized, "invalid_recovery"}
	}
	hash, err := auth.HashPassword(newPassword)
	if err != nil {
		return store.User{}, "", s.broken(err)
	}
	recovery := auth.NewRecoveryCode() // the used code dies; a new one replaces it
	if err := s.store.UpdateCredentials(r.Context(), u.ID, hash, auth.HashToken(auth.NormalizeCode(recovery))); err != nil {
		return store.User{}, "", s.broken(err)
	}
	s.loginByUser.Reset(key)
	return u, recovery, nil
}

func (s *Server) signup(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if !decode(w, r, &in) {
		return
	}
	u, recovery, f := s.doSignup(r, in.Username, in.Password)
	if f == nil {
		if err := s.startSession(r.Context(), w, u.ID); err != nil {
			f = s.broken(err)
		}
	}
	if f != nil {
		writeError(w, f.status, f.code)
		return
	}
	// The recovery code is shown this once and never again.
	writeJSON(w, http.StatusCreated, map[string]string{"username": u.Username, "recovery_code": recovery})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if !decode(w, r, &in) {
		return
	}
	u, f := s.doLogin(r, in.Username, in.Password)
	if f == nil {
		if err := s.startSession(r.Context(), w, u.ID); err != nil {
			f = s.broken(err)
		}
	}
	if f != nil {
		writeError(w, f.status, f.code)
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
	u, recovery, f := s.doRecover(r, in.Username, in.RecoveryCode, in.NewPassword)
	if f == nil {
		if err := s.startSession(r.Context(), w, u.ID); err != nil {
			f = s.broken(err)
		}
	}
	if f != nil {
		writeError(w, f.status, f.code)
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

// deviceList is the user's handhelds, with what each is doing now.
func (s *Server) deviceList(r *http.Request, u store.User) ([]deviceJSON, error) {
	list, err := s.store.Devices(r.Context(), u.ID)
	if err != nil {
		return nil, err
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
	return out, nil
}

func (s *Server) devices(w http.ResponseWriter, r *http.Request, u store.User) {
	out, err := s.deviceList(r, u)
	if err != nil {
		s.internal(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"devices": out})
}

// doRevoke removes one of the user's handhelds. Someone else's looks the same as a missing one.
func (s *Server) doRevoke(r *http.Request, u store.User, idText string) *failure {
	id, err := strconv.ParseInt(idText, 10, 64)
	if err == nil {
		err = s.store.RevokeDevice(r.Context(), u.ID, id, s.opt.Now())
	}
	switch {
	case err == nil:
		s.hub.Drop(id) // what a revoked handheld sent is forgotten at once
		return nil
	case errors.Is(err, store.ErrNotFound) || errors.Is(err, strconv.ErrSyntax) || errors.Is(err, strconv.ErrRange):
		return &failure{http.StatusNotFound, "not_found"}
	}
	return s.broken(err)
}

func (s *Server) revokeDevice(w http.ResponseWriter, r *http.Request, u store.User) {
	if f := s.doRevoke(r, u, r.PathValue("id")); f != nil {
		writeError(w, f.status, f.code)
		return
	}
	w.WriteHeader(http.StatusNoContent)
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

// doClaim links the handheld showing this code to the user and returns the handheld's name.
func (s *Server) doClaim(r *http.Request, u store.User, code string) (string, *failure) {
	now, key := s.opt.Now(), "user:"+u.Username
	if !s.claimByUser.Allow(key, now) {
		return "", &failure{http.StatusTooManyRequests, "too_many_attempts"}
	}
	name, err := s.store.ClaimPairing(r.Context(), auth.HashToken(auth.NormalizeCode(code)), u.ID, now)
	switch {
	case errors.Is(err, store.ErrNotFound):
		s.claimByUser.Count(key, now) // guessing codes could capture someone else's handheld
		return "", &failure{http.StatusBadRequest, "invalid_code"}
	case errors.Is(err, store.ErrTooManyDevices):
		return "", &failure{http.StatusConflict, "too_many_devices"}
	case err != nil:
		return "", s.broken(err)
	}
	return name, nil
}

// claim is called by the signed-in person with the code the handheld is showing.
func (s *Server) claim(w http.ResponseWriter, r *http.Request, u store.User) {
	var in struct {
		Code string `json:"code"`
	}
	if !decode(w, r, &in) {
		return
	}
	name, f := s.doClaim(r, u, in.Code)
	if f != nil {
		writeError(w, f.status, f.code)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"name": name})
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
