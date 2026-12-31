package games

import (
	"encoding/json"
	"fmt"
	"os"
)

// Text is one text in several languages, by language tag ("en", "pt-BR").
type Text map[string]string

// In picks a language, then English, then whatever there is.
func (t Text) In(lang string) string {
	if s, ok := t[lang]; ok {
		return s
	}
	if s, ok := t["en"]; ok {
		return s
	}
	best := ""
	for l := range t {
		if best == "" || l < best {
			best = l
		}
	}
	return t[best]
}

// Guide is what someone wrote about a game: the steps of the story and a team with its moves.
// It is optional and loaded from its own file (docs/guides.md).
type Guide struct {
	Game  string      `json:"game"` // profile id
	Steps []GuideStep `json:"steps"`
	Done  Text        `json:"finished"` // shown when every step is done
	Team  []Build     `json:"team"`
}

// GuideStep is done when any of Done holds, and only shown when all of If hold.
type GuideStep struct {
	Text Text        `json:"text"`
	Done []Condition `json:"done"`
	If   []Condition `json:"if"`
}

// Condition is one fact about the save. Exactly one of Flag, Badge, Item and Var is set.
type Condition struct {
	Flag  *int   `json:"flag"`
	Badge int    `json:"badge"` // 1 to 8
	Item  int    `json:"item"`  // carried in the bag
	Var   *int   `json:"var"`   // 0x4000 and up, compared with Value
	Op    string `json:"op"`    // "==", "!=", ">=" or "<"
	Value int    `json:"value"`
}

type Build struct {
	Species []int       `json:"species"` // the whole family, internal ids; the last is the final form
	Role    Text        `json:"role"`
	Where   Text        `json:"where"`
	Evolves Text        `json:"evolves"`
	Natures []string    `json:"natures"`
	Moves   []BuildMove `json:"moves"`
	Tip     Text        `json:"tip"`
}

type BuildMove struct {
	Move int  `json:"move"`
	From Text `json:"from"`
}

// LoadGuide reads a guide and checks that every condition can be answered.
func LoadGuide(path string) (*Guide, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var g Guide
	if err := json.Unmarshal(raw, &g); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if g.Game == "" {
		return nil, fmt.Errorf("%s: it does not say which game it is for", path)
	}
	for i, s := range g.Steps {
		if len(s.Done) == 0 {
			return nil, fmt.Errorf("%s: step %d never ends: it has no \"done\"", path, i+1)
		}
		for _, c := range append(append([]Condition{}, s.Done...), s.If...) {
			if !c.valid() {
				return nil, fmt.Errorf("%s: step %d has a condition that makes no sense", path, i+1)
			}
		}
	}
	for i, b := range g.Team {
		if len(b.Species) == 0 {
			return nil, fmt.Errorf("%s: team member %d has no species", path, i+1)
		}
	}
	return &g, nil
}

func (c Condition) valid() bool {
	n := 0
	if c.Flag != nil {
		n++
		if *c.Flag < 0 {
			return false
		}
	}
	if c.Badge != 0 {
		n++
		if c.Badge < 1 || c.Badge > 8 {
			return false
		}
	}
	if c.Item != 0 {
		n++
	}
	if c.Var != nil {
		n++
		if *c.Var < 0x4000 {
			return false
		}
		switch c.Op {
		case "==", "!=", ">=", "<":
		default:
			return false
		}
	}
	return n == 1
}

// save answers the questions guides and maps ask.
type save struct {
	flags, vars []byte
	badges      []bool
	items       map[int]bool
}

func (s save) flag(n int) bool {
	return n >= 0 && n/8 < len(s.flags) && s.flags[n/8]>>(n%8)&1 == 1
}

func (s save) holds(c Condition) bool {
	switch {
	case c.Flag != nil:
		return s.flag(*c.Flag)
	case c.Badge != 0:
		return c.Badge <= len(s.badges) && s.badges[c.Badge-1]
	case c.Item != 0:
		return s.items[c.Item]
	case c.Var != nil:
		at := 2 * (*c.Var - 0x4000)
		if at < 0 || at+2 > len(s.vars) {
			return false
		}
		v := le16(s.vars, at)
		switch c.Op {
		case "==":
			return v == c.Value
		case "!=":
			return v != c.Value
		case ">=":
			return v >= c.Value
		case "<":
			return v < c.Value
		}
	}
	return false
}

// Story is where the player is in the guide's steps.
type Story struct {
	Now      Text `json:"now"`
	Next     Text `json:"next"`
	Finished bool `json:"finished"`
}

func (g *Guide) story(s save) *Story {
	if g == nil || len(g.Steps) == 0 {
		return nil
	}
	var open []Text
steps:
	for _, st := range g.Steps {
		for _, c := range st.Done {
			if s.holds(c) {
				continue steps
			}
		}
		for _, c := range st.If {
			if !s.holds(c) {
				continue steps
			}
		}
		if open = append(open, st.Text); len(open) == 2 {
			break
		}
	}
	switch len(open) {
	case 0:
		return &Story{Now: g.Done, Finished: true}
	case 1:
		return &Story{Now: open[0]}
	}
	return &Story{Now: open[0], Next: open[1]}
}

// TeamGuide is one member of the guide's team, next to what the player has.
type TeamGuide struct {
	Species Named           `json:"species"`
	InParty bool            `json:"in_party"`
	Role    Text            `json:"role"`
	Where   Text            `json:"where"`
	Evolves Text            `json:"evolves"`
	Natures []string        `json:"natures"`
	Moves   []TeamGuideMove `json:"moves"`
	Tip     Text            `json:"tip"`
}

type TeamGuideMove struct {
	ID    int    `json:"id"`
	Name  string `json:"name"`
	From  Text   `json:"from"`
	Known bool   `json:"known"`
}

func (g *Guide) team(party []Pokemon, d *Data) []TeamGuide {
	if g == nil {
		return nil
	}
	var out []TeamGuide
	for _, b := range g.Team {
		final := b.Species[len(b.Species)-1]
		t := TeamGuide{Species: Named{ID: final}, Role: b.Role, Where: b.Where, Evolves: b.Evolves, Natures: b.Natures, Tip: b.Tip}
		if sp := d.species(final); sp != nil {
			t.Species.Name = sp.Name
		}
		known := map[int]bool{}
		for _, p := range party {
			for _, id := range b.Species {
				if p.Species.ID == id && !p.Egg {
					t.InParty = true
					for _, m := range p.Moves {
						known[m.ID] = true
					}
				}
			}
		}
		for _, m := range b.Moves {
			t.Moves = append(t.Moves, TeamGuideMove{m.Move, d.move(m.Move), m.From, known[m.Move]})
		}
		out = append(out, t)
	}
	return out
}
