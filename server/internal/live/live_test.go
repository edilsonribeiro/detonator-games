package live

import (
	"encoding/binary"
	"encoding/json"
	"testing"
	"time"

	"github.com/edilsonribeiro/detonator-games/server/internal/games"
)

var fireRed = &games.Game{System: "gba", Name: "Pokemon - FireRed Version", CRC32: ""}

func bytesOf(n int) []byte { return make([]byte, n) }

func TestParseSync(t *testing.T) {
	head, _ := json.Marshal(Head{Protocol: 0, Source: "x", Game: fireRed})
	body := binary.LittleEndian.AppendUint32(nil, uint32(len(head)))
	body = append(body, head...)
	body = binary.LittleEndian.AppendUint32(body, 0x02024284)
	body = binary.LittleEndian.AppendUint32(body, 3)
	body = append(body, 7, 8, 9)
	h, frames, err := ParseSync(body)
	if err != nil || h.Game.Name != fireRed.Name || len(frames) != 1 || frames[0].Address != 0x02024284 || string(frames[0].Bytes) != "\x07\x08\x09" {
		t.Fatalf("parsed %v %v %v", h, frames, err)
	}
	for name, bad := range map[string][]byte{
		"empty":           {},
		"header too long": binary.LittleEndian.AppendUint32(nil, 9999),
		"not json":        append(binary.LittleEndian.AppendUint32(nil, 2), '{', '{'),
		"cut frame":       body[:len(body)-1],
		"trailing bytes":  append(append([]byte{}, body...), 1, 2, 3),
		"empty region":    append(append([]byte{}, body[:4+len(head)]...), 0, 0, 0, 2, 0, 0, 0, 0),
		"huge region":     append(append([]byte{}, body[:4+len(head)]...), 0, 0, 0, 2, 0xFF, 0xFF, 0xFF, 0x7F),
	} {
		if _, _, err := ParseSync(bad); err != ErrMalformed {
			t.Errorf("%s: %v", name, err)
		}
	}
	old, _ := json.Marshal(Head{Protocol: 99})
	if _, _, err := ParseSync(append(binary.LittleEndian.AppendUint32(nil, uint32(len(old))), old...)); err != ErrProtocol {
		t.Errorf("other protocol: %v", err)
	}
}

// An agent must not be able to make the server keep memory it never asked for.
func TestOnlyWatchedRegionsAreKept(t *testing.T) {
	h, now := NewHub(), time.Now()
	id := h.Sync(1, Head{Game: fireRed}, nil, now).Session
	var junk []Frame
	for i := uint32(0); i < 100; i++ {
		junk = append(junk, Frame{0x02000000 + i*4096, bytesOf(4096)})
	}
	junk = append(junk, Frame{0x02024284, bytesOf(599)}) // right place, wrong size
	h.Sync(1, Head{Session: id, Game: fireRed}, junk, now)
	s := h.Get(1)
	if len(s.data) != 0 {
		t.Fatalf("kept %d regions nobody asked for", len(s.data))
	}
	h.Sync(1, Head{Session: id, Game: fireRed}, []Frame{{0x02024284, bytesOf(600)}}, now)
	if len(s.data) != 1 || len(s.Memory("party")) != 600 {
		t.Fatalf("party not kept: %d", len(s.data))
	}
}

func TestSessionsAgreeOnWhatWasSent(t *testing.T) {
	h, now := NewHub(), time.Now()
	party := []Frame{{0x02024284, bytesOf(600)}}

	// first sync: readings sent along are not trusted, the agent is told its session
	first := h.Sync(1, Head{Game: fireRed}, party, now)
	if first.Session == "" || len(first.Regions) != 4 || len(h.Get(1).Memory("party")) != 0 {
		t.Fatalf("first sync: %+v", first)
	}
	if again := h.Sync(1, Head{Session: first.Session, Game: fireRed}, party, now); again.Session != first.Session || len(h.Get(1).Memory("party")) != 600 {
		t.Fatal("same session did not keep the reading")
	}
	// an agent with another idea of the session (the server restarted, say) starts over
	other := h.Sync(1, Head{Session: "0000000000000000", Game: fireRed}, nil, now)
	if other.Session == first.Session || len(h.Get(1).Memory("party")) != 0 {
		t.Fatal("unknown session did not start over")
	}
	// another game: nothing read before is valid, but the session goes on
	emerald := &games.Game{System: "gba", Name: "Pokemon - Emerald Version", CRC32: ""}
	h.Sync(1, Head{Session: other.Session, Game: fireRed}, party, now)
	changed := h.Sync(1, Head{Session: other.Session, Game: emerald}, party, now)
	if changed.Session != other.Session || len(h.Get(1).data) != 0 || changed.Regions[0].Address != 0x03005D8C {
		t.Fatalf("game change: %+v", changed)
	}
	// nothing running
	if none := h.Sync(1, Head{Session: other.Session}, nil, now); len(none.Regions) != 0 || none.Regions == nil {
		t.Fatalf("no game: %+v", none)
	}
}

func TestOnlineAndForgetting(t *testing.T) {
	h, now := NewHub(), time.Now()
	h.Sync(1, Head{Game: fireRed}, nil, now)
	if !h.Snapshot(1, now.Add(OnlineWindow-time.Second)).Online || h.Snapshot(1, now.Add(OnlineWindow)).Online {
		t.Fatal("online window")
	}
	if h.Snapshot(2, now).Online {
		t.Fatal("unknown device online")
	}
	h.Sync(2, Head{}, nil, now.Add(SessionTTL)) // any sync cleans up idle devices
	if h.Get(1) != nil || h.Get(2) == nil {
		t.Fatal("idle session not forgotten")
	}
	h.Drop(2)
	if h.Get(2) != nil {
		t.Fatal("dropped session still there")
	}
}

func TestLastSeenIsSavedAtMostOnceAMinute(t *testing.T) {
	h, now := NewHub(), time.Now()
	if !h.ShouldTouch(1, now) || h.ShouldTouch(1, now.Add(59*time.Second)) || !h.ShouldTouch(2, now) || !h.ShouldTouch(1, now.Add(time.Minute)) {
		t.Fatal("touch pacing")
	}
}
