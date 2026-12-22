package httpapi

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// fakeAgent speaks the agent side of the protocol in tests.
type fakeAgent struct {
	t *testing.T
	c *websocket.Conn
}

func (e *env) dial(token string) (*websocket.Conn, *http.Response, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return websocket.Dial(ctx, "ws"+strings.TrimPrefix(e.url, "http")+"/v0/agent",
		&websocket.DialOptions{HTTPHeader: http.Header{"Authorization": {"Bearer " + token}}})
}

func (e *env) agent(token string) *fakeAgent {
	e.t.Helper()
	c, _, err := e.dial(token)
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() { c.CloseNow() })
	return &fakeAgent{e.t, c}
}

func (a *fakeAgent) ctx() context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	a.t.Cleanup(cancel)
	return ctx
}

func (a *fakeAgent) hello(game any) {
	a.t.Helper()
	raw, _ := json.Marshal(obj{"type": "hello", "protocol": 0, "agent": "test", "source": "fake", "game": game})
	if err := a.c.Write(a.ctx(), websocket.MessageText, raw); err != nil {
		a.t.Fatal(err)
	}
}

type watched struct {
	Address uint32 `json:"address"`
	Length  int    `json:"length"`
	EveryMS int    `json:"every_ms"`
}

func (a *fakeAgent) watch() map[uint32]watched {
	a.t.Helper()
	kind, raw, err := a.c.Read(a.ctx())
	if err != nil || kind != websocket.MessageText {
		a.t.Fatalf("reading watch: %v %v", kind, err)
	}
	var m struct {
		Type    string
		Regions []watched
	}
	if err := json.Unmarshal(raw, &m); err != nil || m.Type != "watch" || m.Regions == nil {
		a.t.Fatalf("not a watch: %s", raw)
	}
	out := map[uint32]watched{}
	for _, r := range m.Regions {
		out[r.Address] = r
	}
	return out
}

func (a *fakeAgent) data(address uint32, body []byte) {
	a.t.Helper()
	frame := append([]byte{1, 0, 0, 0, 0, 0}, body...)
	binary.LittleEndian.PutUint32(frame[1:], address)
	if err := a.c.Write(a.ctx(), websocket.MessageBinary, frame); err != nil {
		a.t.Fatal(err)
	}
}

// closed waits for the server to close the connection.
func (a *fakeAgent) closed() {
	a.t.Helper()
	ctx := a.ctx()
	if _, _, err := a.c.Read(ctx); err == nil || ctx.Err() != nil {
		a.t.Fatalf("connection still open (%v)", err)
	}
}

var fireRed = obj{"system": "gba", "name": "Pokemon - FireRed Version (USA, Europe) (Rev 1)", "crc32": "84ee4776"}

func regionsByName(t *testing.T, live obj) map[string]obj {
	t.Helper()
	out := map[string]obj{}
	for _, r := range live["regions"].([]any) {
		out[r.(obj)["name"].(string)] = r.(obj)
	}
	return out
}

func TestAgentNeedsAValidToken(t *testing.T) {
	e := newEnv(t)
	for _, token := range []string{"", "nope"} {
		_, res, err := e.dial(token)
		if err == nil || res == nil || res.StatusCode != 401 {
			t.Fatalf("token %q: %v %v", token, res, err)
		}
	}
}

func TestLiveFollowsPointersAndBattles(t *testing.T) {
	e := newEnv(t)
	b := e.browser()
	b.signup("ash")
	id, token := b.pairDevice("rg35xx")
	path := "/v0/devices/" + toString(id) + "/live"
	if b.must(200, "GET", path, nil)["online"] != false {
		t.Fatal("online before connecting")
	}

	a := e.agent(token)
	a.hello(fireRed)
	w := a.watch()
	if len(w) != 4 || w[0x03005008].Length != 12 || w[0x02024284].Length != 600 || w[0x02024284].EveryMS != 1000 {
		t.Fatalf("first watch: %v", w)
	}

	// the save blocks are behind pointers: once the pointers arrive, the server asks for what they point to
	pointers := make([]byte, 12)
	binary.LittleEndian.PutUint32(pointers[0:], 0x02025000)
	binary.LittleEndian.PutUint32(pointers[4:], 0x02024000)
	binary.LittleEndian.PutUint32(pointers[8:], 0x02029000)
	a.data(0x03005008, pointers)
	w = a.watch()
	if len(w) != 7 || w[0x02025000].Length != 0x3D68 || w[0x02024000].Length != 0xF24 || w[0x02029000].EveryMS != 10000 {
		t.Fatalf("watch after pointers: %v", w)
	}

	a.data(0x02024284, make([]byte, 600)) // party
	a.data(0x02024284, make([]byte, 599)) // wrong size: ignored
	a.data(0x02000000, make([]byte, 600)) // never asked for: ignored
	a.data(0x030030F0+0x439, []byte{2})   // in battle
	w = a.watch()
	if len(w) != 11 || w[0x02023BE4].Length != 0x58*4 {
		t.Fatalf("watch in battle: %v", w)
	}

	live := b.must(200, "GET", path, nil)
	regions := regionsByName(t, live)
	if live["online"] != true || live["profile"] != "pokemon-firered" || live["source"] != "fake" || len(regions) != 11 {
		t.Fatalf("live: %v", live)
	}
	if regions["party"]["received_at"] == nil || regions["saveblock1"]["received_at"] != nil {
		t.Fatalf("received marks: %v", regions)
	}
	if raw := toString(live); strings.Contains(raw, "data") || strings.Contains(raw, "bytes") {
		t.Error("live status exposes memory")
	}
	devices := b.must(200, "GET", "/v0/devices", nil)["devices"].([]any)
	if d := devices[0].(obj); d["online"] != true || !strings.Contains(d["game"].(string), "FireRed") {
		t.Fatalf("device list: %v", d)
	}

	// the battle ends and the save blocks move: old regions are dropped, the party is kept
	a.data(0x030030F0+0x439, []byte{0})
	if w = a.watch(); len(w) != 7 {
		t.Fatalf("watch after battle: %v", w)
	}
	binary.LittleEndian.PutUint32(pointers[0:], 0x02025004)
	a.data(0x03005008, pointers)
	w = a.watch()
	if _, old := w[0x02025000]; old || w[0x02025004].Length != 0x3D68 {
		t.Fatalf("watch after the save block moved: %v", w)
	}
	regions = regionsByName(t, b.must(200, "GET", path, nil))
	if regions["party"]["received_at"] == nil {
		t.Error("party forgotten although its region did not change")
	}
}

func TestPointersOutsideWorkRAMAreNotFollowed(t *testing.T) {
	e := newEnv(t)
	b := e.browser()
	b.signup("ash")
	_, token := b.pairDevice("rg35xx")
	a := e.agent(token)
	a.hello(fireRed)
	a.watch()
	pointers := make([]byte, 12)
	binary.LittleEndian.PutUint32(pointers[0:], 0x08000000) // the ROM
	binary.LittleEndian.PutUint32(pointers[4:], 0x0203FFFF) // would run past the end of RAM
	binary.LittleEndian.PutUint32(pointers[8:], 0x02029000)
	a.data(0x03005008, pointers)
	w := a.watch()
	if _, ok := w[0x02029000]; len(w) != 5 || !ok {
		t.Fatalf("watch: %v", w)
	}
}

func TestUnsupportedGameAndGameChange(t *testing.T) {
	e := newEnv(t)
	b := e.browser()
	b.signup("ash")
	id, token := b.pairDevice("rg35xx")
	path := "/v0/devices/" + toString(id) + "/live"
	a := e.agent(token)

	a.hello(obj{"system": "snes", "name": "Some Other Game", "crc32": "00000000"})
	if w := a.watch(); len(w) != 0 {
		t.Fatalf("unsupported game got %v", w)
	}
	if live := b.must(200, "GET", path, nil); live["profile"] != nil || live["game"].(obj)["name"] != "Some Other Game" {
		t.Fatalf("live: %v", live)
	}
	a.hello(nil) // nothing running
	if w := a.watch(); len(w) != 0 {
		t.Fatalf("no game got %v", w)
	}
	a.hello(fireRed)
	a.watch()
	a.data(0x02024284, make([]byte, 600))
	a.hello(obj{"system": "gba", "name": "Pokemon - Emerald Version (USA, Europe)", "crc32": "1f1c08fb"})
	if w := a.watch(); w[0x03005D8C].Length != 12 {
		t.Fatalf("emerald watch: %v", w)
	}
	live := b.must(200, "GET", path, nil)
	if live["profile"] != "pokemon-emerald" || regionsByName(t, live)["party"]["received_at"] != nil {
		t.Fatalf("memory of the previous game survived: %v", live)
	}
}

func TestProtocolErrorsCloseTheConnection(t *testing.T) {
	e := newEnv(t)
	b := e.browser()
	b.signup("ash")
	_, token := b.pairDevice("rg35xx")

	a := e.agent(token)
	a.data(0x02024284, make([]byte, 600)) // data before hello
	a.closed()

	a = e.agent(token)
	a.c.Write(a.ctx(), websocket.MessageText, []byte(`{"type":"hello","protocol":99}`))
	a.closed()

	a = e.agent(token)
	a.hello(fireRed)
	a.watch()
	a.c.Write(a.ctx(), websocket.MessageBinary, append([]byte{1, 0x84, 0x42, 0x02, 0x02, 7}, make([]byte, 600)...)) // unknown encoding
	a.closed()

	a = e.agent(token)
	a.hello(fireRed)
	a.watch()
	a.c.Write(a.ctx(), websocket.MessageBinary, make([]byte, 200*1024)) // over the frame limit
	a.closed()
}

func TestRevokeAndReconnect(t *testing.T) {
	e := newEnv(t)
	ash, misty := e.browser(), e.browser()
	ash.signup("ash")
	misty.signup("misty")
	id, token := ash.pairDevice("rg35xx")
	path := "/v0/devices/" + toString(id)

	first := e.agent(token)
	first.hello(fireRed)
	first.watch()
	misty.pairDevice("misty-handheld") // having a handheld of her own must not open someone else's
	misty.must(404, "GET", path+"/live", nil)
	e.browser().must(401, "GET", path+"/live", nil)

	second := e.agent(token) // the handheld reconnects: the old connection is dropped
	second.hello(fireRed)
	second.watch()
	first.closed()
	if ash.must(200, "GET", path+"/live", nil)["online"] != true {
		t.Fatal("offline after reconnecting")
	}

	ash.must(204, "DELETE", path, nil)
	second.closed()
	if _, res, err := e.dial(token); err == nil || res.StatusCode != 401 {
		t.Fatalf("revoked handheld connected: %v", err)
	}
}
