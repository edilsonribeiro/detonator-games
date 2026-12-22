package games

import (
	"encoding/binary"
	"time"
)

// gen3 describes where a generation 3 Pokémon game keeps its state.
// The save blocks move around in RAM, so they are reached through three pointers.
type gen3 struct {
	id     string
	names  []string // matched inside the content name, lower case
	crc32  []string // when set, the profile is matched only by ROM checksum
	layout *gen3Layout

	pointers                                                   uint32 // SaveBlock1, SaveBlock2 and PokemonStorage pointers, 4 bytes each
	partyCount, party, enemyParty                              uint32
	battleMons, battlersCount, battleType, inBattle            uint32
	saveBlock1Len, saveBlock2Len, storageLen, battleMonsLength int
}

// storageLen: current box (4) + 14 boxes × 30 Pokémon × 80 bytes + 14 box names × 9.
const gen3Storage = 4 + 14*30*80 + 14*9

var gen3Profiles = []*gen3{
	{ // FireRed (USA) Rev 1: checked against a running game by the prototype.
		id: "pokemon-firered", names: []string{"firered", "fire red"}, layout: fireRedLayout,
		pointers:   0x03005008,
		partyCount: 0x02024029, party: 0x02024284, enemyParty: 0x0202402C,
		battleMons: 0x02023BE4, battlersCount: 0x02023BCC, battleType: 0x02022B4C, inBattle: 0x030030F0 + 0x439,
		saveBlock1Len: 0x3D68, saveBlock2Len: 0xF24, storageLen: gen3Storage, battleMonsLength: 0x58 * 4,
	},
	{ // Emerald (USA): addresses from the pokeemerald symbol file. NOT yet checked against a running game.
		id: "pokemon-emerald", names: []string{"emerald"}, layout: emeraldLayout,
		pointers:   0x03005D8C,
		partyCount: 0x020244E9, party: 0x020244EC, enemyParty: 0x02024744,
		battleMons: 0x02024084, battlersCount: 0x0202406C, battleType: 0x02022FEC, inBattle: 0x030022C0 + 0x439,
		saveBlock1Len: 0x3D88, saveBlock2Len: 0xF2C, storageLen: 0x83D0, battleMonsLength: 0x58 * 4,
	},
	{ // Emerald built from the pokeemerald sources with `make modern`: the compiler places RAM differently.
		// Addresses from that build's .map file, checked against a running game by the prototype.
		// Such builds usually keep the original file name, so they are matched by checksum only.
		id: "pokemon-emerald", crc32: []string{"79e98d22"}, layout: emeraldLayout,
		pointers:   0x030071F0,
		partyCount: 0x02036FF1, party: 0x02036FF4, enemyParty: 0x0203724C,
		battleMons: 0x02001438, battlersCount: 0x0200141C, battleType: 0x0200039C, inBattle: 0x030036CC + 0x439,
		saveBlock1Len: 0x3D88, saveBlock2Len: 0xF2C, storageLen: 0x83D0, battleMonsLength: 0x58 * 4,
	},
}

func (g *gen3) ID() string { return g.id }

const second = time.Second

func (g *gen3) Regions(mem Memory) []Region {
	out := []Region{
		{"pointers", g.pointers, 12, second},
		{"in_battle", g.inBattle, 1, second},
		{"party_count", g.partyCount, 1, second},
		{"party", g.party, 600, second},
	}
	if p := mem("pointers"); len(p) == 12 {
		add := func(name string, at int, length int, every time.Duration) {
			if addr := binary.LittleEndian.Uint32(p[at:]); inWorkRAM(addr, length) {
				out = append(out, Region{name, addr, length, every})
			}
		}
		add("saveblock1", 0, g.saveBlock1Len, 2*second)
		add("saveblock2", 4, g.saveBlock2Len, 2*second)
		add("storage", 8, g.storageLen, 10*second) // the PC boxes are big and change rarely
	}
	if f := mem("in_battle"); len(f) == 1 && f[0]>>1&1 == 1 {
		out = append(out,
			Region{"battle_type", g.battleType, 4, second},
			Region{"battlers_count", g.battlersCount, 1, second},
			Region{"battle_mons", g.battleMons, g.battleMonsLength, second},
			Region{"enemy_party", g.enemyParty, 600, second},
		)
	}
	return out
}

// inWorkRAM reports whether a pointer read from the game is a sane place for a save block (the GBA's EWRAM).
// A pointer is game data: it must never make the agent read somewhere unexpected.
func inWorkRAM(addr uint32, length int) bool {
	return addr >= 0x02000000 && uint64(addr)+uint64(length) <= 0x02040000
}
