package games

import (
	"encoding/binary"
	"reflect"
	"testing"
)

// The data in these tests is made up: no names or numbers from a real game.
// The decoder was also compared, field by field, with the Python prototype on real saves
// (6 saves, 240 Pokémon); those saves are private and are not part of the repository.

var testData = &Data{
	Species: []Species{
		{},
		{Name: "TESTMON", Types: []string{"FIRE"}, BaseStats: [6]int{45, 49, 49, 45, 65, 65}, Growth: "MEDIUM_SLOW", Abilities: [2]string{"FIRST", ""}},
		{Name: "OTHERMON", Types: []string{"WATER", "ICE"}, BaseStats: [6]int{1, 90, 45, 40, 30, 30}, Growth: "FAST", Abilities: [2]string{"FIRST", "SECOND"}},
	},
	Moves:              []string{"", "MOVE ONE", "MOVE TWO", "MOVE THREE"},
	Items:              []string{"", "ITEM ONE", "ITEM TWO", "ITEM THREE"},
	Abilities:          []string{"", "FIRST", "SECOND"},
	NationalToInternal: []int{0, 1, 2},
}

func encodeText(s string, size int) []byte {
	out := make([]byte, size)
	for i := range out {
		out[i] = 0xFF
	}
	for i, r := range s {
		switch {
		case r >= 'A' && r <= 'Z':
			out[i] = byte(0xBB + r - 'A')
		case r >= 'a' && r <= 'z':
			out[i] = byte(0xD5 + r - 'a')
		case r == ' ':
			out[i] = 0
		}
	}
	return out
}

type mon struct {
	personality, otID  uint32
	species, item, exp int
	moves              [4]int
	pp                 [4]byte
	ivs                [6]int
	evs                [6]byte
	egg, secondAbility bool
	nickname           string
	// party only
	level, hp, maxHP int
	status           uint32
	stats            [5]int
}

// box builds the 80 bytes the game stores for a Pokémon, encrypted and shuffled as the game does.
func (p mon) box() []byte {
	blocks := map[byte][]byte{'G': make([]byte, 12), 'A': make([]byte, 12), 'E': make([]byte, 12), 'M': make([]byte, 12)}
	binary.LittleEndian.PutUint16(blocks['G'][0:], uint16(p.species))
	binary.LittleEndian.PutUint16(blocks['G'][2:], uint16(p.item))
	binary.LittleEndian.PutUint32(blocks['G'][4:], uint32(p.exp))
	blocks['G'][9] = 70
	for i := 0; i < 4; i++ {
		binary.LittleEndian.PutUint16(blocks['A'][2*i:], uint16(p.moves[i]))
		blocks['A'][8+i] = p.pp[i]
	}
	copy(blocks['E'], p.evs[:])
	var bits uint32
	for i, iv := range p.ivs {
		bits |= uint32(iv) << (5 * i)
	}
	if p.egg {
		bits |= 1 << 30
	}
	if p.secondAbility {
		bits |= 1 << 31
	}
	binary.LittleEndian.PutUint32(blocks['M'][4:], bits)

	out := make([]byte, 80)
	binary.LittleEndian.PutUint32(out[0:], p.personality)
	binary.LittleEndian.PutUint32(out[4:], p.otID)
	copy(out[8:18], encodeText(p.nickname, 10))
	sum := 0
	for i, letter := range []byte(gen3Orders[p.personality%24]) {
		copy(out[32+12*i:], blocks[letter])
	}
	for i := 32; i < 80; i += 2 {
		sum += int(binary.LittleEndian.Uint16(out[i:]))
	}
	binary.LittleEndian.PutUint16(out[28:], uint16(sum))
	for i := 32; i < 80; i += 4 {
		binary.LittleEndian.PutUint32(out[i:], binary.LittleEndian.Uint32(out[i:])^p.personality^p.otID)
	}
	return out
}

// party adds what the game keeps only for the six Pokémon being carried.
func (p mon) party() []byte {
	out := append(p.box(), make([]byte, 20)...)
	binary.LittleEndian.PutUint32(out[80:], p.status)
	out[84] = byte(p.level)
	binary.LittleEndian.PutUint16(out[86:], uint16(p.hp))
	binary.LittleEndian.PutUint16(out[88:], uint16(p.maxHP))
	for i, v := range p.stats {
		binary.LittleEndian.PutUint16(out[90+2*i:], uint16(v))
	}
	return out
}

var carried = mon{
	personality: 0x12345678, otID: 0x0000ABCD, species: 2, item: 3, exp: 5000,
	moves: [4]int{1, 3, 0, 0}, pp: [4]byte{35, 5}, ivs: [6]int{31, 0, 15, 7, 30, 1}, evs: [6]byte{252, 0, 4, 100, 0, 6},
	secondAbility: true, nickname: "Buddy",
	level: 21, hp: 40, maxHP: 55, status: 0x40, stats: [5]int{30, 31, 32, 33, 34},
}

func TestPartyPokemon(t *testing.T) {
	p := gen3Pokemon(carried.party(), testData)
	if p == nil {
		t.Fatal("not decoded")
	}
	want := Pokemon{
		UID: "123456780000abcd", Species: Named{2, "OTHERMON"}, Nickname: "Buddy", Types: []string{"WATER", "ICE"},
		Level: 21, HP: 40, MaxHP: 55, Status: "PAR", Item: &Named{3, "ITEM THREE"},
		Nature: gen3Natures[0x12345678%25], Ability: "SECOND", AbilitySlot: 1,
		Exp: 5000, ExpLevel: 4 * 21 * 21 * 21 / 5, ExpNext: 4 * 22 * 22 * 22 / 5, Friendship: 70,
		Moves: []Move{{1, "MOVE ONE", 35}, {3, "MOVE THREE", 5}},
		Stats: Stats{55, 30, 31, 32, 33, 34}, IVs: Stats{31, 0, 15, 7, 30, 1}, EVs: Stats{252, 0, 4, 100, 0, 6},
	}
	if !reflect.DeepEqual(*p, want) {
		t.Errorf("got  %+v\nwant %+v", *p, want)
	}
}

func TestEveryBlockOrderDecodes(t *testing.T) {
	for personality := uint32(100); personality < 124; personality++ {
		m := carried
		m.personality = personality
		p := gen3Pokemon(m.party(), testData)
		if p == nil || p.Species.ID != 2 || p.Exp != 5000 || len(p.Moves) != 2 || p.EVs.HP != 252 || p.IVs.SpAttack != 30 {
			t.Errorf("personality %d (order %s): %+v", personality, gen3Orders[personality%24], p)
		}
	}
}

func TestEmptyAndCorruptedSlots(t *testing.T) {
	if gen3Pokemon(make([]byte, 100), testData) != nil {
		t.Error("empty slot decoded")
	}
	raw := carried.party()
	raw[40] ^= 1 // memory caught in the middle of a change fails the game's checksum
	if gen3Pokemon(raw, testData) != nil {
		t.Error("corrupted data decoded")
	}
	if gen3Pokemon(make([]byte, 10), testData) != nil {
		t.Error("short data decoded")
	}
}

func TestShinyAndEgg(t *testing.T) {
	m := carried
	m.personality, m.otID, m.egg = 0x00010003, 0x00020007, true // 1 ^ 3 ^ 2 ^ 7 = 7 < 8
	p := gen3Pokemon(m.party(), testData)
	if !p.Shiny || !p.Egg {
		t.Errorf("shiny %v egg %v", p.Shiny, p.Egg)
	}
	m.otID = 0x00020008 // 1 ^ 3 ^ 2 ^ 8 = 8: just not shiny
	if gen3Pokemon(m.party(), testData).Shiny {
		t.Error("shiny at the threshold")
	}
	if gen3Pokemon(carried.party(), testData).Shiny {
		t.Error("ordinary Pokémon marked shiny")
	}
}

func TestBoxedPokemonGetsLevelAndStatsFromTheDataPack(t *testing.T) {
	// MEDIUM_SLOW: level 12 at 973 exp, level 13 at 1261
	m := mon{personality: 25 * 24 * 7, otID: 1, species: 1, exp: 1000, ivs: [6]int{31, 31, 31, 31, 31, 31}}
	p := gen3Pokemon(m.box(), testData)
	if p.Level != 12 || p.ExpLevel != 973 || p.ExpNext != 1261 || p.Nature != "Hardy" || p.Ability != "FIRST" {
		t.Fatalf("level %d (%d..%d) %s %s", p.Level, p.ExpLevel, p.ExpNext, p.Nature, p.Ability)
	}
	// HP = (2×45+31)×12/100 + 12 + 10; the others = (2×base+31)×12/100 + 5, neutral nature
	if want := (Stats{36, 20, 20, 19, 24, 24}); p.Stats != want || p.HP != 36 || p.MaxHP != 36 {
		t.Errorf("stats %+v", p.Stats)
	}
	m.exp = 973
	if gen3Pokemon(m.box(), testData).Level != 12 {
		t.Error("exactly the experience of a level must be that level")
	}
	// without a data pack: ids only, and no invented level
	p = gen3Pokemon(m.box(), nil)
	if p.Species.ID != 1 || p.Species.Name != "" || p.Level != 0 || p.Stats != (Stats{}) {
		t.Errorf("without data: %+v", p)
	}
}

func TestNatureChangesStats(t *testing.T) {
	base, ivs, evs := [6]int{50, 100, 100, 100, 100, 100}, [6]int{}, [6]int{}
	neutral := calcStats(base, 100, ivs, evs, 0)
	adamant := calcStats(base, 100, ivs, evs, 3) // + Attack, − Sp. Attack
	if neutral != [6]int{210, 205, 205, 205, 205, 205} || adamant != [6]int{210, 225, 205, 205, 184, 205} {
		t.Errorf("neutral %v adamant %v", neutral, adamant)
	}
	if one := calcStats([6]int{1, 90, 45, 40, 30, 30}, 50, ivs, evs, 0); one[0] != 1 {
		t.Errorf("a species with 1 base HP has %d HP", one[0])
	}
}

func TestExperienceCurves(t *testing.T) {
	for growth, at100 := range map[string]int{"FAST": 800000, "MEDIUM_FAST": 1000000, "MEDIUM_SLOW": 1059860,
		"SLOW": 1250000, "ERRATIC": 600000, "FLUCTUATING": 1640000} {
		if got := expForLevel(growth, 100); got != at100 {
			t.Errorf("%s at level 100: %d, want %d", growth, got, at100)
		}
		for n := 2; n <= 100; n++ {
			if expForLevel(growth, n) <= expForLevel(growth, n-1) {
				t.Errorf("%s does not grow at level %d", growth, n)
			}
		}
		if expForLevel(growth, 1) != 0 {
			t.Errorf("%s level 1", growth)
		}
	}
}

func TestText(t *testing.T) {
	if got := gen3Text(append(encodeText("Ash K", 7), 0xBB)); got != "Ash K" {
		t.Errorf("%q", got)
	}
	if got := gen3Text([]byte{0xA1, 0xAA, 0xAB, 0x01}); got != "09!?" {
		t.Errorf("%q", got)
	}
}

// memoryOf builds the regions a game would have, for one of the profiles.
func memoryOf(g *gen3, fill func(sb1, sb2, storage []byte)) (map[string][]byte, Memory) {
	l := g.layout
	sb1, sb2, storage := make([]byte, g.saveBlock1Len), make([]byte, g.saveBlock2Len), make([]byte, g.storageLen)
	const key = 0xA1B2C3D4
	copy(sb2, encodeText("TESTER", 8))
	sb2[8] = 1
	binary.LittleEndian.PutUint16(sb2[l.playTime:], 12)
	sb2[l.playTime+2], sb2[l.playTime+3] = 5, 9
	binary.LittleEndian.PutUint32(sb2[l.key:], key)
	sb2[l.caught], sb2[l.seen] = 0b10, 0b11
	binary.LittleEndian.PutUint32(sb1[l.money:], 12345^key)
	binary.LittleEndian.PutUint16(sb1[l.coins:], 777^(key&0xFFFF))
	binary.LittleEndian.PutUint16(sb1[0:], 0xFFFE) // x = −2
	binary.LittleEndian.PutUint16(sb1[2:], 9)
	sb1[4], sb1[5] = 3, 1
	for _, badge := range []int{0, 2} {
		n := l.firstBadgeFlag + badge
		sb1[l.flags+n/8] |= 1 << (n % 8)
	}
	put := func(at, id, quantity int, k uint16) {
		binary.LittleEndian.PutUint16(sb1[at:], uint16(id))
		binary.LittleEndian.PutUint16(sb1[at+2:], uint16(quantity)^k)
	}
	put(l.pockets[0].at, 1, 5, key&0xFFFF)
	put(l.pockets[0].at+8, 2, 99, key&0xFFFF) // a gap before it: empty slots are skipped
	put(l.pockets[2].at, 3, 10, key&0xFFFF)
	put(l.pcItems.at, 2, 7, 0) // items in the PC are not encrypted
	storage[0] = 4
	copy(storage[4+(3*30+2)*80:], mon{personality: 0, otID: 9, species: 1, exp: 1000}.box())
	copy(storage[4+420*80+3*9:], encodeText("BOX D", 9))
	if fill != nil {
		fill(sb1, sb2, storage)
	}
	party := append(carried.party(), make([]byte, 500)...)
	regions := map[string][]byte{"saveblock1": sb1, "saveblock2": sb2, "storage": storage, "party": party, "party_count": {1}, "in_battle": {0}}
	return regions, func(name string) []byte { return regions[name] }
}

func TestStateOfBothGames(t *testing.T) {
	for _, g := range gen3Profiles {
		_, mem := memoryOf(g, nil)
		st, ok := g.State(mem, testData).(*Gen3State)
		if !ok {
			t.Fatalf("%s: no state", g.id)
		}
		if want := (Player{"TESTER", "female", "12:05:09", 12345, 777}); st.Player != want {
			t.Errorf("%s player: %+v", g.id, st.Player)
		}
		if !reflect.DeepEqual(st.Badges, []bool{true, false, true, false, false, false, false, false}) {
			t.Errorf("%s badges: %v", g.id, st.Badges)
		}
		if st.Pokedex.Caught != 1 || st.Pokedex.Seen != 2 || !reflect.DeepEqual(st.Pokedex.CaughtIDs, []int{2}) {
			t.Errorf("%s pokedex: %+v", g.id, st.Pokedex)
		}
		if want := (Location{3, 1, -2, 9}); st.Location != want {
			t.Errorf("%s location: %+v", g.id, st.Location)
		}
		if len(st.Party) != 1 || st.Party[0].Nickname != "Buddy" {
			t.Errorf("%s party: %+v", g.id, st.Party)
		}
		wantBag := []Pocket{
			{"items", []ItemStack{{1, "ITEM ONE", 5}, {2, "ITEM TWO", 99}}}, {"key_items", []ItemStack{}},
			{"balls", []ItemStack{{3, "ITEM THREE", 10}}}, {"tms_hms", []ItemStack{}}, {"berries", []ItemStack{}},
		}
		if !reflect.DeepEqual(st.Bag, wantBag) {
			t.Errorf("%s bag: %+v", g.id, st.Bag)
		}
		pc := st.PC
		if pc == nil || pc.CurrentBox != 4 || len(pc.Boxes) != 14 || pc.Boxes[3].Name != "BOX D" || len(pc.Boxes[3].Pokemon) != 1 ||
			pc.Boxes[3].Pokemon[0].Level != 12 || len(pc.Boxes[0].Pokemon) != 0 || !reflect.DeepEqual(pc.Items, []ItemStack{{2, "ITEM TWO", 7}}) {
			t.Errorf("%s pc: %+v", g.id, pc)
		}
		if st.Battle != nil {
			t.Errorf("%s: battle outside a battle", g.id)
		}
	}
}

func TestStateWaitsForWhatItNeeds(t *testing.T) {
	g := gen3Profiles[0]
	regions, mem := memoryOf(g, nil)
	for _, name := range []string{"saveblock1", "saveblock2", "party", "party_count"} {
		kept := regions[name]
		delete(regions, name)
		if g.State(mem, testData) != nil {
			t.Errorf("state without %s", name)
		}
		regions[name] = kept
	}
	delete(regions, "storage") // the boxes come later: everything else is already shown
	st := g.State(mem, nil).(*Gen3State)
	if st.PC != nil || st.Player.Name != "TESTER" || st.Party[0].Species.Name != "" || st.Bag[0].Items[0].Name != "" || len(st.Pokedex.CaughtIDs) != 0 {
		t.Errorf("state without boxes and without data pack: %+v", st)
	}
}

func battler(species int, hp int, nickname string) []byte {
	b := make([]byte, 0x58)
	binary.LittleEndian.PutUint16(b[0:], uint16(species))
	for i, v := range []int{11, 12, 13, 14, 15} {
		binary.LittleEndian.PutUint16(b[2+2*i:], uint16(v))
	}
	binary.LittleEndian.PutUint16(b[12:], 2)
	for i := 24; i < 32; i++ {
		b[i] = 6
	}
	b[25], b[31] = 8, 5 // +2 attack, −1 evasion
	b[32], b[33], b[34], b[36], b[42] = 2, 10, 10, 15, 33
	binary.LittleEndian.PutUint16(b[40:], uint16(hp))
	binary.LittleEndian.PutUint16(b[44:], 99)
	binary.LittleEndian.PutUint16(b[46:], 1)
	copy(b[48:], encodeText(nickname, 11))
	binary.LittleEndian.PutUint32(b[76:], 0x10)
	binary.LittleEndian.PutUint32(b[0x48:], 5)
	binary.LittleEndian.PutUint32(b[0x54:], 6)
	return b
}

func TestBattle(t *testing.T) {
	g := gen3Profiles[0]
	regions, mem := memoryOf(g, nil)
	regions["in_battle"] = []byte{2}
	if g.State(mem, testData).(*Gen3State).Battle != nil {
		t.Error("battle before its regions arrived")
	}
	regions["battle_type"] = []byte{8, 0, 0, 0} // against a trainer, single
	regions["battlers_count"] = []byte{2}
	regions["battle_mons"] = append(append(battler(2, 40, "Mine"), battler(1, 77, "Theirs")...), make([]byte, 2*0x58)...)
	enemy := carried
	enemy.nickname = "Foe"
	regions["enemy_party"] = append(append(enemy.party(), make([]byte, 100)...), append(enemy.party(), make([]byte, 300)...)...)

	battle := g.State(mem, testData).(*Gen3State).Battle
	if battle == nil || battle.Kind != "trainer" || battle.Double || len(battle.Field) != 2 || len(battle.OpponentParty) != 2 {
		t.Fatalf("battle: %+v", battle)
	}
	want := Battler{
		Side: "opponent", UID: "0000000500000006", Species: Named{1, "TESTMON"}, Nickname: "Theirs", Types: []string{"FIRE"},
		Level: 33, HP: 77, MaxHP: 99, Status: "BRN", Item: &Named{1, "ITEM ONE"}, Ability: "SECOND",
		Moves: []Move{{2, "MOVE TWO", 15}}, Stats: Stats{99, 11, 12, 13, 14, 15},
		Stages: map[string]int{"attack": 2, "evasion": -1},
		Shiny:  true, // 5 ^ 6 = 3, under 8
	}
	if !reflect.DeepEqual(battle.Field[1], want) {
		t.Errorf("got  %+v\nwant %+v", battle.Field[1], want)
	}
	if battle.Field[0].Side != "player" || battle.Field[0].Nickname != "Mine" {
		t.Errorf("player side: %+v", battle.Field[0])
	}

	regions["battle_type"] = []byte{1, 0, 0, 0} // wild, double: the opponent's party is not a trainer's team
	if b := g.State(mem, testData).(*Gen3State).Battle; b.Kind != "wild" || !b.Double || len(b.OpponentParty) != 0 {
		t.Errorf("wild battle: %+v", b)
	}
}
