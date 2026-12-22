package httpapi

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// fakeAgent speaks the agent side of the protocol in tests.
type fakeAgent struct {
	e       *env
	token   string
	session string
	game    any
}

type reading struct {
	address uint32
	bytes   []byte
}

type watched struct {
	Address uint32 `json:"address"`
	Length  int    `json:"length"`
	EveryMS int    `json:"every_ms"`
}

func syncBody(head obj, readings ...reading) []byte {
	raw, _ := json.Marshal(head)
	body := binary.LittleEndian.AppendUint32(nil, uint32(len(raw)))
	body = append(body, raw...)
	for _, r := range readings {
		body = binary.LittleEndian.AppendUint32(body, r.address)
		body = binary.LittleEndian.AppendUint32(body, uint32(len(r.bytes)))
		body = append(body, r.bytes...)
	}
	return body
}

func (e *env) post(token string, body []byte) (int, []byte) {
	e.t.Helper()
	req, _ := http.NewRequest("POST", e.url+"/v0/agent/sync", bytes.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(res.Body)
	return res.StatusCode, raw
}

// sync sends readings and returns what the server wants read, by address.
func (a *fakeAgent) sync(readings ...reading) map[uint32]watched {
	a.e.t.Helper()
	status, raw := a.e.post(a.token, syncBody(obj{"protocol": 0, "agent": "test", "source": "fake", "session": a.session, "game": a.game}, readings...))
	var reply struct {
		Session    string
		IntervalMS int `json:"interval_ms"`
		Regions    []watched
	}
	if err := json.Unmarshal(raw, &reply); status != 200 || err != nil || reply.Session == "" || reply.Regions == nil || reply.IntervalMS != 1000 {
		a.e.t.Fatalf("sync: %d %s", status, raw)
	}
	a.session = reply.Session
	out := map[uint32]watched{}
	for _, r := range reply.Regions {
		out[r.Address] = r
	}
	return out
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

func pointersTo(sb1, sb2, storage uint32) reading {
	b := make([]byte, 12)
	binary.LittleEndian.PutUint32(b[0:], sb1)
	binary.LittleEndian.PutUint32(b[4:], sb2)
	binary.LittleEndian.PutUint32(b[8:], storage)
	return reading{0x03005008, b}
}

func TestSyncNeedsAValidToken(t *testing.T) {
	e := newEnv(t)
	body := syncBody(obj{"protocol": 0})
	for _, token := range []string{"", "nope"} {
		if status, raw := e.post(token, body); status != 401 {
			t.Fatalf("token %q: %d %s", token, status, raw)
		}
	}
}

func TestSyncFollowsPointersAndBattles(t *testing.T) {
	e := newEnv(t)
	b := e.browser()
	b.signup("ash")
	id, token := b.pairDevice("rg35xx")
	path := "/v0/devices/" + toString(id) + "/live"
	if b.must(200, "GET", path, nil)["online"] != false {
		t.Fatal("online before syncing")
	}

	a := &fakeAgent{e: e, token: token, game: fireRed}
	w := a.sync()
	if len(w) != 4 || w[0x03005008].Length != 12 || w[0x02024284].Length != 600 || w[0x02024284].EveryMS != 1000 {
		t.Fatalf("first watch: %v", w)
	}

	// the save blocks are behind pointers: the answer to the sync that brings them already asks for what they point to
	w = a.sync(pointersTo(0x02025000, 0x02024000, 0x02029000))
	if len(w) != 7 || w[0x02025000].Length != 0x3D68 || w[0x02024000].Length != 0xF24 || w[0x02029000].EveryMS != 10000 {
		t.Fatalf("watch after pointers: %v", w)
	}

	w = a.sync(
		reading{0x02024284, make([]byte, 600)}, // party
		reading{0x02024284, make([]byte, 599)}, // wrong size: ignored
		reading{0x02000000, make([]byte, 600)}, // never asked for: ignored
		reading{0x030030F0 + 0x439, []byte{2}}, // in battle
	)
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
	if w = a.sync(reading{0x030030F0 + 0x439, []byte{0}}); len(w) != 7 {
		t.Fatalf("watch after battle: %v", w)
	}
	w = a.sync(pointersTo(0x02025004, 0x02024000, 0x02029000))
	if _, old := w[0x02025000]; old || w[0x02025004].Length != 0x3D68 {
		t.Fatalf("watch after the save block moved: %v", w)
	}
	if regionsByName(t, b.must(200, "GET", path, nil))["party"]["received_at"] == nil {
		t.Error("party forgotten although its region did not change")
	}

	// the handheld stops syncing: offline after a while, with nothing left to show
	e.now = e.now.Add(11 * time.Second)
	live = b.must(200, "GET", path, nil)
	if live["online"] != false || len(live["regions"].([]any)) != 0 {
		t.Fatalf("still online: %v", live)
	}
	if d := b.must(200, "GET", "/v0/devices", nil)["devices"].([]any)[0].(obj); d["online"] != false || d["game"] != nil {
		t.Fatalf("device list after going away: %v", d)
	}
}

func TestPointersOutsideWorkRAMAreNotFollowed(t *testing.T) {
	e := newEnv(t)
	b := e.browser()
	b.signup("ash")
	_, token := b.pairDevice("rg35xx")
	a := &fakeAgent{e: e, token: token, game: fireRed}
	a.sync()
	// the ROM; a block that would run past the end of RAM; a good one
	w := a.sync(pointersTo(0x08000000, 0x0203FFFF, 0x02029000))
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
	a := &fakeAgent{e: e, token: token, game: obj{"system": "snes", "name": "Some Other Game", "crc32": "00000000"}}

	if w := a.sync(); len(w) != 0 {
		t.Fatalf("unsupported game got %v", w)
	}
	if live := b.must(200, "GET", path, nil); live["profile"] != nil || live["game"].(obj)["name"] != "Some Other Game" {
		t.Fatalf("live: %v", live)
	}
	a.game = nil // nothing running
	if w := a.sync(); len(w) != 0 {
		t.Fatalf("no game got %v", w)
	}
	a.game = fireRed
	a.sync()
	a.sync(reading{0x02024284, make([]byte, 600)})
	a.game = obj{"system": "gba", "name": "Pokemon - Emerald Version (USA, Europe)", "crc32": "1f1c08fb"}
	if w := a.sync(); w[0x03005D8C].Length != 12 {
		t.Fatalf("emerald watch: %v", w)
	}
	live := b.must(200, "GET", path, nil)
	if live["profile"] != "pokemon-emerald" || regionsByName(t, live)["party"]["received_at"] != nil {
		t.Fatalf("memory of the previous game survived: %v", live)
	}
}

func TestBadSyncsAreRefused(t *testing.T) {
	e := newEnv(t)
	b := e.browser()
	b.signup("ash")
	_, token := b.pairDevice("rg35xx")
	good := syncBody(obj{"protocol": 0, "game": fireRed})
	for name, c := range map[string]struct {
		body   []byte
		status int
		code   string
	}{
		"other protocol": {syncBody(obj{"protocol": 99}), 400, "unsupported_protocol"},
		"garbage":        {[]byte("hello"), 400, "bad_request"},
		"cut":            {good[:len(good)-3], 400, "bad_request"},
		"too large":      {append(append([]byte{}, good...), make([]byte, 400*1024)...), 413, "too_large"},
	} {
		status, raw := e.post(token, c.body)
		if status != c.status || !strings.Contains(string(raw), c.code) {
			t.Errorf("%s: %d %s", name, status, raw)
		}
	}
}

func TestRevokedHandheldIsRefusedAndForgotten(t *testing.T) {
	e := newEnv(t)
	ash, misty := e.browser(), e.browser()
	ash.signup("ash")
	misty.signup("misty")
	id, token := ash.pairDevice("rg35xx")
	path := "/v0/devices/" + toString(id)

	a := &fakeAgent{e: e, token: token, game: fireRed}
	a.sync()
	misty.pairDevice("misty-handheld") // having a handheld of her own must not open someone else's
	misty.must(404, "GET", path+"/live", nil)
	e.browser().must(401, "GET", path+"/live", nil)
	if ash.must(200, "GET", path+"/live", nil)["online"] != true {
		t.Fatal("offline while syncing")
	}

	ash.must(204, "DELETE", path, nil)
	if status, _ := e.post(token, syncBody(obj{"protocol": 0, "session": a.session, "game": fireRed})); status != 401 {
		t.Fatalf("revoked handheld synced: %d", status)
	}
	if e.api.hub.Get(int64(id)) != nil {
		t.Error("memory of a revoked handheld was kept")
	}
}

func TestLastSeenFollowsTheSyncs(t *testing.T) {
	e := newEnv(t)
	b := e.browser()
	b.signup("ash")
	_, token := b.pairDevice("rg35xx")
	a := &fakeAgent{e: e, token: token, game: fireRed}
	seen := func() string {
		return b.must(200, "GET", "/v0/devices", nil)["devices"].([]any)[0].(obj)["last_seen"].(string)
	}
	e.now = e.now.Add(time.Hour)
	a.sync()
	first := seen()
	if first != e.now.UTC().Format(time.RFC3339) {
		t.Fatalf("last_seen %s", first)
	}
	e.now = e.now.Add(30 * time.Second)
	a.sync()
	if seen() != first {
		t.Error("last_seen saved more than once a minute")
	}
	e.now = e.now.Add(31 * time.Second)
	a.sync()
	if seen() == first {
		t.Error("last_seen not updated after a minute")
	}
}

func TestGameState(t *testing.T) {
	e := newEnv(t)
	ash, misty := e.browser(), e.browser()
	ash.signup("ash")
	misty.signup("misty")
	id, token := ash.pairDevice("rg35xx")
	misty.pairDevice("misty-handheld")
	path := "/v0/devices/" + toString(id) + "/state"

	if st := ash.must(200, "GET", path, nil); st["online"] != false || st["state"] != nil {
		t.Fatalf("state before syncing: %v", st)
	}
	a := &fakeAgent{e: e, token: token, game: fireRed}
	a.sync()
	a.sync(pointersTo(0x02025000, 0x02024000, 0x02029000))
	if st := ash.must(200, "GET", path, nil); st["online"] != true || st["profile"] != "pokemon-firered" || st["state"] != nil {
		t.Fatalf("state before the save blocks arrive: %v", st)
	}

	saveBlock2 := make([]byte, 0xF24)
	copy(saveBlock2, []byte{0xBB, 0xCD, 0xC2, 0xFF}) // "ASH" in the game's character set
	a.sync(
		reading{0x02025000, make([]byte, 0x3D68)}, reading{0x02024000, saveBlock2},
		reading{0x02024284, make([]byte, 600)}, reading{0x02024029, []byte{0}},
	)
	st := ash.must(200, "GET", path, nil)
	state, _ := st["state"].(obj)
	if state == nil || state["player"].(obj)["name"] != "ASH" || len(state["badges"].([]any)) != 8 || len(state["party"].([]any)) != 0 || state["pc"] != nil {
		t.Fatalf("state: %v", st)
	}

	misty.must(404, "GET", path, nil) // someone else's game
	e.browser().must(401, "GET", path, nil)

	e.now = e.now.Add(11 * time.Second) // the handheld went away: nothing stale is shown
	if st := ash.must(200, "GET", path, nil); st["online"] != false || st["state"] != nil {
		t.Fatalf("state after going offline: %v", st)
	}
}
