// Package live holds what each connected device is sending right now. Nothing here is stored on disk.
package live

import (
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/edilsonribeiro/detonator-games/server/internal/games"
)

// Protocol is the agent protocol version this server speaks (docs/protocol.md).
const Protocol = 0

// MaxFrame is the largest frame an agent may send: one region of MaxRegion bytes plus its header.
const (
	MaxRegion = 64 * 1024
	MaxFrame  = MaxRegion + 64
)

var ErrProtocol = errors.New("protocol error")

// Hello is the agent's first message, repeated whenever the running game changes.
type Hello struct {
	Type     string      `json:"type"`
	Protocol int         `json:"protocol"`
	Agent    string      `json:"agent"`
	Source   string      `json:"source"`
	Game     *games.Game `json:"game"`
}

type watchRegion struct {
	Address uint32 `json:"address"`
	Length  int    `json:"length"`
	EveryMS int64  `json:"every_ms"`
}

// WatchMessage is the text frame that tells the agent what to read.
func WatchMessage(regions []games.Region) []byte {
	out := struct {
		Type    string        `json:"type"`
		Regions []watchRegion `json:"regions"`
	}{Type: "watch", Regions: make([]watchRegion, 0, len(regions))}
	for _, r := range regions {
		out.Regions = append(out.Regions, watchRegion{r.Address, r.Length, r.Every.Milliseconds()})
	}
	raw, _ := json.Marshal(out)
	return raw
}

// place identifies a region by where it is: both sides key their memory this way, so data
// already sent stays valid when a new watch keeps the same region.
type place struct {
	address uint32
	length  int
}

// Session is one device's live connection.
type Session struct {
	mu       sync.Mutex
	kick     func()
	since    time.Time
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

// refresh recomputes the watch list. It reports whether the list changed, and forgets data of dropped regions.
func (s *Session) refresh() bool {
	var next []games.Region
	if s.profile != nil {
		next = s.profile.Regions(s.memory)
	}
	same := len(next) == len(s.regions)
	for i := 0; same && i < len(next); i++ {
		same = next[i] == s.regions[i]
	}
	if same {
		return false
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
	return true
}

// Hello handles a hello frame and returns the watch to send (always: it also answers "unsupported game").
func (s *Session) Hello(raw []byte) ([]games.Region, error) {
	var h Hello
	if err := json.Unmarshal(raw, &h); err != nil || h.Type != "hello" || h.Protocol != Protocol {
		return nil, ErrProtocol
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.agent, s.source, s.game, s.profile = clip(h.Agent), clip(h.Source), h.Game, nil
	if h.Game != nil {
		g := games.Game{System: clip(h.Game.System), Name: clip(h.Game.Name), CRC32: clip(h.Game.CRC32)}
		s.game, s.profile = &g, games.Lookup(g)
	}
	// a new game: nothing read before is valid
	s.regions, s.data, s.received = nil, map[place][]byte{}, map[place]time.Time{}
	s.refresh()
	return append([]games.Region(nil), s.regions...), nil
}

func clip(v string) string {
	if len(v) > 200 {
		return v[:200]
	}
	return v
}

// Data frame: kind (1) · address (u32 LE) · encoding (0 = raw) · bytes.
const (
	frameData   = 1
	encodingRaw = 0
	dataHeader  = 6
)

// Data handles a binary frame. It returns a new watch when the data changed what should be read.
// Data for a region that is no longer watched is dropped: that is a normal race, not an error.
func (s *Session) Data(frame []byte, now time.Time) ([]games.Region, error) {
	if len(frame) < dataHeader || frame[0] != frameData || frame[5] != encodingRaw {
		return nil, ErrProtocol
	}
	address := uint32(frame[1]) | uint32(frame[2])<<8 | uint32(frame[3])<<16 | uint32(frame[4])<<24
	body := frame[dataHeader:]
	s.mu.Lock()
	defer s.mu.Unlock()
	p := place{address, len(body)}
	watched := false
	for _, r := range s.regions {
		watched = watched || (place{r.Address, r.Length}) == p
	}
	if !watched {
		return nil, nil
	}
	s.data[p] = append([]byte(nil), body...)
	s.received[p] = now
	if s.refresh() {
		return append([]games.Region(nil), s.regions...), nil
	}
	return nil, nil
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
	Online  bool           `json:"online"`
	Since   *time.Time     `json:"since"`
	Agent   string         `json:"agent"`
	Source  string         `json:"source"`
	Game    *games.Game    `json:"game"`
	Profile *string        `json:"profile"`
	Regions []RegionStatus `json:"regions"`
}

func (s *Session) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	since := s.since.UTC()
	out := Snapshot{Online: true, Since: &since, Agent: s.agent, Source: s.source, Game: s.game, Regions: []RegionStatus{}}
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

// Hub tracks the session of each connected device. A device has at most one.
type Hub struct {
	mu       sync.Mutex
	sessions map[int64]*Session
}

func NewHub() *Hub { return &Hub{sessions: map[int64]*Session{}} }

// Attach registers a new connection for the device and disconnects the previous one, if any.
// kick must close the connection; it may be called more than once.
func (h *Hub) Attach(deviceID int64, kick func(), now time.Time) *Session {
	s := &Session{kick: kick, since: now, data: map[place][]byte{}, received: map[place]time.Time{}}
	h.mu.Lock()
	old := h.sessions[deviceID]
	h.sessions[deviceID] = s
	h.mu.Unlock()
	if old != nil {
		old.kick()
	}
	return s
}

// Detach forgets the session when its connection ends (unless a newer one already replaced it).
func (h *Hub) Detach(deviceID int64, s *Session) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.sessions[deviceID] == s {
		delete(h.sessions, deviceID)
	}
}

// Get returns the device's session, or nil when it is offline.
func (h *Hub) Get(deviceID int64) *Session {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.sessions[deviceID]
}

// Kick disconnects a device, for example when it is revoked.
func (h *Hub) Kick(deviceID int64) {
	if s := h.Get(deviceID); s != nil {
		s.kick()
	}
}

// Close disconnects every device.
func (h *Hub) Close() {
	h.mu.Lock()
	all := make([]*Session, 0, len(h.sessions))
	for _, s := range h.sessions {
		all = append(all, s)
	}
	h.mu.Unlock()
	for _, s := range all {
		s.kick()
	}
}
