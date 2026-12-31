package games

import (
	"encoding/json"
	"fmt"
	"os"
)

// Data is a data pack: the names, numbers and maps that belong to the game itself (species, moves, items,
// abilities, base stats, floors). The project ships none: whoever runs a server generates a pack from their
// own copy of the game with detonator-pack and loads it. Without a pack the decoders still work and answer
// with ids; without the newer parts of a pack, only what depends on them is missing.
type Data struct {
	Game      string    `json:"game"`      // the profile the maps belong to; empty when the pack has no maps
	Species   []Species `json:"species"`   // by internal species id
	Moves     []string  `json:"moves"`     // by move id
	Items     []string  `json:"items"`     // by item id
	Abilities []string  `json:"abilities"` // by ability id
	// NationalToInternal maps a Pokédex number to the internal species id.
	NationalToInternal []int `json:"national_to_internal"`

	MoveInfo []MoveInfo                    `json:"move_info,omitempty"`  // by move id
	TypeInfo map[string]map[string]float64 `json:"type_chart,omitempty"` // attack type → defending type → multiplier; 1 is left out
	Maps     map[string]*Map               `json:"maps,omitempty"`       // by "group.number"

	Guide *Guide `json:"-"` // loaded from its own file
}

type Species struct {
	Name      string    `json:"name"`
	Types     []string  `json:"types"`
	BaseStats [6]int    `json:"base_stats"` // HP, Attack, Defense, Speed, Sp. Attack, Sp. Defense
	Growth    string    `json:"growth"`     // FAST, MEDIUM_FAST, MEDIUM_SLOW, SLOW, ERRATIC, FLUCTUATING
	Abilities [2]string `json:"abilities"`
	CatchRate int       `json:"catch_rate,omitempty"`
}

// MoveInfo is what a move does, as the game's own table says.
type MoveInfo struct {
	Effect   int    `json:"effect"`
	Power    int    `json:"power"`
	Type     string `json:"type"`
	Accuracy int    `json:"accuracy"`
	PP       int    `json:"pp"`
}

// Map is one place of the game. Floor has one character per square:
//
//	'#' wall · 'a'..'p' floor at elevation 0..15 · '~' water · 'W' waterfall
//	'^' 'v' '<' '>' a ledge that is only jumped in that direction
type Map struct {
	Name      string       `json:"name"`
	Indoor    bool         `json:"indoor,omitempty"`
	Floor     []string     `json:"floor"`
	Items     []MapItem    `json:"items,omitempty"`
	Exits     []MapExit    `json:"exits,omitempty"`
	Borders   []MapBorder  `json:"borders,omitempty"`
	Obstacles []MapBlocker `json:"obstacles,omitempty"`
}

// MapItem is something to pick up. Flag is the event flag the game sets when it is taken.
type MapItem struct {
	X      int  `json:"x"`
	Y      int  `json:"y"`
	Item   int  `json:"item"`
	Flag   int  `json:"flag"`
	Hidden bool `json:"hidden,omitempty"`
}

type MapExit struct {
	X  int    `json:"x"`
	Y  int    `json:"y"`
	To string `json:"to"` // map key
}

// MapBorder is a side of the map that continues into another map.
type MapBorder struct {
	Side   string `json:"side"` // "up", "down", "left" or "right"
	To     string `json:"to"`
	Offset int    `json:"offset"`
	Length int    `json:"length"`
}

// MapBlocker is something a field move removes: "cut", "rock smash" or "strength".
type MapBlocker struct {
	X    int    `json:"x"`
	Y    int    `json:"y"`
	Kind string `json:"kind"`
	Flag int    `json:"flag,omitempty"`
}

// LoadData reads a data pack file.
func LoadData(path string) (*Data, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var d Data
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(d.Species) == 0 {
		return nil, fmt.Errorf("%s: no species: not a data pack", path)
	}
	for key, m := range d.Maps {
		if m == nil {
			return nil, fmt.Errorf("%s: map %s is empty", path, key)
		}
		for _, row := range m.Floor {
			if len(row) != len(m.Floor[0]) {
				return nil, fmt.Errorf("%s: map %s is not a rectangle", path, key)
			}
		}
	}
	return &d, nil
}

// Library is every data pack and guide the server loaded.
type Library struct {
	packs  []*Data
	guides map[string]*Guide
}

// LoadLibrary reads data packs and guides. A game's own pack is preferred for that game; any pack
// serves the names of the others, because the generation 3 games share their ids.
func LoadLibrary(packs, guides []string) (*Library, error) {
	l := &Library{guides: map[string]*Guide{}}
	for _, path := range packs {
		d, err := LoadData(path)
		if err != nil {
			return nil, err
		}
		l.packs = append(l.packs, d)
	}
	for _, path := range guides {
		g, err := LoadGuide(path)
		if err != nil {
			return nil, err
		}
		if l.guides[g.Game] != nil {
			return nil, fmt.Errorf("%s: a guide for %s was already loaded", path, g.Game)
		}
		l.guides[g.Game] = g
	}
	return l, nil
}

// NewLibrary is a library with the given packs, for tests and tools.
func NewLibrary(packs ...*Data) *Library { return &Library{packs: packs} }

// For is what is known about a game, or nil when nothing was loaded.
func (l *Library) For(profile string) *Data {
	if l == nil {
		return nil
	}
	var out *Data
	for _, d := range l.packs {
		if d.Game == profile {
			out = d
			break
		}
	}
	if out == nil && len(l.packs) > 0 { // names are shared, maps are not
		c := *l.packs[0]
		c.Maps = nil
		out = &c
	}
	if g := l.guides[profile]; g != nil {
		c := Data{}
		if out != nil {
			c = *out
		}
		c.Guide = g
		out = &c
	}
	return out
}

func (d *Data) species(id int) *Species {
	if d == nil || id <= 0 || id >= len(d.Species) {
		return nil
	}
	return &d.Species[id]
}

func (d *Data) moveInfo(id int) *MoveInfo {
	if d == nil || id <= 0 || id >= len(d.MoveInfo) {
		return nil
	}
	return &d.MoveInfo[id]
}

func name(list []string, id int) string {
	if id <= 0 || id >= len(list) {
		return ""
	}
	return list[id]
}

func (d *Data) move(id int) string {
	if d == nil {
		return ""
	}
	return name(d.Moves, id)
}

func (d *Data) item(id int) string {
	if d == nil {
		return ""
	}
	return name(d.Items, id)
}

func (d *Data) ability(id int) string {
	if d == nil {
		return ""
	}
	return name(d.Abilities, id)
}
