package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/edilsonribeiro/detonator-games/server/internal/store"
)

type env struct {
	t     *testing.T
	url   string
	store *store.SQLite
	now   time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	st, err := store.OpenSQLite(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, store: st, now: time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)}
	srv := httptest.NewServer(New(st, Options{InsecureCookies: true, Now: func() time.Time { return e.now }}).Handler())
	t.Cleanup(func() { srv.Close(); st.Close() })
	e.url = srv.URL
	return e
}

// browser is one person's browser: it keeps cookies.
type browser struct {
	e *env
	c *http.Client
}

func (e *env) browser() *browser {
	jar, _ := cookiejar.New(nil)
	return &browser{e, &http.Client{Jar: jar}}
}

func (b *browser) do(method, path string, body any, headers ...string) (int, map[string]any) {
	b.e.t.Helper()
	var rd io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		rd = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, b.e.url+path, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	res, err := b.c.Do(req)
	if err != nil {
		b.e.t.Fatal(err)
	}
	defer res.Body.Close()
	out := map[string]any{}
	json.NewDecoder(res.Body).Decode(&out)
	return res.StatusCode, out
}

func (b *browser) must(want int, method, path string, body any, headers ...string) map[string]any {
	b.e.t.Helper()
	got, out := b.do(method, path, body, headers...)
	if got != want {
		b.e.t.Fatalf("%s %s: status %d, want %d (%v)", method, path, got, want, out)
	}
	return out
}

type obj = map[string]any

func (b *browser) signup(user string) string {
	b.e.t.Helper()
	return b.must(201, "POST", "/v0/signup", obj{"username": user, "password": "correct horse"})["recovery_code"].(string)
}

// pairDevice goes through the whole pairing and returns the device token.
func (b *browser) pairDevice(name string) (id float64, token string) {
	b.e.t.Helper()
	code := b.must(201, "POST", "/v0/pairing-codes", obj{})["code"].(string)
	out := b.e.browser().must(201, "POST", "/v0/devices/pair", obj{"code": code, "name": name})
	return out["device_id"].(float64), out["token"].(string)
}

func TestSignupLoginLogout(t *testing.T) {
	e := newEnv(t)
	b := e.browser()
	if code := b.signup("Ash"); len(code) != 23 {
		t.Fatalf("recovery code %q", code)
	}
	if got := b.must(200, "GET", "/v0/me", nil)["username"]; got != "ash" {
		t.Fatalf("username %v, want it lower-cased", got)
	}
	b.must(204, "POST", "/v0/logout", nil)
	b.must(401, "GET", "/v0/me", nil)

	b.must(401, "POST", "/v0/login", obj{"username": "ash", "password": "wrong horse"})
	b.must(401, "POST", "/v0/login", obj{"username": "nobody", "password": "correct horse"})
	b.must(200, "POST", "/v0/login", obj{"username": " ASH ", "password": "correct horse"})
	b.must(200, "GET", "/v0/me", nil)
}

func TestSignupValidation(t *testing.T) {
	e := newEnv(t)
	b := e.browser()
	b.signup("ash")
	for name, c := range map[string]struct {
		body obj
		code int
		err  string
	}{
		"taken":          {obj{"username": "ASH", "password": "another pass"}, 409, "username_taken"},
		"short username": {obj{"username": "ab", "password": "correct horse"}, 400, "invalid_username"},
		"bad characters": {obj{"username": "ash ketchum", "password": "correct horse"}, 400, "invalid_username"},
		"short password": {obj{"username": "misty", "password": "1234567"}, 400, "invalid_password"},
		"unknown field":  {obj{"username": "misty", "password": "correct horse", "admin": true}, 400, "bad_request"},
	} {
		got, out := e.browser().do("POST", "/v0/signup", c.body)
		if got != c.code || out["error"] != c.err {
			t.Errorf("%s: %d %v, want %d %s", name, got, out, c.code, c.err)
		}
	}
}

func TestPasswordIsNotStored(t *testing.T) {
	e := newEnv(t)
	recovery := e.browser().signup("ash")
	u, err := e.store.UserByUsername(context.Background(), "ash")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(u.PasswordHash, "$argon2id$") || strings.Contains(u.PasswordHash, "correct horse") {
		t.Errorf("password hash %q", u.PasswordHash)
	}
	if strings.Contains(u.RecoveryHash, strings.ReplaceAll(recovery, "-", "")) {
		t.Error("recovery code stored in the clear")
	}
}

func TestFormPostIsRejected(t *testing.T) {
	e := newEnv(t)
	res, err := http.Post(e.url+"/v0/signup", "application/x-www-form-urlencoded", strings.NewReader("username=ash&password=correct+horse"))
	if err != nil {
		t.Fatal(err)
	}
	if res.StatusCode != 415 {
		t.Fatalf("status %d, want 415", res.StatusCode)
	}
}

func TestLoginRateLimit(t *testing.T) {
	e := newEnv(t)
	b := e.browser()
	b.signup("ash")
	for i := 0; i < 10; i++ {
		b.must(401, "POST", "/v0/login", obj{"username": "ash", "password": "wrong horse"})
	}
	// blocked even with the right password, and other accounts are not affected
	b.must(429, "POST", "/v0/login", obj{"username": "ash", "password": "correct horse"})
	e.browser().signup("misty")
	e.browser().must(200, "POST", "/v0/login", obj{"username": "misty", "password": "correct horse"})
	e.now = e.now.Add(16 * time.Minute)
	b.must(200, "POST", "/v0/login", obj{"username": "ash", "password": "correct horse"})
}

func TestSessionExpires(t *testing.T) {
	e := newEnv(t)
	b := e.browser()
	b.signup("ash")
	e.now = e.now.Add(sessionTTL + time.Minute)
	b.must(401, "GET", "/v0/me", nil)
}

func TestRecovery(t *testing.T) {
	e := newEnv(t)
	old := e.browser()
	recovery := old.signup("ash")
	b := e.browser()
	b.must(401, "POST", "/v0/recover", obj{"username": "ash", "recovery_code": "AAAAA-AAAAA-AAAAA-AAAAA", "new_password": "brand new pass"})
	b.must(401, "POST", "/v0/recover", obj{"username": "nobody", "recovery_code": recovery, "new_password": "brand new pass"})
	// typed in lower case and without dashes still works
	typed := strings.ToLower(strings.ReplaceAll(recovery, "-", " "))
	next := b.must(200, "POST", "/v0/recover", obj{"username": "ash", "recovery_code": typed, "new_password": "brand new pass"})["recovery_code"]
	if next == recovery {
		t.Error("recovery code was not replaced")
	}
	b.must(200, "GET", "/v0/me", nil)
	old.must(401, "GET", "/v0/me", nil) // signed out everywhere else
	b.must(401, "POST", "/v0/login", obj{"username": "ash", "password": "correct horse"})
	b.must(200, "POST", "/v0/login", obj{"username": "ash", "password": "brand new pass"})
	b.must(401, "POST", "/v0/recover", obj{"username": "ash", "recovery_code": recovery, "new_password": "third password"})
}

func TestPairing(t *testing.T) {
	e := newEnv(t)
	b := e.browser()
	b.signup("ash")
	agent := e.browser()
	e.browser().must(401, "POST", "/v0/pairing-codes", obj{})

	code := b.must(201, "POST", "/v0/pairing-codes", obj{})["code"].(string)
	agent.must(400, "POST", "/v0/devices/pair", obj{"code": "ZZZZZZZZ", "name": "rg35xx"})
	typed := strings.ToLower(code[:4] + "-" + code[4:])
	out := agent.must(201, "POST", "/v0/devices/pair", obj{"code": typed, "name": "rg35xx"})
	token := out["token"].(string)
	agent.must(400, "POST", "/v0/devices/pair", obj{"code": code, "name": "again"}) // single use

	agent.must(200, "GET", "/v0/device", nil, "Authorization", "Bearer "+token)
	agent.must(401, "GET", "/v0/device", nil, "Authorization", "Bearer "+token+"x")
	agent.must(401, "GET", "/v0/device", nil)

	devices := b.must(200, "GET", "/v0/devices", nil)["devices"].([]any)
	if len(devices) != 1 || devices[0].(obj)["name"] != "rg35xx" || devices[0].(obj)["last_seen"] == nil {
		t.Fatalf("devices: %v", devices)
	}
	if strings.Contains(strings.ToLower(toString(devices)), "token") {
		t.Error("device list leaks the token")
	}

	// a new code replaces the pending one, and codes expire
	first := b.must(201, "POST", "/v0/pairing-codes", obj{})["code"]
	second := b.must(201, "POST", "/v0/pairing-codes", obj{})["code"]
	agent.must(400, "POST", "/v0/devices/pair", obj{"code": first})
	e.now = e.now.Add(pairingTTL + time.Second)
	agent.must(400, "POST", "/v0/devices/pair", obj{"code": second})
}

func toString(v any) string { raw, _ := json.Marshal(v); return string(raw) }

func TestEachAccountSeesOnlyItsDevices(t *testing.T) {
	e := newEnv(t)
	ash, misty := e.browser(), e.browser()
	ash.signup("ash")
	misty.signup("misty")
	id, token := ash.pairDevice("ash-handheld")

	if d := misty.must(200, "GET", "/v0/devices", nil)["devices"].([]any); len(d) != 0 {
		t.Fatalf("misty sees %v", d)
	}
	path := "/v0/devices/" + toString(id)
	misty.must(404, "DELETE", path, nil)
	e.browser().must(401, "DELETE", path, nil)
	e.browser().must(200, "GET", "/v0/device", nil, "Authorization", "Bearer "+token) // still paired

	ash.must(204, "DELETE", path, nil)
	e.browser().must(401, "GET", "/v0/device", nil, "Authorization", "Bearer "+token)
	ash.must(404, "DELETE", path, nil)
	ash.must(404, "DELETE", "/v0/devices/abc", nil)
}

func TestDeviceLimit(t *testing.T) {
	e := newEnv(t)
	b := e.browser()
	b.signup("ash")
	st := e.store
	u, _ := st.UserByUsername(context.Background(), "ash")
	for i := 0; i < store.MaxDevicesPerUser; i++ {
		st.CreatePairingCode(context.Background(), "h", u.ID, e.now.Add(time.Minute))
		if _, err := st.PairDevice(context.Background(), "h", "d", toString(i), e.now); err != nil {
			t.Fatal(err)
		}
	}
	code := b.must(201, "POST", "/v0/pairing-codes", obj{})["code"]
	e.browser().must(409, "POST", "/v0/devices/pair", obj{"code": code})
}

func TestCookieIsHardened(t *testing.T) {
	st, err := store.OpenSQLite(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/v0/signup", strings.NewReader(`{"username":"ash","password":"correct horse"}`))
	req.Header.Set("Content-Type", "application/json")
	New(st, Options{}).Handler().ServeHTTP(rec, req)
	cookies := rec.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies: %v (status %d)", cookies, rec.Code)
	}
	c := cookies[0]
	if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteStrictMode {
		t.Errorf("cookie not hardened: %+v", c)
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("response with a secret may be cached")
	}
}
