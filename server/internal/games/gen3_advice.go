package games

import (
	"math"
	"sort"
)

// Battle advice: who to use against each opponent, how much each move takes off, what to do this
// turn, and the chance of a catch. It needs a data pack with the moves and the type chart.
//
// Damage follows the generation 3 formula with the average of the random factor and no critical hits:
//   ((2×level/5 + 2) × power × attack/defense / 50 + 2) × same type × type chart
// Held items, weather and most abilities are not taken into account.

type Advice struct {
	Matchups []Matchup `json:"matchups"`
	Turns    []Turn    `json:"turns"`
	Catches  []Catch   `json:"catches"`
}

// Matchup is an opponent and the best answers to it.
type Matchup struct {
	Species Named    `json:"species"`
	Level   int      `json:"level"`
	OnField bool     `json:"on_field"`
	Fainted bool     `json:"fainted"`
	Party   []Answer `json:"party"` // best first
	PC      []Answer `json:"pc"`    // the three best in the boxes
}

// Answer is one of the player's Pokémon against an opponent.
type Answer struct {
	Species    Named   `json:"species"`
	Nickname   string  `json:"nickname"`
	Move       *Named  `json:"move"` // its best move; null when none does damage
	Effect     float64 `json:"effectiveness"`
	Percent    int     `json:"percent"` // of the opponent's full HP
	Hits       int     `json:"hits"`    // to bring it down; 0 = never
	TheirMove  *Named  `json:"their_move"`
	TheirPct   int     `json:"their_percent"`
	Faster     bool    `json:"faster"`
	Wins       bool    `json:"wins"`
	Loss       int     `json:"loss"` // HP lost on the way, in percent
	typeMargin float64
	uid        string
}

// Hit is what a move does now, with the stat stages of both sides.
type Hit struct {
	Move   Named   `json:"move"`
	Min    int     `json:"min_percent"` // of the target's current HP
	Max    int     `json:"max_percent"`
	Effect float64 `json:"effectiveness"`
	KO     string  `json:"ko"` // "sure", "maybe" or ""
}

// Turn is one of the player's Pokémon on the field against one opponent.
type Turn struct {
	Mine   string `json:"mine"`
	Theirs string `json:"theirs"`
	Hits   []Hit  `json:"hits"`
	Taken  []Hit  `json:"taken"`
	Do     string `json:"do"` // "use", "switch" or ""
	Move   *Named `json:"move"`
	Switch string `json:"switch_to"`
	// Why: "sure", "sure_second" (it moves first), "maybe", "most", "falls_first" or "no_damage".
	Why string `json:"why"`
}

type Catch struct {
	Species Named       `json:"species"`
	Caught  bool        `json:"already_caught"`
	Balls   []CatchBall `json:"balls"` // best first
}

type CatchBall struct {
	Ball     Named   `json:"ball"`
	Quantity int     `json:"quantity"`
	Now      float64 `json:"now"`    // percent, for one throw
	Asleep   float64 `json:"asleep"` // if it were asleep with the same HP
	Weak     float64 `json:"weak"`   // asleep with 1 HP
}

// Move effects that change the arithmetic, by the games' own numbers.
const (
	effectMultiHit, effectDragonRage, effectDoubleHit, effectTwineedle = 29, 41, 44, 77
	effectLevelDamage, effectTripleKick, effectSonicBoom               = 87, 104, 130
)

const abilityVoltAbsorb, abilityWaterAbsorb, abilityFlashFire, abilityWonderGuard, abilityLevitate = 10, 11, 18, 25, 26

// fighter is a Pokémon in or out of the field, as the arithmetic needs it.
type fighter struct {
	uid       string
	species   Named
	nickname  string
	types     []string
	level     int
	hp, maxHP int
	status    string
	ability   string
	moves     []Move
	stats     Stats
	stages    map[string]int
}

func (f fighter) label() string {
	if f.nickname != "" {
		return f.nickname
	}
	return f.species.Name
}

func fromPokemon(p Pokemon) fighter {
	return fighter{p.UID, p.Species, p.Nickname, p.Types, p.Level, p.HP, p.MaxHP, p.Status, p.Ability, p.Moves, p.Stats, nil}
}

func fromBattler(b Battler) fighter {
	return fighter{b.UID, b.Species, b.Nickname, b.Types, b.Level, b.HP, b.MaxHP, b.Status, b.Ability, b.Moves, b.Stats, b.Stages}
}

// special: in generation 3 the move's type decides which attack and defense count.
var special = map[string]bool{"FIRE": true, "WATER": true, "GRASS": true, "ELECTRIC": true, "ICE": true,
	"PSYCHIC": true, "DRAGON": true, "DARK": true}

func (d *Data) effectiveness(move string, target fighter) float64 {
	m := 1.0
	for _, t := range target.types {
		if v, ok := d.TypeInfo[move][t]; ok {
			m *= v
		}
	}
	if target.ability != "" {
		switch {
		case target.ability == d.ability(abilityLevitate) && move == "GROUND",
			target.ability == d.ability(abilityFlashFire) && move == "FIRE",
			target.ability == d.ability(abilityVoltAbsorb) && move == "ELECTRIC",
			target.ability == d.ability(abilityWaterAbsorb) && move == "WATER",
			target.ability == d.ability(abilityWonderGuard) && m <= 1:
			return 0
		}
	}
	return m
}

func stage(n int) float64 {
	if n >= 0 {
		return float64(2+n) / 2
	}
	return 2 / float64(2-n)
}

// strike is what a move takes off: the plain damage before the random factor, and how many times
// it lands (least, average, most). harms is false for moves that do no direct damage.
type strike struct {
	damage           float64
	fixed            bool
	least, avg, most float64
	effect           float64
	harms            bool
}

func (d *Data) strike(move int, from, to fighter) strike {
	info := d.moveInfo(move)
	if info == nil {
		return strike{}
	}
	s := strike{least: 1, avg: 1, most: 1, effect: d.effectiveness(info.Type, to), harms: true}
	switch info.Effect {
	case effectSonicBoom:
		s.damage, s.fixed = 20, true
	case effectDragonRage:
		s.damage, s.fixed = 40, true
	case effectLevelDamage:
		s.damage, s.fixed = float64(from.level), true
	case effectDoubleHit, effectTwineedle:
		s.least, s.avg, s.most = 2, 2, 2
	case effectMultiHit:
		s.least, s.avg, s.most = 2, 3, 5
	case effectTripleKick:
		s.avg, s.most = 3, 3
	}
	if s.fixed {
		if s.effect == 0 {
			s.damage = 0
		}
		return s
	}
	if info.Power <= 1 {
		return strike{}
	}
	attack, defense, ka, kd := from.stats.Attack, to.stats.Defense, "attack", "defense"
	if special[info.Type] {
		attack, defense, ka, kd = from.stats.SpAttack, to.stats.SpDefense, "sp_attack", "sp_defense"
	}
	a := float64(attack) * stage(from.stages[ka])
	b := math.Max(1, float64(defense)*stage(to.stages[kd]))
	s.damage = float64(2*from.level/5+2)*float64(info.Power)*a/b/50 + 2
	for _, t := range from.types {
		if t == info.Type {
			s.damage *= 1.5
			break
		}
	}
	s.damage *= s.effect
	return s
}

func (s strike) average() float64 {
	if s.fixed {
		return s.damage
	}
	return s.damage * 0.925 * s.avg
}

// bestMove is the move that takes off the most, on average.
func (d *Data) bestMove(from, to fighter) (*Named, float64, float64) {
	var best *Named
	damage, effect := 0.0, 1.0
	for _, m := range from.moves {
		if m.PP == 0 {
			continue
		}
		if s := d.strike(m.ID, from, to); s.harms && s.average() > damage {
			best, damage, effect = &Named{m.ID, m.Name}, s.average(), s.effect
		}
	}
	return best, damage, effect
}

func hitsFor(hp int, damage float64) int {
	if damage <= 0 {
		return 0
	}
	return int(math.Ceil(float64(hp) / damage))
}

func percent(v float64, of int) int {
	if of <= 0 {
		return 0
	}
	return min(100, int(math.Round(100*v/float64(of))))
}

func log2or(v, zero float64) float64 {
	if v <= 0 {
		return zero
	}
	return math.Log2(v)
}

// calm drops the stat stages: who to bring in is decided by the Pokémon, not by this moment's boosts.
func calm(f fighter) fighter { f.stages = nil; return f }

func (d *Data) answers(foe fighter, team []fighter) []Answer {
	out := []Answer{}
	foe = calm(foe)
	for _, me := range team {
		if me.hp == 0 || me.level == 0 {
			continue
		}
		me = calm(me)
		move, damage, effect := d.bestMove(me, foe)
		theirs, taken, _ := d.bestMove(foe, me)
		worst := -1.0 // the worst their moves do against these types
		for _, m := range foe.moves {
			if s := d.strike(m.ID, foe, me); s.harms {
				worst = math.Max(worst, s.effect)
			}
		}
		if worst < 0 {
			worst = 1
		}
		a := Answer{Species: me.species, Nickname: me.nickname, uid: me.uid, Move: move, Effect: effect, Percent: percent(damage, foe.maxHP),
			Hits: hitsFor(foe.hp, damage), TheirMove: theirs, TheirPct: percent(taken, me.maxHP), Faster: me.stats.Speed > foe.stats.Speed, Loss: 100}
		if a.Hits > 0 {
			turns := a.Hits // how many times it attacks before going down
			if a.Faster {
				turns--
			}
			theirHits := hitsFor(me.hp, taken)
			a.Wins = theirHits == 0 || turns < theirHits
			a.Loss = min(100, turns*a.TheirPct)
			a.typeMargin = log2or(effect, -2) - log2or(worst, -2)
		} else {
			a.typeMargin = -2 - log2or(worst, -2)
		}
		out = append(out, a)
	}
	// first who wins with room to spare; among those the better types, then the quicker and safer
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Wins != b.Wins {
			return a.Wins
		}
		if (a.Loss >= 50) != (b.Loss >= 50) {
			return a.Loss < 50
		}
		if a.typeMargin != b.typeMargin {
			return a.typeMargin > b.typeMargin
		}
		if a.Hits != b.Hits && (a.Hits == 0 || b.Hits == 0) {
			return b.Hits == 0
		}
		if a.Hits != b.Hits {
			return a.Hits < b.Hits
		}
		return a.Loss < b.Loss
	})
	return out
}

// hit is a move's range right now, with stat stages.
func (d *Data) hit(m Move, from, to fighter) (Hit, bool) {
	s := d.strike(m.ID, from, to)
	if !s.harms {
		return Hit{}, false
	}
	low, high := s.damage, s.damage
	if !s.fixed {
		low, high = math.Floor(s.damage*0.85)*s.least, math.Floor(s.damage)*s.most
	}
	h := Hit{Move: Named{m.ID, m.Name}, Min: percent(low, max(1, to.hp)), Max: percent(high, max(1, to.hp)), Effect: s.effect}
	if low >= float64(to.hp) {
		h.KO = "sure"
	} else if high >= float64(to.hp) {
		h.KO = "maybe"
	}
	return h, true
}

func (d *Data) hits(from, to fighter, withPP bool) []Hit {
	out := []Hit{}
	for _, m := range from.moves {
		if withPP && m.PP == 0 {
			continue
		}
		if h, ok := d.hit(m, from, to); ok {
			out = append(out, h)
		}
	}
	return out
}

func (d *Data) turn(me, foe fighter, better string) Turn {
	t := Turn{Mine: me.label(), Theirs: foe.label(), Hits: d.hits(me, foe, true), Taken: d.hits(foe, me, false)}
	var best *Hit
	score := func(h Hit) (int, int) { // sure knock-outs first, then possible ones, then the most damage
		switch h.KO {
		case "sure":
			return 2, h.Min
		case "maybe":
			return 1, h.Max
		}
		return 0, h.Min + h.Max
	}
	for i := range t.Hits {
		if t.Hits[i].Max == 0 {
			continue
		}
		if best != nil {
			a, b := score(t.Hits[i])
			if c, e := score(*best); a < c || a == c && b <= e {
				continue
			}
		}
		best = &t.Hits[i]
	}
	if best == nil {
		if better != "" {
			t.Do, t.Switch, t.Why = "switch", better, "no_damage"
		}
		return t
	}
	speed := func(f fighter) float64 { return float64(f.stats.Speed) * stage(f.stages["speed"]) }
	second := speed(foe) > speed(me)
	falls := false
	for _, h := range t.Taken {
		falls = falls || h.KO == "sure"
	}
	t.Do, t.Move = "use", &best.Move
	switch {
	case best.KO != "sure" && second && falls && better != "":
		t.Do, t.Move, t.Switch, t.Why = "switch", nil, better, "falls_first"
	case best.KO == "sure" && second:
		t.Why = "sure_second"
	case best.KO == "sure":
		t.Why = "sure"
	case best.KO == "maybe":
		t.Why = "maybe"
	default:
		t.Why = "most"
	}
	return t
}

// Ball ids and their bonus ×10. The Master Ball never fails.
const ballMaster, ballNet, ballNest, ballRepeat = 1, 6, 8, 9

var ballBonus = map[int]int{2: 20, 3: 15, 4: 10, 5: 15, 6: 10, 7: 10, 8: 10, 9: 10, 10: 10, 11: 10, 12: 10}

// catchChance is the generation 3 formula for one throw, in percent.
func catchChance(rate, hp, maxHP int, status string, bonus int) float64 {
	if maxHP <= 0 {
		return 0
	}
	odds := rate * bonus / 10 * (maxHP*3 - hp*2) / (3 * maxHP)
	switch status {
	case "SLP", "FRZ":
		odds *= 2
	case "PSN", "TOX", "BRN", "PAR":
		odds = odds * 15 / 10
	}
	if odds > 254 {
		return 100
	}
	if odds <= 0 {
		return 0
	}
	shake := 1048560 / math.Sqrt(math.Sqrt(16711680/float64(odds)))
	return math.Round(1000*math.Pow(shake/65536, 4)) / 10
}

func (d *Data) catches(foe fighter, balls []ItemStack, caught map[int]bool) *Catch {
	sp := d.species(foe.species.ID)
	if sp == nil || sp.CatchRate == 0 || foe.hp == 0 {
		return nil
	}
	c := &Catch{Species: foe.species, Caught: caught[foe.species.ID], Balls: []CatchBall{}}
	for _, b := range balls {
		out := CatchBall{Ball: Named{b.ID, b.Name}, Quantity: b.Quantity, Now: 100, Asleep: 100, Weak: 100}
		if b.ID != ballMaster {
			bonus, ok := ballBonus[b.ID]
			if !ok {
				continue
			}
			switch b.ID {
			case ballNet:
				for _, t := range foe.types {
					if t == "WATER" || t == "BUG" {
						bonus = 30
					}
				}
			case ballNest:
				bonus = max(10, 40-foe.level)
			case ballRepeat:
				if c.Caught {
					bonus = 30
				}
			}
			out.Now = catchChance(sp.CatchRate, foe.hp, foe.maxHP, foe.status, bonus)
			out.Asleep = catchChance(sp.CatchRate, foe.hp, foe.maxHP, "SLP", bonus)
			out.Weak = catchChance(sp.CatchRate, 1, foe.maxHP, "SLP", bonus)
		}
		c.Balls = append(c.Balls, out)
	}
	sort.SliceStable(c.Balls, func(i, j int) bool { return c.Balls[i].Now > c.Balls[j].Now })
	return c
}

func (d *Data) advise(st *Gen3State) *Advice {
	b := st.Battle
	if d == nil || b == nil || len(d.MoveInfo) == 0 || len(d.TypeInfo) == 0 {
		return nil
	}
	out := &Advice{Matchups: []Matchup{}, Turns: []Turn{}, Catches: []Catch{}}
	var party, boxes, mine, foes []fighter
	for _, p := range st.Party {
		if !p.Egg {
			party = append(party, fromPokemon(p))
		}
	}
	if st.PC != nil {
		for _, box := range st.PC.Boxes {
			for _, p := range box.Pokemon {
				if !p.Egg {
					boxes = append(boxes, fromPokemon(p))
				}
			}
		}
	}
	onField := map[string]bool{}
	for _, f := range b.Field {
		if f.Side == "player" {
			mine = append(mine, fromBattler(f))
			onField[f.UID] = true
		} else {
			foes = append(foes, fromBattler(f))
		}
	}

	// everyone the opponent has: who is on the field is read from the field, where HP is up to date
	type foe struct {
		fighter
		on bool
	}
	var all []foe
	used := map[int]bool{}
	for _, p := range b.OpponentParty {
		f := foe{fighter: fromPokemon(p)}
		for i, a := range foes {
			if !used[i] && a.uid == p.UID && a.hp > 0 && p.HP > 0 {
				f, used[i] = foe{a, true}, true
				break
			}
		}
		all = append(all, f)
	}
	if len(all) == 0 {
		for _, a := range foes {
			all = append(all, foe{a, true})
		}
	}
	better := map[string]string{} // by opponent on the field: who would do well and is not there
	for _, f := range all {
		m := Matchup{Species: f.species, Level: f.level, OnField: f.on, Fainted: f.hp == 0, Party: []Answer{}, PC: []Answer{}}
		if !m.Fainted {
			m.Party = d.answers(f.fighter, party)
			m.PC = d.answers(f.fighter, boxes)
			m.PC = m.PC[:min(3, len(m.PC))]
			if f.on && len(m.Party) > 0 && m.Party[0].Wins && !onField[m.Party[0].uid] {
				top := m.Party[0]
				if better[f.uid] = top.Nickname; top.Nickname == "" {
					better[f.uid] = top.Species.Name
				}
			}
		}
		out.Matchups = append(out.Matchups, m)
	}
	for _, me := range mine {
		for _, f := range foes {
			if me.hp > 0 && f.hp > 0 {
				out.Turns = append(out.Turns, d.turn(me, f, better[f.uid]))
			}
		}
	}
	if b.Kind == "wild" {
		caught := map[int]bool{}
		for _, id := range st.Pokedex.CaughtIDs {
			caught[id] = true
		}
		var balls []ItemStack
		for _, p := range st.Bag {
			if p.Pocket == "balls" {
				balls = p.Items
			}
		}
		for _, f := range foes {
			if c := d.catches(f, balls, caught); c != nil {
				out.Catches = append(out.Catches, *c)
			}
		}
	}
	return out
}
