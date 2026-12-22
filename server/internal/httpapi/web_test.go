package httpapi

import (
	"bufio"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"
)

// page asks for a page as a browser would and returns the status, the final path and the HTML.
func (b *browser) page(method, path string, form url.Values, headers ...string) (int, string, string) {
	b.e.t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, b.e.url+path, body)
	if err != nil {
		b.e.t.Fatal(err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	resp, err := b.c.Do(req)
	if err != nil {
		b.e.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Request.URL.Path, string(raw)
}

// status asks for a path and does not read the answer, which for a live stream never ends.
func (b *browser) status(path string) int {
	b.e.t.Helper()
	resp, err := b.c.Get(b.e.url + path)
	if err != nil {
		b.e.t.Fatal(err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func (b *browser) see(want int, method, path string, form url.Values, texts ...string) string {
	b.e.t.Helper()
	status, _, html := b.page(method, path, form)
	if status != want {
		b.e.t.Fatalf("%s %s: status %d, want %d\n%s", method, path, status, want, html)
	}
	for _, text := range texts {
		if !strings.Contains(html, text) {
			b.e.t.Fatalf("%s %s: %q is not on the page\n%s", method, path, text, html)
		}
	}
	return html
}

var recoveryRE = regexp.MustCompile(`<p class="code">([^<]+)</p>`)

func TestSiteAccountFlow(t *testing.T) {
	e := newEnv(t)
	b := e.browser()

	if _, path, html := b.page("GET", "/", nil); path != "/login" || !strings.Contains(html, "Sign in") {
		t.Fatalf("a visitor landed on %s", path)
	}
	b.see(400, "POST", "/signup", url.Values{"username": {"a"}, "password": {"correct horse"}}, "3 to 32 characters")
	html := b.see(200, "POST", "/signup", url.Values{"username": {"Ash"}, "password": {"correct horse"}}, "Save your recovery code")
	code := recoveryRE.FindStringSubmatch(html)
	if code == nil {
		t.Fatalf("no recovery code on the page\n%s", html)
	}
	b.see(200, "GET", "/", nil, "Your handhelds", "No handheld yet", ">ash<")
	if _, path, _ := b.page("GET", "/login", nil); path != "/" {
		t.Errorf("someone signed in was shown the sign-in form (%s)", path)
	}

	if _, path, _ := b.page("POST", "/logout", url.Values{}); path != "/login" {
		t.Fatalf("after signing out: %s", path)
	}
	if _, path, _ := b.page("GET", "/", nil); path != "/login" {
		t.Fatalf("signed out, but / answered at %s", path)
	}

	html = b.see(401, "POST", "/login", url.Values{"username": {"ash"}, "password": {"wrong password"}}, "Wrong username or password", `value="ash"`)
	if strings.Contains(html, "wrong password") {
		t.Error("the password was echoed back")
	}
	b.see(409, "POST", "/signup", url.Values{"username": {"ash"}, "password": {"correct horse"}}, "already taken")

	b.see(401, "POST", "/recover", url.Values{"username": {"ash"}, "recovery_code": {"AAAA-BBBB-CCCC-DDDD"}, "new_password": {"another horse"}}, "Wrong username or recovery code")
	html = b.see(200, "POST", "/recover", url.Values{"username": {"ash"}, "recovery_code": {code[1]}, "new_password": {"another horse"}}, "Save your recovery code")
	if next := recoveryRE.FindStringSubmatch(html); next == nil || next[1] == code[1] {
		t.Error("the used recovery code was not replaced")
	}
	b.page("POST", "/logout", url.Values{})
	b.see(401, "POST", "/login", url.Values{"username": {"ash"}, "password": {"correct horse"}})
	if _, path, _ := b.page("POST", "/login", url.Values{"username": {"ash"}, "password": {"another horse"}}); path != "/" {
		t.Fatalf("signing in with the new password ended at %s", path)
	}
}

func TestSiteLanguage(t *testing.T) {
	e := newEnv(t)
	b := e.browser()
	if _, _, html := b.page("GET", "/login", nil, "Accept-Language", "pt-PT,pt;q=0.9,en;q=0.8"); !strings.Contains(html, "Entrar") || !strings.Contains(html, `lang="pt-BR"`) {
		t.Errorf("Portuguese browser:\n%s", html)
	}
	if _, _, html := b.page("GET", "/login", nil, "Accept-Language", "de,fr;q=0.9"); !strings.Contains(html, "Sign in") {
		t.Error("an unsupported language should fall back to English")
	}
	b.see(200, "GET", "/login?lang=pt-BR", nil, "Entrar")
	b.see(200, "GET", "/login", nil, "Entrar") // remembered
	b.see(200, "GET", "/signup?lang=en", nil, "Create account")
	b.see(200, "GET", "/login?lang=xx", nil, "Sign in")
	b.see(401, "POST", "/login?lang=pt-BR", url.Values{"username": {"x"}, "password": {"y"}}, "Usuário ou senha incorretos")
}

func TestEveryLanguageHasEveryText(t *testing.T) {
	st := newSite()
	english := st.texts["en"]
	for lang, texts := range st.texts {
		for key, text := range english {
			other, ok := texts[key]
			if !ok {
				t.Errorf("%s lacks %q", lang, key)
			} else if strings.Count(text, "%") != strings.Count(other, "%") {
				t.Errorf("%s: %q has other placeholders than English", lang, key)
			}
		}
		for key := range texts {
			if _, ok := english[key]; !ok {
				t.Errorf("%s has %q, which English lacks", lang, key)
			}
		}
	}
	// Every key the templates ask for exists.
	raw, _ := webFS.ReadDir("web/templates")
	for _, f := range raw {
		src, _ := webFS.ReadFile("web/templates/" + f.Name())
		for _, m := range regexp.MustCompile(`\.T "([a-z_.]+)"`).FindAllStringSubmatch(string(src), -1) {
			if _, ok := english[m[1]]; !ok {
				t.Errorf("%s asks for %q, which has no text", f.Name(), m[1])
			}
		}
	}
}

func TestSiteHandhelds(t *testing.T) {
	e := newEnv(t)
	ash, misty, agent := e.browser(), e.browser(), e.browser()
	ash.signup("ash")
	misty.signup("misty")

	start := agent.must(201, "POST", "/v0/devices/pairings", obj{"name": `<b>RG35XX</b> & "co"`})
	ash.see(400, "POST", "/devices/claim", url.Values{"code": {"ZZZZ-ZZZZ"}}, "This code is not valid")
	if _, path, _ := ash.page("POST", "/devices/claim", url.Values{"code": {strings.ToLower(start["code"].(string))}}); path != "/" {
		t.Fatalf("claiming ended at %s", path)
	}
	id := toString(agent.must(201, "POST", "/v0/devices/pairings/poll", obj{"poll_token": start["poll_token"]})["device_id"])

	html := ash.see(200, "GET", "/", nil, "&lt;b&gt;RG35XX&lt;/b&gt; &amp; &#34;co&#34;", "never connected", `href="/d/`+id+`"`)
	if strings.Contains(html, "<b>RG35XX") {
		t.Fatal("the handheld's name went onto the page as HTML")
	}
	ash.see(200, "GET", "/d/"+id, nil, "not sending right now")

	// Someone else's handheld looks like one that does not exist, even to someone who has their own.
	misty.pairDevice("misty-handheld")
	misty.see(404, "GET", "/d/"+id, nil, "Not found")
	if got := misty.status("/d/" + id + "/events"); got != 404 {
		t.Errorf("someone else's live stream: %d", got)
	}
	misty.see(404, "POST", "/devices/"+id+"/remove", url.Values{}, "Not found.")
	if _, path, _ := e.browser().page("GET", "/d/"+id, nil); path != "/login" {
		t.Errorf("a visitor reached %s", path)
	}
	ash.see(200, "GET", "/", nil, "RG35XX")

	if _, path, html := ash.page("POST", "/devices/"+id+"/remove", url.Values{}); path != "/" || !strings.Contains(html, "No handheld yet") {
		t.Fatalf("removing: %s\n%s", path, html)
	}
	ash.see(404, "GET", "/d/"+id, nil)
}

func TestSiteRefusesRequestsFromOtherSites(t *testing.T) {
	e := newEnv(t)
	b := e.browser()
	b.signup("ash")
	for _, headers := range [][]string{{"Sec-Fetch-Site", "cross-site"}, {"Origin", "https://evil.example"}} {
		if status, _, _ := b.page("POST", "/logout", url.Values{}, headers...); status != 403 {
			t.Errorf("POST /logout with %v: %d", headers, status)
		}
		if status, _ := b.do("POST", "/v0/devices/claim", obj{"code": "AAAA-AAAA"}, headers...); status != 403 {
			t.Errorf("POST /v0/devices/claim with %v: %d", headers, status)
		}
	}
	b.see(200, "GET", "/", nil, "Your handhelds") // still signed in
	if status, _, _ := b.page("POST", "/logout", url.Values{}, "Sec-Fetch-Site", "same-origin"); status != 200 {
		t.Errorf("the site's own form was refused: %d", status)
	}
}

// stream reads server-sent events.
type stream struct {
	t      *testing.T
	body   io.Closer
	events chan [2]string
}

func (b *browser) stream(path string) *stream {
	b.e.t.Helper()
	resp, err := b.c.Get(b.e.url + path)
	if err != nil {
		b.e.t.Fatal(err)
	}
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "text/event-stream" {
		b.e.t.Fatalf("GET %s: %d %s", path, resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	s := &stream{b.e.t, resp.Body, make(chan [2]string, 64)}
	b.e.t.Cleanup(func() { resp.Body.Close() })
	go func() {
		defer close(s.events)
		var name string
		var data []string
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(nil, 1<<20)
		for sc.Scan() {
			line := sc.Text()
			switch {
			case strings.HasPrefix(line, "event: "):
				name = line[7:]
			case strings.HasPrefix(line, "data: "):
				data = append(data, line[6:])
			case line == "" && name != "":
				s.events <- [2]string{name, strings.Join(data, "\n")}
				name, data = "", nil
			}
		}
	}()
	return s
}

func (s *stream) next() (name, html string) {
	s.t.Helper()
	select {
	case ev, ok := <-s.events:
		if !ok {
			s.t.Fatal("the stream ended")
		}
		return ev[0], ev[1]
	case <-time.After(3 * time.Second):
		s.t.Fatal("no event in 3 seconds")
	}
	return "", ""
}

func (s *stream) quiet(d time.Duration) {
	s.t.Helper()
	select {
	case ev, ok := <-s.events:
		if ok {
			s.t.Fatalf("an event arrived though nothing changed: %s", ev[0])
		}
	case <-time.After(d):
	}
}

func fireRedSaveBlock2(name ...byte) []byte {
	b := make([]byte, 0xF24)
	copy(b, append(name, 0xFF))
	return b
}

func TestDevicePageIsLive(t *testing.T) {
	e := newEnv(t)
	ash := e.browser()
	ash.signup("ash")
	id, token := ash.pairDevice("rg35xx")
	path := "/d/" + toString(id)

	a := &fakeAgent{e: e, token: token, game: fireRed}
	a.sync()
	a.sync(pointersTo(0x02025000, 0x02024000, 0x02029000))
	ash.see(200, "GET", path, nil, "online", "FireRed", "Waiting for the game")
	a.sync(
		reading{0x02025000, make([]byte, 0x3D68)}, reading{0x02024000, fireRedSaveBlock2(0xBB, 0xCD, 0xC2)}, // "ASH"
		reading{0x02024284, make([]byte, 600)}, reading{0x02024029, []byte{0}},
	)
	ash.see(200, "GET", path, nil, "<h1>ASH</h1>", "0/8", "No Pokémon yet", `sse-connect="`+path+`/events"`)

	s := ash.stream(path + "/events")
	seen := map[string]string{}
	for range fragments { // on connecting, every part once
		name, html := s.next()
		seen[name] = html
	}
	if len(seen) != len(fragments) || !strings.Contains(seen["summary"], "<h1>ASH</h1>") || !strings.Contains(seen["party"], "No Pokémon yet") {
		t.Fatalf("first events: %v", seen)
	}
	s.quiet(150 * time.Millisecond) // nothing changed, nothing sent

	a.sync(reading{0x02024000, fireRedSaveBlock2(0xC1, 0xBB, 0xCC, 0xD3)}) // the name is now "GARY"
	if name, html := s.next(); name != "summary" || !strings.Contains(html, "<h1>GARY</h1>") {
		t.Fatalf("after the name changed: %s\n%s", name, html)
	}
	s.quiet(150 * time.Millisecond) // only the part that changed

	e.advance(11 * time.Second) // the handheld went away
	if name, html := s.next(); name != "summary" || !strings.Contains(html, "not sending right now") || strings.Contains(html, "GARY") {
		t.Fatalf("after going offline: %s\n%s", name, html)
	}
}

func TestLiveStreamsAreLimitedAndEndWithTheServer(t *testing.T) {
	e := newEnv(t)
	ash, misty := e.browser(), e.browser()
	ash.signup("ash")
	misty.signup("misty")
	id, _ := ash.pairDevice("rg35xx")
	mistyID, _ := misty.pairDevice("other")
	var open []*stream
	for range maxStreams {
		s := ash.stream("/d/" + toString(id) + "/events")
		s.next()
		open = append(open, s)
	}
	if got := ash.status("/d/" + toString(id) + "/events"); got != 429 {
		t.Fatalf("one stream over the limit: %d", got)
	}
	misty.stream("/d/" + toString(mistyID) + "/events").next() // the limit is per account

	open[0].body.Close()
	deadline := time.Now().Add(3 * time.Second)
	for {
		resp, err := ash.c.Get(e.url + "/d/" + toString(id) + "/events")
		if err == nil {
			resp.Body.Close()
			if resp.StatusCode == 200 {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("closing a stream did not free its place")
		}
		time.Sleep(20 * time.Millisecond)
	}

	e.api.Close()
	for {
		select {
		case _, ok := <-open[1].events:
			if !ok {
				return
			}
		case <-time.After(3 * time.Second):
			t.Fatal("the stream outlived the server's shutdown")
		}
	}
}
