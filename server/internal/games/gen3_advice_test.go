package games

import (
	"math"
	"testing"
)

// Made-up moves and types; the formulas were also compared with the Python prototype on real saves
// (about 9,000 battles).
var battleData = &Data{
	Species:   []Species{{}, {Name: "MINE"}, {Name: "FOE", CatchRate: 45}, {Name: "BENCH"}},
	Moves:     []string{"", "TACKLE-LIKE", "FLAME", "GROWL-LIKE", "TWENTY", "FLURRY", "QUAKE"},
	Abilities: append(make([]string, 26), "FLOATS"),
	MoveInfo: []MoveInfo{{}, {Power: 40, Type: "NORMAL"}, {Power: 60, Type: "FIRE"}, {Type: "NORMAL"},
		{Effect: effectSonicBoom, Power: 1, Type: "NORMAL"}, {Effect: effectMultiHit, Power: 20, Type: "NORMAL"}, {Power: 100, Type: "GROUND"}},
	TypeInfo: map[string]map[string]float64{"FIRE": {"GRASS": 2, "WATER": .5}, "NORMAL": {"GHOST": 0}},
}

func flat(v int) Stats { return Stats{100, v, v, v, v, v} }

func warrior(id int, kind string, moves ...int) fighter {
	f := fighter{uid: battleData.Species[id].Name, species: Named{id, battleData.Species[id].Name}, types: []string{kind}, level: 50, hp: 100, maxHP: 100, stats: flat(100)}
	for _, m := range moves {
		f.moves = append(f.moves, Move{m, battleData.Moves[m], 10})
	}
	return f
}

func TestDamage(t *testing.T) {
	d := battleData
	me, foe := warrior(1, "FIRE", 2), warrior(2, "GRASS", 1)
	// (2×50/5+2) × 60 × 1 / 50 + 2 = 28.4, ×1.5 same type, ×2 on grass
	if s := d.strike(2, me, foe); math.Abs(s.damage-85.2) > 1e-9 || s.effect != 2 {
		t.Errorf("%+v", s)
	}
	me.stages = map[string]int{"sp_attack": 2, "attack": -6} // fire counts as special in this generation
	if s := d.strike(2, me, foe); math.Abs(s.damage-(26.4*2+2)*3) > 1e-9 {
		t.Errorf("with +2: %v", s.damage)
	}
	if s := d.strike(3, me, foe); s.harms {
		t.Error("a move without power does damage")
	}
	if s := d.strike(999, me, foe); s.harms {
		t.Error("an unknown move does damage")
	}
	ghost := warrior(2, "GHOST")
	if a, b := d.strike(4, me, foe).average(), d.strike(4, me, ghost).average(); a != 20 || b != 0 {
		t.Errorf("fixed damage: %v and %v", a, b)
	}
	floating := foe
	floating.ability = "FLOATS"
	if d.strike(6, me, foe).damage == 0 || d.strike(6, me, floating).damage != 0 {
		t.Error("Levitate")
	}
	h, _ := d.hit(Move{ID: 5}, warrior(1, "FIRE"), foe) // 10.8 a hit: 9 to 10, two to five times
	if h.Min != 18 || h.Max != 50 {
		t.Errorf("several hits: %+v", h)
	}
}

func TestWhatToDoThisTurn(t *testing.T) {
	d := battleData
	me, foe := warrior(1, "FIRE", 1, 2, 3), warrior(2, "GRASS", 1)
	check := func(name, do, why string) {
		t.Helper()
		if got := d.turn(me, foe, "BENCH"); got.Do != do || got.Why != why {
			t.Errorf("%s: %s because %s, want %s because %s", name, got.Do, got.Why, do, why)
		}
	}
	check("plain", "use", "most")
	foe.hp = 80 // 72 to 85
	check("within reach", "use", "maybe")
	foe.hp = 50
	check("sure", "use", "sure")
	foe.stats.Speed = 200
	check("sure, but second", "use", "sure_second")
	foe.hp, me.hp = 100, 5
	check("about to fall", "switch", "falls_first")
	if got := d.turn(me, foe, ""); got.Do != "use" {
		t.Errorf("nobody to switch to: %+v", got)
	}
	foe.types = []string{"GHOST"}
	me.moves = me.moves[:1]
	check("nothing hurts it", "switch", "no_damage")
	me.moves[0].PP = 0
	if got := d.turn(me, foe, ""); got.Do != "" || len(got.Hits) != 0 {
		t.Errorf("without PP: %+v", got)
	}
}

func TestAdviceForAWholeBattle(t *testing.T) {
	mon := func(f fighter) Pokemon {
		return Pokemon{UID: f.uid, Species: f.species, Types: f.types, Level: f.level, HP: f.hp, MaxHP: f.maxHP, Moves: f.moves, Stats: f.stats}
	}
	field := func(f fighter, side string) Battler {
		return Battler{Side: side, UID: f.uid, Species: f.species, Types: f.types, Level: f.level, HP: f.hp, MaxHP: f.maxHP, Moves: f.moves, Stats: f.stats}
	}
	weak, foe, strong := warrior(1, "NORMAL", 1), warrior(2, "GRASS", 1), warrior(3, "FIRE", 2)
	strong.stats.Speed = 120
	egg := mon(strong)
	egg.Egg = true
	st := &Gen3State{Party: []Pokemon{egg, mon(weak), mon(strong)}, PC: &PC{Boxes: []Box{{Pokemon: []Pokemon{mon(weak), mon(strong), mon(weak), mon(weak)}}}},
		Bag:    []Pocket{{"items", []ItemStack{{2, "", 9}}}, {"balls", []ItemStack{{4, "PLAIN", 3}, {ballMaster, "SURE", 1}, {2, "GOOD", 5}, {77, "?", 1}}}},
		Battle: &Battle{Kind: "wild", Field: []Battler{field(weak, "player"), field(foe, "opponent")}}}
	a := battleData.advise(st)
	if len(a.Matchups) != 1 || !a.Matchups[0].OnField || len(a.Matchups[0].Party) != 2 || a.Matchups[0].Party[0].Species.ID != 3 || len(a.Matchups[0].PC) != 3 {
		t.Fatalf("%+v", a.Matchups)
	}
	if best := a.Matchups[0].Party[0]; best.Hits != 2 || !best.Wins || !best.Faster || best.Percent != 79 {
		t.Errorf("%+v", best)
	}
	if len(a.Turns) != 1 || len(a.Catches) != 1 || len(a.Catches[0].Balls) != 3 || a.Catches[0].Balls[0].Now != 100 || a.Catches[0].Balls[1].Ball.Name != "GOOD" {
		t.Errorf("%+v %+v", a.Turns, a.Catches)
	}

	st.Battle.Kind = "trainer"
	fainted := mon(strong)
	fainted.UID, fainted.HP = "gone", 0
	st.Battle.OpponentParty = []Pokemon{mon(foe), fainted}
	st.Battle.Field[1].HP = 30 // the field is more up to date than the party
	a = battleData.advise(st)
	if len(a.Catches) != 0 || len(a.Matchups) != 2 || !a.Matchups[1].Fainted || a.Matchups[0].Party[0].Hits != 1 {
		t.Errorf("trainer: %+v", a)
	}
	if testData.advise(st) != nil || (*Data)(nil).advise(st) != nil {
		t.Error("advice without the moves in the pack")
	}
}

func TestCatchChance(t *testing.T) {
	for _, c := range []struct {
		rate, hp, max int
		status        string
		bonus         int
		want          float64
	}{{255, 1, 100, "", 10, 99.2}, {45, 100, 100, "", 10, 5.9}, {45, 1, 100, "SLP", 20, 69.9}, {3, 100, 100, "", 10, .5}, {255, 1, 100, "SLP", 10, 100}, {3, 1, 0, "", 10, 0}} {
		if got := catchChance(c.rate, c.hp, c.max, c.status, c.bonus); math.Abs(got-c.want) > .11 {
			t.Errorf("%+v: %v", c, got)
		}
	}
}
