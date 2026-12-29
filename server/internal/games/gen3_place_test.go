package games

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func way(floor []string, from, to Point, surf bool) int {
	w := explore(floor, from, nil, surf, false)
	if n := steps(w.to(to, false)); n != nil {
		return *n
	}
	return -1
}

func TestWalkingFollowsTheGamesRules(t *testing.T) {
	for _, c := range []struct {
		name  string
		floor []string
		to    Point
		surf  bool
		want  int
	}{
		{"straight", []string{"dddd"}, Point{3, 0}, false, 3},
		{"wall", []string{"dd#d"}, Point{3, 0}, false, -1},
		{"around a wall", []string{"d#d", "ddd"}, Point{2, 0}, false, 4},
		{"other elevation", []string{"dde"}, Point{2, 0}, false, -1},
		{"stairs join elevations", []string{"dae"}, Point{2, 0}, false, 2},
		{"a bridge keeps the elevation", []string{"dpe"}, Point{2, 0}, false, -1},
		{"ledge down its way", []string{"d>d"}, Point{2, 0}, false, 1},
		{"ledge against its way", []string{"d<d"}, Point{2, 0}, false, -1},
		{"water without surf", []string{"d~d"}, Point{2, 0}, false, -1},
		{"water with surf", []string{"d~d"}, Point{2, 0}, true, 2},
		{"waterfall needs its own move", []string{"~W~"}, Point{2, 0}, true, -1},
	} {
		if got := way(c.floor, Point{0, 0}, c.to, c.surf); got != c.want {
			t.Errorf("%s: %d steps, want %d", c.name, got, c.want)
		}
	}
	if w := explore([]string{"dd"}, Point{9, 9}, nil, false, false); len(w.best) != 0 {
		t.Error("walked from outside the map")
	}
}

func placeData() *Data {
	d := *testData
	d.Maps = map[string]*Map{
		"3.1": {Name: "TEST TOWN", Floor: []string{"dddddd", "d##ddd", "ddd#dd"},
			Items:     []MapItem{{X: 5, Y: 0, Item: 1, Flag: 40}, {X: 2, Y: 0, Item: 2, Flag: 41, Hidden: true}, {X: 0, Y: 2, Item: 3, Flag: 42}},
			Exits:     []MapExit{{X: 4, Y: 2, To: "3.2"}, {X: 5, Y: 2, To: "3.2"}, {X: 1, Y: 1, To: "9.9"}},
			Borders:   []MapBorder{{Side: "left", To: "3.2", Offset: -4, Length: 5}},
			Obstacles: []MapBlocker{{X: 3, Y: 0, Kind: "cut", Flag: 50}}},
		"3.2": {Name: "TEST HOUSE", Indoor: true, Floor: []string{"d"}},
	}
	return &d
}

func TestPlace(t *testing.T) {
	d, l := placeData(), fireRedLayout
	at := Location{MapGroup: 3, MapNum: 1, X: 0, Y: 0}
	flags := make([]byte, 10)
	flags[42/8] |= 1 << (42 % 8) // the third item was taken
	s := save{flags: flags, badges: make([]bool, 8)}

	p := l.place(at, d, s, nil)
	if p == nil || p.Name != "TEST TOWN" || len(p.Items) != 2 || len(p.Obstacles) != 1 {
		t.Fatalf("%+v", p)
	}
	if i := p.Items[0]; i.Item.Name != "ITEM TWO" || !i.Hidden || *i.Steps != 1 {
		t.Errorf("nearest item: %+v", i)
	}
	if i := p.Items[1]; i.Steps != nil {
		t.Errorf("reached an item behind a tree: %d steps", *i.Steps)
	}
	if want := []Point{{0, 0}, {1, 0}}; !reflect.DeepEqual(p.Route, want) {
		t.Errorf("route %v", p.Route)
	}
	// the border (0 steps), then the unknown map's door in the wall, then the wide door once, out of reach
	if len(p.Exits) != 3 || *p.Exits[0].Steps != 0 || p.Exits[1].Name != "" || *p.Exits[1].Steps != 1 || p.Exits[2].Steps != nil || !p.Exits[2].Indoor {
		t.Errorf("exits %+v", p.Exits)
	}

	cutter := []Pokemon{{Moves: []Move{{ID: moveCut}}}}
	if p = l.place(at, d, s, cutter); p.Items[1].Steps != nil {
		t.Error("cut the tree without the badge")
	}
	s.badges[l.fieldBadges[moveCut]] = true
	if p = l.place(at, d, s, cutter); p.Items[1].Steps == nil || *p.Items[1].Steps != 4 || *p.Exits[2].Steps != 6 {
		t.Errorf("with Cut: %+v %+v", p.Items, p.Exits)
	}
	if p = l.place(at, d, s, nil); p.Items[1].Steps != nil {
		t.Error("cut the tree without the move")
	}
	flags[50/8] |= 1 << (50 % 8)
	if p = l.place(at, d, s, nil); len(p.Obstacles) != 0 || p.Items[1].Steps == nil {
		t.Error("the tree is gone but still in the way")
	}

	if l.place(Location{MapGroup: 1}, d, s, nil) != nil || l.place(at, nil, s, nil) != nil || l.place(at, testData, s, nil) != nil {
		t.Error("a place without its map")
	}
}

func n(v int) *int { return &v }

func TestGuide(t *testing.T) {
	flags, vars := make([]byte, 4), make([]byte, 8)
	vars[2] = 6
	s := save{flags: flags, vars: vars, badges: []bool{true, false}, items: map[int]bool{7: true}}
	for _, c := range []struct {
		c    Condition
		want bool
	}{
		{Condition{Flag: n(9)}, false}, {Condition{Flag: n(9999)}, false}, {Condition{Badge: 1}, true}, {Condition{Badge: 2}, false}, {Condition{Badge: 8}, false},
		{Condition{Item: 7}, true}, {Condition{Item: 8}, false},
		{Condition{Var: n(0x4001), Op: ">=", Value: 6}, true}, {Condition{Var: n(0x4001), Op: "<", Value: 6}, false},
		{Condition{Var: n(0x4001), Op: "==", Value: 6}, true}, {Condition{Var: n(0x4001), Op: "!=", Value: 6}, false},
		{Condition{Var: n(0x40FF), Op: "!=", Value: 6}, false},
	} {
		if got := s.holds(c.c); got != c.want {
			t.Errorf("%+v: %v", c.c, got)
		}
	}

	step := func(name string, done, only []Condition) GuideStep { return GuideStep{Text{"en": name}, done, only} }
	g := &Guide{Done: Text{"en": "over"}, Steps: []GuideStep{
		step("a", []Condition{{Flag: n(1)}, {Badge: 1}}, nil), // any of them is enough
		step("b", []Condition{{Flag: n(2)}}, []Condition{{Item: 8}}),
		step("c", []Condition{{Flag: n(3)}}, []Condition{{Item: 7}}),
		step("d", []Condition{{Flag: n(4)}}, nil),
	}}
	if st := g.story(s); st.Now["en"] != "c" || st.Next["en"] != "d" || st.Finished {
		t.Errorf("%+v", st)
	}
	flags[0] = 1 << 3
	if st := g.story(s); st.Now["en"] != "d" || st.Next != nil {
		t.Errorf("last step: %+v", st)
	}
	flags[0] = 1<<3 | 1<<4
	if st := g.story(s); st.Now["en"] != "over" || !st.Finished {
		t.Errorf("finished: %+v", st)
	}
	if (*Guide)(nil).story(s) != nil || (*Guide)(nil).team(nil, nil) != nil {
		t.Error("no guide, yet something to say")
	}

	g.Team = []Build{{Species: []int{1, 2}, Moves: []BuildMove{{Move: 1}, {Move: 2}}}}
	team := g.team([]Pokemon{{Species: Named{ID: 1}, Moves: []Move{{ID: 2}}}}, testData)
	if len(team) != 1 || !team[0].InParty || team[0].Species.Name != "OTHERMON" || team[0].Moves[0].Known || !team[0].Moves[1].Known {
		t.Errorf("%+v", team)
	}
	if text := (Text{"en": "x", "pt-BR": "y"}); text.In("pt-BR") != "y" || text.In("fr") != "x" || (Text{"pt-BR": "y"}).In("en") != "y" || Text(nil).In("en") != "" {
		t.Error("language of a text")
	}
}

func TestLoadingPacksAndGuides(t *testing.T) {
	dir := t.TempDir()
	file := func(name, content string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	names := `"species":[{},{"name":"ONE"}]`
	red := file("red.json", `{"game":"red",`+names+`,"maps":{"0.0":{"name":"HOME","floor":["dd","dd"]}}}`)
	guide := file("guide.json", `{"game":"blue","steps":[{"text":{"en":"go"},"done":[{"badge":1}]}]}`)
	l, err := LoadLibrary([]string{red}, []string{guide})
	if err != nil {
		t.Fatal(err)
	}
	if d := l.For("red"); d.Maps["0.0"] == nil || d.Guide != nil {
		t.Errorf("red: %+v", d)
	}
	if d := l.For("blue"); d.species(1).Name != "ONE" || d.Maps != nil || d.Guide == nil {
		t.Errorf("blue gets the names and its guide, never another game's maps: %+v", d)
	}
	if (*Library)(nil).For("red") != nil || NewLibrary().For("red") != nil {
		t.Error("an empty library knows something")
	}
	for name, bad := range map[string]string{
		"no species": `{}`, "crooked map": `{` + names + `,"maps":{"0.0":{"floor":["dd","d"]}}}`, "empty map": `{` + names + `,"maps":{"0.0":null}}`,
	} {
		if _, err := LoadLibrary([]string{file("bad.json", bad)}, nil); err == nil {
			t.Errorf("accepted a pack with %s", name)
		}
	}
	for name, bad := range map[string]string{
		"no game": `{}`, "endless step": `{"game":"x","steps":[{}]}`, "two facts": `{"game":"x","steps":[{"done":[{"badge":1,"item":2}]}]}`,
		"no operator": `{"game":"x","steps":[{"done":[{"var":16384}]}]}`, "ninth badge": `{"game":"x","steps":[{"done":[{"badge":9}]}]}`,
		"member without species": `{"game":"x","team":[{}]}`,
	} {
		if _, err := LoadLibrary(nil, []string{file("bad.json", bad)}); err == nil {
			t.Errorf("accepted a guide with %s", name)
		}
	}
	if _, err := LoadLibrary(nil, []string{guide, guide}); err == nil || !strings.Contains(err.Error(), "already") {
		t.Errorf("two guides for one game: %v", err)
	}
}
