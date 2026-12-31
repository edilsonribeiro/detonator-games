package games

import (
	"encoding/binary"
	"fmt"
)

// What a generation 3 game's memory says, in a shape the page can show.
// Ids are always present; names come from the data pack and are empty without one.

type Named struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

type Stats struct {
	HP        int `json:"hp"`
	Attack    int `json:"attack"`
	Defense   int `json:"defense"`
	Speed     int `json:"speed"`
	SpAttack  int `json:"sp_attack"`
	SpDefense int `json:"sp_defense"`
}

type Move struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	PP   int    `json:"pp"`
}

type Pokemon struct {
	UID         string   `json:"uid"` // the same Pokémon across readings
	Species     Named    `json:"species"`
	Nickname    string   `json:"nickname"`
	Types       []string `json:"types"`
	Level       int      `json:"level"`
	HP          int      `json:"hp"`
	MaxHP       int      `json:"max_hp"`
	Status      string   `json:"status"`
	Item        *Named   `json:"item"`
	Nature      string   `json:"nature"`
	Ability     string   `json:"ability"`
	AbilitySlot int      `json:"ability_slot"`
	Exp         int      `json:"exp"`
	ExpLevel    int      `json:"exp_this_level"`
	ExpNext     int      `json:"exp_next_level"`
	Friendship  int      `json:"friendship"`
	Moves       []Move   `json:"moves"`
	Stats       Stats    `json:"stats"`
	IVs         Stats    `json:"ivs"`
	EVs         Stats    `json:"evs"`
	Egg         bool     `json:"egg"`
	Shiny       bool     `json:"shiny"`
}

type Player struct {
	Name     string `json:"name"`
	Gender   string `json:"gender"`
	PlayTime string `json:"play_time"`
	Money    int    `json:"money"`
	Coins    int    `json:"coins"`
}

type Pokedex struct {
	Caught    int   `json:"caught"`
	Seen      int   `json:"seen"`
	CaughtIDs []int `json:"caught_species"` // internal species ids; needs the data pack
}

type Location struct {
	MapGroup int `json:"map_group"`
	MapNum   int `json:"map_num"`
	X        int `json:"x"`
	Y        int `json:"y"`
}

type ItemStack struct {
	ID       int    `json:"id"`
	Name     string `json:"name"`
	Quantity int    `json:"quantity"`
}

type Pocket struct {
	Pocket string      `json:"pocket"`
	Items  []ItemStack `json:"items"`
}

type Box struct {
	Name    string    `json:"name"`
	Pokemon []Pokemon `json:"pokemon"`
}

type PC struct {
	CurrentBox int         `json:"current_box"`
	Boxes      []Box       `json:"boxes"`
	Items      []ItemStack `json:"items"`
}

type Battler struct {
	Side     string         `json:"side"` // "player" or "opponent"
	UID      string         `json:"uid"`
	Species  Named          `json:"species"`
	Nickname string         `json:"nickname"`
	Types    []string       `json:"types"`
	Level    int            `json:"level"`
	HP       int            `json:"hp"`
	MaxHP    int            `json:"max_hp"`
	Status   string         `json:"status"`
	Item     *Named         `json:"item"`
	Ability  string         `json:"ability"`
	Moves    []Move         `json:"moves"`
	Stats    Stats          `json:"stats"` // HP is the current maximum
	Stages   map[string]int `json:"stages"`
	Shiny    bool           `json:"shiny"`
}

type Battle struct {
	Kind          string    `json:"kind"` // "trainer" or "wild"
	Double        bool      `json:"double"`
	Field         []Battler `json:"field"`
	OpponentParty []Pokemon `json:"opponent_party"`
	Advice        *Advice   `json:"advice"` // null without a data pack that has the moves
}

// Gen3State is the decoded state of a generation 3 game.
type Gen3State struct {
	Player   Player    `json:"player"`
	Badges   []bool    `json:"badges"`
	Pokedex  Pokedex   `json:"pokedex"`
	Location Location  `json:"location"`
	Party    []Pokemon `json:"party"`
	Bag      []Pocket  `json:"bag"`
	PC       *PC       `json:"pc"`     // null until the boxes arrive
	Battle   *Battle   `json:"battle"` // null outside battles

	Place *Place      `json:"place"` // null without a data pack that has this game's maps
	Story *Story      `json:"story"` // null without a guide
	Team  []TeamGuide `json:"team"`  // the guide's team
}

var gen3Natures = [25]string{"Hardy", "Lonely", "Brave", "Adamant", "Naughty", "Bold", "Docile", "Relaxed",
	"Impish", "Lax", "Timid", "Hasty", "Serious", "Jolly", "Naive", "Modest", "Mild",
	"Quiet", "Bashful", "Rash", "Calm", "Gentle", "Sassy", "Careful", "Quirky"}

var gen3Types = [18]string{"NORMAL", "FIGHTING", "FLYING", "POISON", "GROUND", "ROCK", "BUG", "GHOST", "STEEL",
	"MYSTERY", "FIRE", "WATER", "GRASS", "ELECTRIC", "PSYCHIC", "ICE", "DRAGON", "DARK"}

// The four 12-byte blocks of a Pokémon (Growth, Attacks, EVs, Misc) are shuffled by personality % 24.
var gen3Orders = [24]string{"GAEM", "GAME", "GEAM", "GEMA", "GMAE", "GMEA", "AGEM", "AGME", "AEGM", "AEMG",
	"AMGE", "AMEG", "EGAM", "EGMA", "EAGM", "EAMG", "EMGA", "EMAG", "MGAE", "MGEA",
	"MAGE", "MAEG", "MEGA", "MEAG"}

var gen3Chars = func() map[byte]rune {
	m := map[byte]rune{0x00: ' ', 0xAB: '!', 0xAC: '?', 0xAD: '.', 0xAE: '-', 0xB0: '…', 0xB1: '“',
		0xB2: '”', 0xB3: '‘', 0xB4: '’', 0xB5: '♂', 0xB6: '♀', 0xB8: ',', 0xBA: '/', 0x1B: 'é'}
	for i := 0; i < 10; i++ {
		m[byte(0xA1+i)] = rune('0' + i)
	}
	for i := 0; i < 26; i++ {
		m[byte(0xBB+i)] = rune('A' + i)
		m[byte(0xD5+i)] = rune('a' + i)
	}
	return m
}()

// gen3Text decodes the games' own character set, up to the 0xFF terminator.
func gen3Text(b []byte) string {
	out := make([]rune, 0, len(b))
	for _, c := range b {
		if c == 0xFF {
			break
		}
		if r, ok := gen3Chars[c]; ok {
			out = append(out, r)
		} else {
			out = append(out, '?')
		}
	}
	return string(out)
}

func gen3Status(s uint32) string {
	switch {
	case s&0x7 != 0:
		return "SLP"
	case s&0x8 != 0:
		return "PSN"
	case s&0x10 != 0:
		return "BRN"
	case s&0x20 != 0:
		return "FRZ"
	case s&0x40 != 0:
		return "PAR"
	case s&0x80 != 0:
		return "TOX"
	}
	return ""
}

// expForLevel is the experience a species needs to reach a level, by growth curve.
func expForLevel(growth string, n int) int {
	if n <= 1 {
		return 0
	}
	c := n * n * n
	switch growth {
	case "FAST":
		return 4 * c / 5
	case "MEDIUM_SLOW":
		return 6*c/5 - 15*n*n + 100*n - 140
	case "SLOW":
		return 5 * c / 4
	case "ERRATIC":
		switch {
		case n <= 50:
			return c * (100 - n) / 50
		case n <= 68:
			return c * (150 - n) / 100
		case n <= 98:
			return c * ((1911 - 10*n) / 3) / 500
		}
		return c * (160 - n) / 100
	case "FLUCTUATING":
		switch {
		case n <= 15:
			return c * ((n+1)/3 + 24) / 50
		case n <= 36:
			return c * (n + 14) / 50
		}
		return c * (n/2 + 32) / 50
	}
	return c // MEDIUM_FAST
}

func statsOf(v [6]int) Stats { return Stats{v[0], v[1], v[2], v[3], v[4], v[5]} }

// calcStats computes the stats the game does not store for a boxed Pokémon.
func calcStats(base [6]int, level int, ivs, evs [6]int, nature int) [6]int {
	var out [6]int
	up, down := nature/5+1, nature%5+1 // 1 = Attack, 2 = Defense, 3 = Speed, 4 = Sp. Attack, 5 = Sp. Defense
	for i := range out {
		v := (2*base[i] + ivs[i] + evs[i]/4) * level / 100
		if i == 0 {
			out[0] = 1 // a species with 1 base HP always has 1 HP
			if base[0] > 1 {
				out[0] = v + level + 10
			}
			continue
		}
		v += 5
		if up != down {
			if i == up {
				v = v * 11 / 10
			} else if i == down {
				v = v * 9 / 10
			}
		}
		out[i] = v
	}
	return out
}

func le16(b []byte, at int) int    { return int(binary.LittleEndian.Uint16(b[at:])) }
func le32(b []byte, at int) uint32 { return binary.LittleEndian.Uint32(b[at:]) }

func isShiny(personality, otID uint32) bool {
	return (otID>>16)^(otID&0xFFFF)^(personality>>16)^(personality&0xFFFF) < 8
}

func namedItem(id int, data *Data) *Named {
	if id == 0 {
		return nil
	}
	return &Named{id, data.item(id)}
}

// gen3Pokemon decodes a Pokémon: 100 bytes in the party, 80 in a box. It returns nil for an empty
// slot and for data that fails the game's own checksum (memory caught in the middle of a change).
func gen3Pokemon(b []byte, data *Data) *Pokemon {
	if len(b) < 80 {
		return nil
	}
	personality, otID := le32(b, 0), le32(b, 4)
	if personality == 0 && otID == 0 {
		return nil
	}
	key := personality ^ otID
	var clear [48]byte
	sum := 0
	for i := 0; i < 48; i += 4 {
		binary.LittleEndian.PutUint32(clear[i:], le32(b, 32+i)^key)
	}
	for i := 0; i < 48; i += 2 {
		sum += le16(clear[:], i)
	}
	if sum&0xFFFF != le16(b, 28) {
		return nil
	}
	sub := map[byte][]byte{}
	for i, letter := range []byte(gen3Orders[personality%24]) {
		sub[letter] = clear[i*12 : (i+1)*12]
	}
	g, a, e, m := sub['G'], sub['A'], sub['E'], sub['M']

	speciesID, itemID, exp := le16(g, 0), le16(g, 2), int(le32(g, 4))
	bits := le32(m, 4)
	var ivs, evs [6]int
	for i := range ivs {
		ivs[i] = int(bits >> (5 * i) & 31)
		evs[i] = int(e[i])
	}
	nature := int(personality % 25)
	p := &Pokemon{
		UID:         fmt.Sprintf("%08x%08x", personality, otID),
		Species:     Named{ID: speciesID},
		Nickname:    gen3Text(b[8:18]),
		Types:       []string{},
		Item:        namedItem(itemID, data),
		Nature:      gen3Natures[nature],
		AbilitySlot: int(bits >> 31),
		Exp:         exp,
		Friendship:  int(g[9]),
		Moves:       []Move{},
		IVs:         statsOf(ivs),
		EVs:         statsOf(evs),
		Egg:         bits>>30&1 == 1,
		Shiny:       isShiny(personality, otID),
	}
	for i := 0; i < 4; i++ {
		if id := le16(a, 2*i); id != 0 {
			p.Moves = append(p.Moves, Move{id, data.move(id), int(a[8+i])})
		}
	}
	sp := data.species(speciesID)
	growth := "MEDIUM_FAST"
	if sp != nil {
		p.Species.Name, p.Types, growth = sp.Name, sp.Types, sp.Growth
		p.Ability = sp.Abilities[0]
		if p.AbilitySlot == 1 && sp.Abilities[1] != "" {
			p.Ability = sp.Abilities[1]
		}
		if p.Types == nil {
			p.Types = []string{}
		}
	}
	if len(b) >= 100 {
		p.Status, p.Level = gen3Status(le32(b, 80)), int(b[84])
		p.HP, p.MaxHP = le16(b, 86), le16(b, 88)
		p.Stats = Stats{p.MaxHP, le16(b, 90), le16(b, 92), le16(b, 94), le16(b, 96), le16(b, 98)}
	} else if sp != nil { // a boxed Pokémon: the game stores neither level nor stats
		for p.Level = 1; p.Level < 100 && expForLevel(growth, p.Level+1) <= exp; p.Level++ {
		}
		p.Stats = statsOf(calcStats(sp.BaseStats, p.Level, ivs, evs, nature))
		p.HP, p.MaxHP = p.Stats.HP, p.Stats.HP
	}
	if p.Level > 0 {
		p.ExpLevel, p.ExpNext = expForLevel(growth, p.Level), exp
		if p.Level < 100 {
			p.ExpNext = expForLevel(growth, p.Level+1)
		}
	}
	return p
}

var gen3StageNames = [8]string{"", "attack", "defense", "speed", "sp_attack", "sp_defense", "accuracy", "evasion"}

func gen3Type(id byte) string {
	if int(id) < len(gen3Types) {
		return gen3Types[id]
	}
	return ""
}

// gen3Battler decodes a Pokémon on the field (struct BattlePokemon, 0x58 bytes).
func gen3Battler(b []byte, data *Data) *Battler {
	speciesID := le16(b, 0)
	if speciesID == 0 {
		return nil
	}
	personality, otID := le32(b, 0x48), le32(b, 0x54)
	out := &Battler{
		UID:      fmt.Sprintf("%08x%08x", personality, otID),
		Species:  Named{ID: speciesID},
		Nickname: gen3Text(b[48:59]),
		Types:    []string{gen3Type(b[33])},
		Level:    int(b[42]),
		HP:       le16(b, 40),
		MaxHP:    le16(b, 44),
		Status:   gen3Status(le32(b, 76)),
		Item:     namedItem(le16(b, 46), data),
		Ability:  data.ability(int(b[32])),
		Moves:    []Move{},
		Stats:    Stats{le16(b, 44), le16(b, 2), le16(b, 4), le16(b, 6), le16(b, 8), le16(b, 10)},
		Stages:   map[string]int{},
		Shiny:    isShiny(personality, otID),
	}
	if b[34] != b[33] {
		out.Types = append(out.Types, gen3Type(b[34]))
	}
	if sp := data.species(speciesID); sp != nil {
		out.Species.Name = sp.Name
	}
	for i := 0; i < 4; i++ {
		if id := le16(b, 12+2*i); id != 0 {
			out.Moves = append(out.Moves, Move{id, data.move(id), int(b[36+i])})
		}
	}
	for i := 1; i < 8; i++ {
		if b[24+i] != 6 {
			out.Stages[gen3StageNames[i]] = int(b[24+i]) - 6
		}
	}
	return out
}

func gen3Party(raw []byte, count int, data *Data) []Pokemon {
	out := []Pokemon{}
	for i := 0; i < count && i < 6 && (i+1)*100 <= len(raw); i++ {
		if p := gen3Pokemon(raw[i*100:(i+1)*100], data); p != nil {
			out = append(out, *p)
		}
	}
	return out
}

func gen3Items(block []byte, at, count int, key uint16, data *Data) []ItemStack {
	out := []ItemStack{}
	for i := 0; i < count && at+4*i+4 <= len(block); i++ {
		id, quantity := le16(block, at+4*i), uint16(le16(block, at+4*i+2))
		if id != 0 {
			out = append(out, ItemStack{id, data.item(id), int(quantity ^ key)})
		}
	}
	return out
}

type gen3Pocket struct {
	name      string
	at, count int
}

// gen3Layout says where things are inside the save blocks. It depends on the game, not on the build.
type gen3Layout struct {
	money, coins, flags, firstBadgeFlag int // SaveBlock1 (the badge flag is a flag number)
	pcItems                             gen3Pocket
	pockets                             []gen3Pocket
	key, caught, seen, playTime         int         // SaveBlock2
	vars                                int         // SaveBlock1: 256 script variables of 2 bytes
	fieldBadges                         map[int]int // move id → badge, from 0
}

var (
	fireRedLayout = &gen3Layout{
		money: 0x290, coins: 0x294, flags: 0xEE0, firstBadgeFlag: 0x820,
		pcItems: gen3Pocket{"pc", 0x298, 30},
		pockets: []gen3Pocket{{"items", 0x310, 42}, {"key_items", 0x3B8, 30}, {"balls", 0x430, 13}, {"tms_hms", 0x464, 58}, {"berries", 0x54C, 43}},
		key:     0xF20, caught: 0x28, seen: 0x5C, playTime: 0x0E, vars: 0x1000,
		fieldBadges: map[int]int{moveCut: 1, moveStrength: 3, moveSurf: 4, moveRockSmash: 5, moveWaterfall: 6},
	}
	emeraldLayout = &gen3Layout{
		money: 0x490, coins: 0x494, flags: 0x1270, firstBadgeFlag: 0x867,
		pcItems: gen3Pocket{"pc", 0x498, 50},
		pockets: []gen3Pocket{{"items", 0x560, 30}, {"key_items", 0x5D8, 30}, {"balls", 0x650, 16}, {"tms_hms", 0x690, 64}, {"berries", 0x790, 46}},
		key:     0xAC, caught: 0x28, seen: 0x5C, playTime: 0x0E, vars: 0x139C,
		fieldBadges: map[int]int{moveCut: 0, moveRockSmash: 2, moveStrength: 3, moveSurf: 4, moveWaterfall: 7},
	}
)

func popcount(b []byte) (n int) {
	for _, x := range b {
		for ; x != 0; x &= x - 1 {
			n++
		}
	}
	return n
}

// State decodes what has arrived. It returns nil until both save blocks and the party are there.
func (g *gen3) State(mem Memory, data *Data) any {
	sb1, sb2, party, count := mem("saveblock1"), mem("saveblock2"), mem("party"), mem("party_count")
	l := g.layout
	if len(sb1) < g.saveBlock1Len || len(sb2) < g.saveBlock2Len || len(party) < 600 || len(count) < 1 {
		return nil
	}
	key := le32(sb2, l.key)
	flag := func(n int) bool { return sb1[l.flags+n/8]>>(n%8)&1 == 1 }

	st := &Gen3State{
		Player: Player{
			Name:     gen3Text(sb2[0:8]),
			Gender:   map[bool]string{false: "male", true: "female"}[sb2[8] != 0],
			PlayTime: fmt.Sprintf("%d:%02d:%02d", le16(sb2, l.playTime), sb2[l.playTime+2], sb2[l.playTime+3]),
			Money:    int(le32(sb1, l.money) ^ key),
			Coins:    int(uint16(le16(sb1, l.coins)) ^ uint16(key)),
		},
		Pokedex: Pokedex{Caught: popcount(sb2[l.caught : l.caught+49]), Seen: popcount(sb2[l.seen : l.seen+49]), CaughtIDs: []int{}},
		Location: Location{
			X: int(int16(le16(sb1, 0))), Y: int(int16(le16(sb1, 2))), MapGroup: int(sb1[4]), MapNum: int(sb1[5]),
		},
		Party: gen3Party(party, int(count[0]), data),
	}
	for i := 0; i < 8; i++ {
		st.Badges = append(st.Badges, flag(l.firstBadgeFlag+i))
	}
	if data != nil {
		for n := 1; n <= 386 && n < len(data.NationalToInternal); n++ {
			if sb2[l.caught+(n-1)/8]>>((n-1)%8)&1 == 1 {
				st.Pokedex.CaughtIDs = append(st.Pokedex.CaughtIDs, data.NationalToInternal[n])
			}
		}
	}
	for _, p := range l.pockets {
		st.Bag = append(st.Bag, Pocket{p.name, gen3Items(sb1, p.at, p.count, uint16(key), data)})
	}

	if raw := mem("storage"); len(raw) >= gen3Storage {
		pc := &PC{CurrentBox: int(raw[0]), Items: gen3Items(sb1, l.pcItems.at, l.pcItems.count, 0, data)}
		for box := 0; box < 14; box++ {
			names := 4 + 420*80 + box*9
			b := Box{Name: gen3Text(raw[names : names+9]), Pokemon: []Pokemon{}}
			for i := 0; i < 30; i++ {
				at := 4 + (box*30+i)*80
				if p := gen3Pokemon(raw[at:at+80], data); p != nil {
					b.Pokemon = append(b.Pokemon, *p)
				}
			}
			pc.Boxes = append(pc.Boxes, b)
		}
		st.PC = pc
	}

	if f := mem("in_battle"); len(f) == 1 && f[0]>>1&1 == 1 {
		kind, n, mons, enemies := mem("battle_type"), mem("battlers_count"), mem("battle_mons"), mem("enemy_party")
		if len(kind) == 4 && len(n) == 1 && len(mons) == g.battleMonsLength && len(enemies) == 600 {
			flags := le32(kind, 0)
			battle := &Battle{Kind: "wild", Double: flags&1 == 1, Field: []Battler{}, OpponentParty: []Pokemon{}}
			for i := 0; i < int(n[0]) && i < 4; i++ {
				if b := gen3Battler(mons[i*0x58:(i+1)*0x58], data); b != nil {
					b.Side = map[bool]string{true: "player", false: "opponent"}[i%2 == 0]
					battle.Field = append(battle.Field, *b)
				}
			}
			if flags&8 != 0 {
				battle.Kind = "trainer"
				battle.OpponentParty = gen3Party(enemies, 6, data) // the count is not reliable; empty slots are skipped
			}
			st.Battle = battle
		}
	}

	s := save{flags: sb1[l.flags:l.vars], vars: sb1[l.vars : l.vars+512], badges: st.Badges, items: map[int]bool{}}
	for _, p := range st.Bag {
		for _, i := range p.Items {
			s.items[i.ID] = true
		}
	}
	st.Place = l.place(st.Location, data, s, st.Party)
	if data != nil {
		st.Story, st.Team = data.Guide.story(s), data.Guide.team(st.Party, data)
	}
	if st.Battle != nil {
		st.Battle.Advice = data.advise(st)
	}
	return st
}

// Gen3Text and Gen3TypeName are the parts of the decoder the pack generator needs too.
func Gen3Text(b []byte) string { return gen3Text(b) }

func Gen3TypeName(id byte) string { return gen3Type(id) }
