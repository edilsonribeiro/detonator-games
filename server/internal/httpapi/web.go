package httpapi

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"io/fs"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/edilsonribeiro/detonator-games/server/internal/auth"
	"github.com/edilsonribeiro/detonator-games/server/internal/games"
	"github.com/edilsonribeiro/detonator-games/server/internal/live"
	"github.com/edilsonribeiro/detonator-games/server/internal/store"
)

// The site: HTML built here, htmx on the page, and server-sent events for the live parts
// (ADR 0019). The pages call the same operations as the JSON API.

//go:embed web/templates web/static web/locales
var webFS embed.FS

const (
	langCookie = "detonator_lang"
	// maxStreams is how many live pages one account may keep open at once.
	maxStreams = 8
	// keepAlive keeps tunnels and proxies from closing or holding back a quiet stream.
	keepAlive = 15 * time.Second
	// recheck is how often an open stream confirms the session and the handheld are still valid.
	recheck = 30 * time.Second
)

// fragments are the live parts of the device page, in page order.
var fragments = []string{"summary", "story", "battle", "place", "floor", "markers", "party", "team", "bag", "pc"}

type site struct {
	pages   map[string]*template.Template
	texts   map[string]map[string]string
	langs   []string // the first is the default
	static  http.Handler
	mu      sync.Mutex
	streams map[int64]int // open live pages per user
}

func newSite() *site {
	st := &site{pages: map[string]*template.Template{}, texts: map[string]map[string]string{}, streams: map[int64]int{}}
	files, err := fs.Glob(webFS, "web/locales/*.json")
	if err != nil {
		panic(err)
	}
	for _, f := range files {
		raw, _ := webFS.ReadFile(f)
		var m map[string]string
		if err := json.Unmarshal(raw, &m); err != nil {
			panic(fmt.Sprintf("%s: %v", f, err))
		}
		lang := strings.TrimSuffix(strings.TrimPrefix(f, "web/locales/"), ".json")
		st.texts[lang] = m
		if lang == "en" {
			st.langs = append([]string{lang}, st.langs...)
		} else {
			st.langs = append(st.langs, lang)
		}
	}
	funcs := template.FuncMap{
		"join":       strings.Join,
		"half":       func(n int) int { return n / 2 },
		"num":        func(n *int) int { return *n },
		"floorSVG":   floorSVG,
		"markersSVG": markersSVG,
		"fifth":      func(n int) int { return n / 5 },
		"signed":     func(n int) string { return fmt.Sprintf("%+d", n) },
		"count": func(list []bool) (n int) {
			for _, v := range list {
				if v {
					n++
				}
			}
			return n
		},
		// orid shows a name, or the bare id when the server has no data pack.
		"orid": func(name string, id int) string {
			if name != "" {
				return name
			}
			return "#" + strconv.Itoa(id)
		},
	}
	pages, err := fs.Glob(webFS, "web/templates/*.html")
	if err != nil {
		panic(err)
	}
	for _, f := range pages {
		name := strings.TrimSuffix(strings.TrimPrefix(f, "web/templates/"), ".html")
		if name == "layout" || name == "fragments" {
			continue
		}
		st.pages[name] = template.Must(template.New(name).Funcs(funcs).ParseFS(webFS,
			"web/templates/layout.html", "web/templates/fragments.html", f))
	}
	sub, _ := fs.Sub(webFS, "web/static")
	st.static = http.StripPrefix("/static/", http.FileServerFS(sub))
	return st
}

// view is what a template sees.
type view struct {
	Lang     string
	Langs    []string
	User     string
	Source   string
	Error    string
	Notice   string
	Form     map[string]string
	Recovery string
	Devices  []deviceJSON
	Device   store.Device
	Frag     map[string]template.HTML
	Snap     live.Snapshot
	State    any
	P        *games.Pokemon
	B        *games.Battler

	texts, fallback map[string]string
}

// T is the text for a key in the page's language; extra arguments fill its %s and %d.
func (v view) T(key string, args ...any) string {
	text, ok := v.texts[key]
	if !ok {
		if text, ok = v.fallback[key]; !ok {
			return key
		}
	}
	if len(args) > 0 {
		return fmt.Sprintf(text, args...)
	}
	return text
}

// Pick is a guide's text in the page's language.
func (v view) Pick(t games.Text) string { return t.In(v.Lang) }

func (v view) When(at *string) string {
	if at == nil {
		return ""
	}
	t, err := time.Parse(time.RFC3339, *at)
	if err != nil {
		return *at
	}
	return t.UTC().Format("2006-01-02 15:04") + " UTC"
}

func (v view) Mon(p games.Pokemon) view { v.P = &p; return v }
func (v view) Bat(b games.Battler) view { v.B = &b; return v }

// language picks ?lang= (and remembers it), then the cookie, then the browser's preference.
func (s *Server) language(w http.ResponseWriter, r *http.Request) string {
	st := s.site
	match := func(tag string) string {
		tag = strings.ToLower(strings.TrimSpace(tag))
		for _, l := range st.langs {
			if strings.ToLower(l) == tag {
				return l
			}
		}
		for _, l := range st.langs { // "pt" or "pt-PT" is served by "pt-BR"
			if strings.SplitN(strings.ToLower(l), "-", 2)[0] == strings.SplitN(tag, "-", 2)[0] {
				return l
			}
		}
		return ""
	}
	if q := r.URL.Query().Get("lang"); q != "" {
		if l := match(q); l != "" {
			http.SetCookie(w, &http.Cookie{Name: langCookie, Value: l, Path: "/", MaxAge: 365 * 24 * 3600,
				Secure: !s.opt.InsecureCookies, SameSite: http.SameSiteLaxMode})
			return l
		}
	}
	if c, err := r.Cookie(langCookie); err == nil {
		if l := match(c.Value); l != "" {
			return l
		}
	}
	for _, part := range strings.Split(r.Header.Get("Accept-Language"), ",") {
		if l := match(strings.SplitN(part, ";", 2)[0]); l != "" {
			return l
		}
	}
	return st.langs[0]
}

func (s *Server) newView(w http.ResponseWriter, r *http.Request, u *store.User) view {
	lang := s.language(w, r)
	v := view{Lang: lang, Langs: s.site.langs, Source: s.opt.SourceURL, Form: map[string]string{},
		texts: s.site.texts[lang], fallback: s.site.texts[s.site.langs[0]]}
	if u != nil {
		v.User = u.Username
	}
	return v
}

func (s *Server) render(w http.ResponseWriter, status int, page string, v view) {
	var buf bytes.Buffer
	if err := s.site.pages[page].ExecuteTemplate(&buf, "layout", v); err != nil {
		s.internal(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write(buf.Bytes())
}

// currentUser is the signed-in user, or nil.
func (s *Server) currentUser(r *http.Request) (*store.User, error) {
	c, err := r.Cookie(sessionCookie)
	if err != nil || c.Value == "" {
		return nil, nil
	}
	u, err := s.store.SessionUser(r.Context(), auth.HashToken(c.Value), s.opt.Now())
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// page wraps a handler that needs a signed-in user; anyone else goes to the sign-in page.
func (s *Server) page(next func(http.ResponseWriter, *http.Request, store.User)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u, err := s.currentUser(r)
		if err != nil {
			s.internal(w, err)
			return
		}
		if u == nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		next(w, r, *u)
	}
}

// form reads a small HTML form.
func form(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad form", http.StatusBadRequest)
		return false
	}
	return true
}

func (s *Server) registerSite(mux *http.ServeMux) {
	mux.Handle("GET /static/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		s.site.static.ServeHTTP(w, r)
	}))
	mux.HandleFunc("GET /{$}", s.page(s.homePage))
	mux.HandleFunc("GET /login", s.guestPage("login"))
	mux.HandleFunc("POST /login", s.loginForm)
	mux.HandleFunc("GET /signup", s.guestPage("signup"))
	mux.HandleFunc("POST /signup", s.signupForm)
	mux.HandleFunc("GET /recover", s.guestPage("recover"))
	mux.HandleFunc("POST /recover", s.recoverForm)
	mux.HandleFunc("POST /logout", s.logoutForm)
	mux.HandleFunc("POST /devices/claim", s.page(s.claimForm))
	mux.HandleFunc("POST /devices/{id}/remove", s.page(s.removeForm))
	mux.HandleFunc("GET /d/{id}", s.page(s.devicePage))
	mux.HandleFunc("GET /d/{id}/events", s.page(s.deviceEvents))
}

// guestPage shows a form to someone who is not signed in.
func (s *Server) guestPage(name string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if u, _ := s.currentUser(r); u != nil {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		s.render(w, http.StatusOK, name, s.newView(w, r, nil))
	}
}

// refuse shows a form again with the reason it was refused. Passwords are never echoed back.
func (s *Server) refuse(w http.ResponseWriter, r *http.Request, page string, f *failure) {
	v := s.newView(w, r, nil)
	v.Error = v.T("error." + f.code)
	v.Form["username"] = r.PostFormValue("username")
	s.render(w, f.status, page, v)
}

func (s *Server) loginForm(w http.ResponseWriter, r *http.Request) {
	if !form(w, r) {
		return
	}
	u, f := s.doLogin(r, r.PostFormValue("username"), r.PostFormValue("password"))
	if f == nil {
		if err := s.startSession(r.Context(), w, u.ID); err != nil {
			f = s.broken(err)
		}
	}
	if f != nil {
		s.refuse(w, r, "login", f)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// showRecovery shows the recovery code, this once.
func (s *Server) showRecovery(w http.ResponseWriter, r *http.Request, u store.User, code string) {
	v := s.newView(w, r, &u)
	v.Recovery = code
	s.render(w, http.StatusOK, "recovery-code", v)
}

func (s *Server) signupForm(w http.ResponseWriter, r *http.Request) {
	if !form(w, r) {
		return
	}
	u, code, f := s.doSignup(r, r.PostFormValue("username"), r.PostFormValue("password"))
	if f == nil {
		if err := s.startSession(r.Context(), w, u.ID); err != nil {
			f = s.broken(err)
		}
	}
	if f != nil {
		s.refuse(w, r, "signup", f)
		return
	}
	s.showRecovery(w, r, u, code)
}

func (s *Server) recoverForm(w http.ResponseWriter, r *http.Request) {
	if !form(w, r) {
		return
	}
	u, code, f := s.doRecover(r, r.PostFormValue("username"), r.PostFormValue("recovery_code"), r.PostFormValue("new_password"))
	if f == nil {
		if err := s.startSession(r.Context(), w, u.ID); err != nil {
			f = s.broken(err)
		}
	}
	if f != nil {
		s.refuse(w, r, "recover", f)
		return
	}
	s.showRecovery(w, r, u, code)
}

func (s *Server) logoutForm(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
		if err := s.store.DeleteSession(r.Context(), auth.HashToken(c.Value)); err != nil {
			s.internal(w, err)
			return
		}
	}
	s.clearSession(w)
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (s *Server) home(w http.ResponseWriter, r *http.Request, u store.User, status int, f *failure) {
	v := s.newView(w, r, &u)
	var err error
	if v.Devices, err = s.deviceList(r, u); err != nil {
		s.internal(w, err)
		return
	}
	if f != nil {
		v.Error = v.T("error." + f.code)
	}
	s.render(w, status, "home", v)
}

func (s *Server) homePage(w http.ResponseWriter, r *http.Request, u store.User) {
	s.home(w, r, u, http.StatusOK, nil)
}

func (s *Server) claimForm(w http.ResponseWriter, r *http.Request, u store.User) {
	if !form(w, r) {
		return
	}
	if _, f := s.doClaim(r, u, r.PostFormValue("code")); f != nil {
		s.home(w, r, u, f.status, f)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) removeForm(w http.ResponseWriter, r *http.Request, u store.User) {
	if f := s.doRevoke(r, u, r.PathValue("id")); f != nil {
		s.home(w, r, u, f.status, f)
		return
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// owned finds one of the user's handhelds. Someone else's is not found, like a missing one.
func (s *Server) owned(r *http.Request, u store.User) (store.Device, bool, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return store.Device{}, false, nil
	}
	list, err := s.store.Devices(r.Context(), u.ID)
	if err != nil {
		return store.Device{}, false, err
	}
	for _, d := range list {
		if d.ID == id {
			return d, true, nil
		}
	}
	return store.Device{}, false, nil
}

// liveFragments renders the live parts of a handheld's page as they are right now.
func (s *Server) liveFragments(v view, deviceID int64) (map[string]template.HTML, error) {
	now := s.opt.Now()
	v.Snap = s.hub.Snapshot(deviceID, now)
	if sess := s.hub.Get(deviceID); sess != nil {
		v.State = sess.State(s.opt.Library, now)
	}
	out := make(map[string]template.HTML, len(fragments))
	for _, name := range fragments {
		var buf bytes.Buffer
		if err := s.site.pages["device"].ExecuteTemplate(&buf, name, v); err != nil {
			return nil, err
		}
		out[name] = template.HTML(strings.TrimSpace(buf.String()))
	}
	return out, nil
}

func (s *Server) devicePage(w http.ResponseWriter, r *http.Request, u store.User) {
	d, ok, err := s.owned(r, u)
	if err != nil {
		s.internal(w, err)
		return
	}
	v := s.newView(w, r, &u)
	if !ok {
		s.render(w, http.StatusNotFound, "notfound", v)
		return
	}
	v.Device = d
	if v.Frag, err = s.liveFragments(v, d.ID); err != nil {
		s.internal(w, err)
		return
	}
	s.render(w, http.StatusOK, "device", v)
}

// openStream counts a live page against the account's limit.
func (st *site) openStream(userID int64) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.streams[userID] >= maxStreams {
		return false
	}
	st.streams[userID]++
	return true
}

func (st *site) closeStream(userID int64) {
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.streams[userID]--; st.streams[userID] <= 0 {
		delete(st.streams, userID)
	}
}

// deviceEvents is the live channel of a handheld's page: server-sent events, one per part of the
// page, sent only when that part's HTML changed.
func (s *Server) deviceEvents(w http.ResponseWriter, r *http.Request, u store.User) {
	d, ok, err := s.owned(r, u)
	if err != nil {
		s.internal(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusNotFound, "not_found")
		return
	}
	if !s.site.openStream(u.ID) {
		writeError(w, http.StatusTooManyRequests, "too_many_streams")
		return
	}
	defer s.site.closeStream(u.ID)

	rc := http.NewResponseController(w)
	rc.SetWriteDeadline(time.Time{}) // this response has no end
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	v := s.newView(w, r, &u)
	sent := map[string]template.HTML{}
	tick := time.NewTicker(s.opt.PageInterval)
	defer tick.Stop()
	lastWrite, lastCheck := time.Now(), time.Now()
	for first := true; ; first = false {
		if !first {
			select {
			case <-r.Context().Done():
				return
			case <-s.closed:
				return
			case <-tick.C:
			}
		}
		if time.Since(lastCheck) >= recheck { // signed out, or the handheld was removed
			lastCheck = time.Now()
			if cur, err := s.currentUser(r); err != nil || cur == nil || cur.ID != u.ID {
				return
			}
			if _, ok, err := s.owned(r, u); err != nil || !ok {
				return
			}
		}
		frags, err := s.liveFragments(v, d.ID)
		if err != nil {
			return
		}
		var out bytes.Buffer
		for _, name := range fragments {
			if html, seen := sent[name]; seen && html == frags[name] {
				continue
			}
			sent[name] = frags[name]
			fmt.Fprintf(&out, "event: %s\n", name)
			for _, line := range strings.Split(string(frags[name]), "\n") {
				fmt.Fprintf(&out, "data: %s\n", line)
			}
			out.WriteString("\n")
		}
		if out.Len() == 0 && time.Since(lastWrite) >= keepAlive {
			out.WriteString(": keep-alive\n\n")
		}
		if out.Len() > 0 {
			if _, err := w.Write(out.Bytes()); err != nil {
				return
			}
			if err := rc.Flush(); err != nil {
				return
			}
			lastWrite = time.Now()
		}
	}
}
