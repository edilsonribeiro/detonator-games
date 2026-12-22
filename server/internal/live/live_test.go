package live

import (
	"testing"
	"time"
)

func frame(address uint32, n int) []byte {
	f := make([]byte, dataHeader+n)
	f[0] = frameData
	f[1], f[2], f[3], f[4] = byte(address), byte(address>>8), byte(address>>16), byte(address>>24)
	return f
}

// An agent must not be able to make the server keep memory it never asked for.
func TestOnlyWatchedRegionsAreKept(t *testing.T) {
	s := NewHub().Attach(1, func() {}, time.Now())
	if _, err := s.Hello([]byte(`{"type":"hello","protocol":0,"game":{"system":"gba","name":"Pokemon - FireRed Version","crc32":""}}`)); err != nil {
		t.Fatal(err)
	}
	for i := uint32(0); i < 100; i++ {
		if _, err := s.Data(frame(0x02000000+i*4096, 4096), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	s.Data(frame(0x02024284, 599), time.Now()) // right place, wrong size
	if len(s.data) != 0 {
		t.Fatalf("kept %d regions nobody asked for", len(s.data))
	}
	s.Data(frame(0x02024284, 600), time.Now())
	if len(s.data) != 1 || len(s.Memory("party")) != 600 {
		t.Fatalf("party not kept: %d", len(s.data))
	}
}

func TestBeforeHelloNothingIsWatched(t *testing.T) {
	s := NewHub().Attach(1, func() {}, time.Now())
	s.Data(frame(0x02024284, 600), time.Now())
	if len(s.data) != 0 || len(s.Snapshot().Regions) != 0 {
		t.Fatal("data kept before hello")
	}
}

func TestANewConnectionReplacesTheOldOne(t *testing.T) {
	h, kicked := NewHub(), 0
	first := h.Attach(1, func() { kicked++ }, time.Now())
	second := h.Attach(1, func() {}, time.Now())
	if kicked != 1 || h.Get(1) != second {
		t.Fatal("old connection not replaced")
	}
	h.Detach(1, first) // the old connection ending must not remove the new one
	if h.Get(1) != second {
		t.Fatal("new session removed by the old one's cleanup")
	}
	h.Detach(1, second)
	if h.Get(1) != nil {
		t.Fatal("session not removed")
	}
}
