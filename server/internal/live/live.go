// Package live holds what each device is sending right now. Nothing here is stored on disk.
package live

import (
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/edilsonribeiro/detonator-games/server/internal/games"
)

// Protocol is the agent protocol version this server speaks (docs/protocol.md).
const Protocol = 0

const (
	// MaxRegion is the largest region a device may send.
	MaxRegion = 64 * 1024
	// MaxSync is the largest sync request: what the agent accepts to read (256 KiB) plus headers.
	MaxSync = 320 * 1024
	// Interval is how often a device is asked to sync.
	Interval = time.Second
	// OnlineWindow: a device that synced this recently is online.
	OnlineWindow = 10 * time.Second
	// SessionTTL: memory of a device that stopped syncing is dropped after this long.
	SessionTTL = 5 * time.Minute

	maxHeader = 4096
)

var (
	ErrMalformed = errors.New("malformed sync")
	ErrProtocol  = errors.New("unsupported protocol version")
)

// Head is the JSON header of a sync request.
type Head struct {
	Protocol int         `json:"protocol"`
	Agent    string      `json:"agent"`
	Source   string      `json:"source"`
	Session  string      `json:"session"` // the session the agent believes it is in; empty on its first sync
	Game     *games.Game `json:"game"`    // null when nothing is running
}

// Frame is one region reading inside a sync request.
type Frame struct {
	Address uint32
	Bytes   []byte
}

// ParseSync decodes a sync request body:
// header length (u32 LE) · header JSON · then, per reading: address (u32 LE) · length (u32 LE) · bytes.
func ParseSync(body []byte) (Head, []Frame, error) {
	var head Head
	if len(body) < 4 {
		return head, nil, ErrMalformed
	}
	n := int(binary.LittleEndian.Uint32(body))
	body = body[4:]
	if n > maxHeader || n > len(body) || json.Unmarshal(body[:n], &head) != nil {
		return head, nil, ErrMalformed
	}
	if head.Protocol != Protocol {
		return head, nil, ErrProtocol
	}
	body = body[n:]
	var frames []Frame
	for len(body) > 0 {
		if len(body) < 8 {
			return head, nil, ErrMalformed
		}
		address, length := binary.LittleEndian.Uint32(body), int(binary.LittleEndian.Uint32(body[4:]))
		body = body[8:]
		if length == 0 || length > MaxRegion || length > len(body) {
			return head, nil, ErrMalformed
		}
		frames = append(frames, Frame{address, body[:length]})
		body = body[length:]
	}
	return head, frames, nil
}

// WatchRegion is a region the agent is asked to read.
type WatchRegion struct {
	Address uint32 `json:"address"`
	Length  int    `json:"length"`
	EveryMS int64  `json:"every_ms"`
}

// Reply answers a sync: the only thing the server ever tells an agent is what to read.
type Reply struct {
	Session    string        `json:"session"`
	IntervalMS int64         `json:"interval_ms"`
	Regions    []WatchRegion `json:"regions"`
}

// place identifies a region by where it is: both sides key their memory this way, so data
// already sent stays valid when the watch keeps the same region.
type place struct {
	address uint32
	length  int
}

// Session is what the server knows about a device that is syncing.
type Session struct {
	mu       sync.Mutex
	id       string
	since    time.Time
	last     time.Time
	agent    string
	source   string
	game     *games.Game
	profile  games.Profile
	regions  []games.Region
	data     map[place][]byte
	received map[place]time.Time
}

func (s *Session) memory(name string) []byte {
	for _, r := range s.regions {
		if r.Name == name {
			return s.data[place{r.Address, r.Length}]
		}
	}
	return nil
}

// refresh recomputes the watch list and forgets data of dropped regions.
func (s *Session) refresh() {
	var next []games.Region
	if s.profile != nil {
		next = s.profile.Regions(s.memory)
	}
	keep := make(map[place]bool, len(next))
	for _, r := range next {
		keep[place{r.Address, r.Length}] = true
	}
	for p := range s.data {
		if !keep[p] {
			delete(s.data, p)
			delete(s.received, p)
		}
	}
	s.regions = next
}

func clip(v string) string {
	if len(v) > 200 {
		return v[:200]
	}
	return v
}

func sameGame(a, b *games.Game) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

// setGame starts over with another game (or none): nothing read before is valid.
func (s *Session) setGame(g *games.Game) {
	s.game, s.profile = g, nil
	if g != nil {
		s.profile = games.Lookup(*g)
	}
	s.regions, s.data, s.received = nil, map[place][]byte{}, map[place]time.Time{}
	s.refresh()
}

// store keeps a reading if its region is being watched. Anything else is dropped:
// an agent cannot make the server hold memory it did not ask for.
func (s *Session) store(f Frame, now time.Time) {
	p := place{f.Address, len(f.Bytes)}
	for _, r := range s.regions {
		if (place{r.Address, r.Length}) == p {
			s.data[p] = append([]byte(nil), f.Bytes...)
			s.received[p] = now
			return
		}
	}
}

func (s *Session) reply() Reply {
	out := Reply{Session: s.id, IntervalMS: Interval.Milliseconds(), Regions: make([]WatchRegion, 0, len(s.regions))}
	for _, r := range s.regions {
		out.Regions = append(out.Regions, WatchRegion{r.Address, r.Length, r.Every.Milliseconds()})
	}
	return out
}

// RegionStatus says whether a watched region has arrived. It never exposes game memory.
type RegionStatus struct {
	Name     string     `json:"name"`
	Address  uint32     `json:"address"`
	Length   int        `json:"length"`
	Received *time.Time `json:"received_at"`
}

// Snapshot is a diagnostic view of a session.
type Snapshot struct {
	Online   bool           `json:"online"`
	Since    *time.Time     `json:"since"`
	LastSync *time.Time     `json:"last_sync"`
	Agent    string         `json:"agent"`
	Source   string         `json:"source"`
	Game     *games.Game    `json:"game"`
	Profile  *string        `json:"profile"`
	Regions  []RegionStatus `json:"regions"`
}

// Offline is the snapshot of a device that is not syncing.
func Offline() Snapshot { return Snapshot{Regions: []RegionStatus{}} }

func (s *Session) Snapshot(now time.Time) Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	if now.Sub(s.last) >= OnlineWindow {
		return Offline()
	}
	since, last := s.since.UTC(), s.last.UTC()
	out := Snapshot{Online: true, Since: &since, LastSync: &last, Agent: s.agent, Source: s.source, Game: s.game, Regions: []RegionStatus{}}
	if s.profile != nil {
		id := s.profile.ID()
		out.Profile = &id
	}
	for _, r := range s.regions {
		st := RegionStatus{Name: r.Name, Address: r.Address, Length: r.Length}
		if t, ok := s.received[place{r.Address, r.Length}]; ok {
			t = t.UTC()
			st.Received = &t
		}
		out.Regions = append(out.Regions, st)
	}
	return out
}

// Memory returns a copy of the latest bytes of a region of this session, for the decoders.
func (s *Session) Memory(name string) []byte {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]byte(nil), s.memory(name)...)
}

// State decodes the game's state from what has arrived, or nil when there is nothing to show yet.
func (s *Session) State(lib *games.Library, now time.Time) any {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.profile == nil || now.Sub(s.last) >= OnlineWindow {
		return nil
	}
	return s.profile.State(s.memory, lib.For(s.profile.ID()))
}

// Hub tracks the session of each syncing device. A device has at most one.
type Hub struct {
	mu       sync.Mutex
	sessions map[int64]*Session
	touched  map[int64]time.Time
	purged   time.Time
}

func NewHub() *Hub { return &Hub{sessions: map[int64]*Session{}, touched: map[int64]time.Time{}} }

func newID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// Sync applies one sync request from a device and says what it should read from now on.
//
// The agent only sends what changed, so both sides must agree on what was already sent. The session id
// is that agreement: when the agent's id is not the server's (first sync, server restarted, device idle
// for too long) the server starts a new session and the agent sends everything again.
func (h *Hub) Sync(deviceID int64, head Head, frames []Frame, now time.Time) Reply {
	h.mu.Lock()
	if now.Sub(h.purged) >= time.Minute {
		h.purged = now
		for id, s := range h.sessions {
			s.mu.Lock()
			idle := now.Sub(s.last) >= SessionTTL
			s.mu.Unlock()
			if idle {
				delete(h.sessions, id)
			}
		}
	}
	s := h.sessions[deviceID]
	fresh := s == nil || s.id != head.Session || head.Session == ""
	if fresh {
		s = &Session{id: newID(), since: now}
		h.sessions[deviceID] = s
	}
	h.mu.Unlock()

	s.mu.Lock()
	defer s.mu.Unlock()
	s.last, s.agent, s.source = now, clip(head.Agent), clip(head.Source)
	game := head.Game
	if game != nil {
		game = &games.Game{System: clip(game.System), Name: clip(game.Name), CRC32: clip(game.CRC32)}
	}
	if fresh || !sameGame(game, s.game) {
		s.setGame(game) // readings sent along belong to what the agent thought was being watched
		return s.reply()
	}
	for _, f := range frames {
		s.store(f, now)
	}
	s.refresh() // what arrived may change what to read: that is how pointers are followed
	return s.reply()
}

// Get returns the device's session, or nil when it has none.
func (h *Hub) Get(deviceID int64) *Session {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.sessions[deviceID]
}

// Snapshot is the diagnostic view of a device, online or not.
func (h *Hub) Snapshot(deviceID int64, now time.Time) Snapshot {
	if s := h.Get(deviceID); s != nil {
		return s.Snapshot(now)
	}
	return Offline()
}

// Drop forgets a device, for example when it is revoked.
func (h *Hub) Drop(deviceID int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.sessions, deviceID)
	delete(h.touched, deviceID)
}

// ShouldTouch reports, at most once a minute per device, that its "last seen" should be saved.
// A device syncs every second; writing to the database that often would wear a phone's storage for nothing.
func (h *Hub) ShouldTouch(deviceID int64, now time.Time) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if t, ok := h.touched[deviceID]; ok && now.Sub(t) < time.Minute {
		return false
	}
	h.touched[deviceID] = now
	return true
}
