// Package romdata builds a data pack from the user's own copy of a generation 3 game.
//
// Nothing here depends on where a particular build keeps its tables: each table is found by what it
// looks like (the first moves' powers, the first species' base stats, chains of valid pointers), so
// revisions and builds made from the community sources work too. English versions only.
package romdata

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strings"

	"github.com/edilsonribeiro/detonator-games/server/internal/games"
)

const (
	numSpecies   = 412
	numMoves     = 355
	numAbilities = 78
	romBase      = 0x08000000
)

type rom struct {
	b      []byte
	family string // "frlg", "emerald" or "rs"
}

var versions = map[string]struct{ family, profile string }{
	"BPRE": {"frlg", "pokemon-firered"},
	"BPGE": {"frlg", "pokemon-leafgreen"},
	"BPEE": {"emerald", "pokemon-emerald"},
	"AXVE": {"rs", "pokemon-ruby"},
	"AXPE": {"rs", "pokemon-sapphire"},
}

func (r *rom) ok(at, n int) bool { return at >= 0 && n >= 0 && at <= len(r.b)-n }
func (r *rom) u8(at int) int {
	if !r.ok(at, 1) {
		return 0
	}
	return int(r.b[at])
}
func (r *rom) u16(at int) int {
	if !r.ok(at, 2) {
		return 0
	}
	return int(binary.LittleEndian.Uint16(r.b[at:]))
}
func (r *rom) s16(at int) int { return int(int16(r.u16(at))) }
func (r *rom) u32(at int) int {
	if !r.ok(at, 4) {
		return 0
	}
	return int(binary.LittleEndian.Uint32(r.b[at:]))
}

// ptr follows a pointer to a place inside the ROM, or returns -1.
func (r *rom) ptr(at int) int {
	if p := r.u32(at) - romBase; p > 0 && p < len(r.b) {
		return p
	}
	return -1
}

func (r *rom) text(at, max int) string {
	if !r.ok(at, 1) {
		return ""
	}
	b := r.b[at:min(at+max, len(r.b))]
	if i := bytes.Index(b, []byte{0x55, 0x56, 0x57, 0x58, 0x59}); i >= 0 && !bytes.Contains(b[:i], []byte{0xFF}) {
		return games.Gen3Text(b[:i]) + "POKéBLOCK" + games.Gen3Text(b[i+5:]) // one word drawn as five characters
	}
	return games.Gen3Text(b)
}

// find is the first place where pattern appears and check agrees, or -1.
func (r *rom) find(pattern []byte, check func(at int) bool) int {
	for from := 0; ; {
		i := bytes.Index(r.b[from:], pattern)
		if i < 0 {
			return -1
		}
		if check == nil || check(from+i) {
			return from + i
		}
		from += i + 1
	}
}

// encode writes plain capital letters in the games' character set, with the terminator.
func encode(s string) []byte {
	var out []byte
	for _, c := range s {
		if c == ' ' {
			out = append(out, 0)
		} else {
			out = append(out, byte(0xBB+c-'A'))
		}
	}
	return append(out, 0xFF)
}

func u16s(v ...int) []byte {
	var out []byte
	for _, x := range v {
		out = binary.LittleEndian.AppendUint16(out, uint16(x))
	}
	return out
}

// Pack reads a ROM and builds its data pack. The second result lists what could not be read.
func Pack(b []byte) (*games.Data, []string, error) {
	if len(b) < 0x100000 {
		return nil, nil, fmt.Errorf("too small to be one of the supported games")
	}
	code := string(b[0xAC:0xB0])
	v, ok := versions[code]
	if !ok {
		return nil, nil, fmt.Errorf("game code %q is not supported: only the English Ruby, Sapphire, FireRed, LeafGreen and Emerald are", code)
	}
	r := &rom{b, v.family}
	d := &games.Data{}
	for _, step := range []func(*games.Data) error{r.names, r.species, r.moves, r.items, r.typeChart} {
		if err := step(d); err != nil {
			return nil, nil, err
		}
	}
	var missing []string
	if r.family == "rs" {
		return d, []string{"maps (not supported for Ruby and Sapphire yet)"}, nil
	}
	if err := r.maps(d); err != nil {
		missing = append(missing, "maps: "+err.Error())
	} else {
		d.Game = v.profile
	}
	return d, missing, nil
}

func (r *rom) table(what string, at, size, n int) ([]string, error) {
	if at < 0 || !r.ok(at, size*n) {
		return nil, fmt.Errorf("the table of %s was not found", what)
	}
	out := make([]string, n)
	for i := 1; i < n; i++ {
		if s := r.text(at+i*size, size); strings.Trim(s, "?-") != "" {
			out[i] = s
		}
	}
	return out, nil
}

func (r *rom) names(d *games.Data) (err error) {
	// each table is known by its first two entries, at the distance of one entry
	pair := func(first, second string, size int) int {
		return r.find(encode(first), func(at int) bool {
			s := encode(second)
			return r.ok(at+size, len(s)) && bytes.Equal(r.b[at+size:at+size+len(s)], s)
		}) - size
	}
	species, err := r.table("species names", pair("BULBASAUR", "IVYSAUR", 11), 11, numSpecies)
	if err != nil {
		return err
	}
	for _, n := range species {
		d.Species = append(d.Species, games.Species{Name: n, Types: []string{}})
	}
	if d.Moves, err = r.table("move names", pair("POUND", "KARATE CHOP", 13), 13, numMoves); err != nil {
		return err
	}
	d.Abilities, err = r.table("abilities", pair("STENCH", "DRIZZLE", 13), 13, numAbilities)
	return err
}

var growth = []string{"MEDIUM_FAST", "ERRATIC", "FLUCTUATING", "MEDIUM_SLOW", "FAST", "SLOW"}

func (r *rom) species(d *games.Data) error {
	const size = 28
	at := r.find([]byte{45, 49, 49, 45, 65, 65, 12, 3}, func(at int) bool {
		return r.ok(at+size, 6) && bytes.Equal(r.b[at+size:at+size+6], []byte{60, 62, 63, 60, 80, 80})
	}) - size
	if at < 0 || !r.ok(at, size*numSpecies) {
		return fmt.Errorf("the table of base stats was not found")
	}
	for i := 1; i < numSpecies; i++ {
		e, s := at+i*size, &d.Species[i]
		if s.Name == "" {
			continue
		}
		for j := range s.BaseStats {
			s.BaseStats[j] = r.u8(e + j)
		}
		s.Types = []string{games.Gen3TypeName(r.b[e+6])}
		if r.b[e+7] != r.b[e+6] {
			s.Types = append(s.Types, games.Gen3TypeName(r.b[e+7]))
		}
		s.CatchRate = r.u8(e + 8)
		if g := r.u8(e + 19); g < len(growth) {
			s.Growth = growth[g]
		}
		for j := range s.Abilities {
			if a := r.u8(e + 22 + j); a < len(d.Abilities) {
				s.Abilities[j] = d.Abilities[a]
			}
		}
	}

	// species → Pokédex number: 1 to 251 in order, then the unused slots, which are numbered after 386
	var run []int
	for i := 1; i <= 251; i++ {
		run = append(run, i)
	}
	dex := r.find(u16s(run...), func(at int) bool { return r.u16(at+251*2) > 386 })
	if dex < 0 {
		return fmt.Errorf("the table of Pokédex numbers was not found")
	}
	d.NationalToInternal = make([]int, 387)
	for i := 1; i < numSpecies; i++ {
		if n := r.u16(dex + (i-1)*2); n >= 1 && n <= 386 && d.NationalToInternal[n] == 0 {
			d.NationalToInternal[n] = i
		}
	}
	return nil
}

func (r *rom) moves(d *games.Data) error {
	const size = 12
	at := r.find([]byte{0, 40, 0, 100, 35, 0}, func(at int) bool {
		return r.ok(at+size, 5) && bytes.Equal(r.b[at+size:at+size+5], []byte{43, 50, 1, 100, 25})
	}) - size
	if at < 0 || !r.ok(at, size*numMoves) {
		return fmt.Errorf("the table of moves was not found")
	}
	d.MoveInfo = make([]games.MoveInfo, numMoves)
	for i := 1; i < numMoves; i++ {
		e := at + i*size
		d.MoveInfo[i] = games.MoveInfo{Effect: r.u8(e), Power: r.u8(e + 1), Type: games.Gen3TypeName(r.b[e+2]), Accuracy: r.u8(e + 3), PP: r.u8(e + 4)}
	}
	return nil
}

func (r *rom) items(d *games.Data) error {
	const size, firstTM, numTM, numHM = 44, 289, 50, 8
	at := r.find(encode("MASTER BALL"), func(at int) bool {
		return r.u16(at+14) == 1 && r.u16(at+size+14) == 2 && r.u16(at+2*size+14) == 3
	}) - size
	if at < 0 {
		return fmt.Errorf("the table of items was not found")
	}
	d.Items = []string{""}
	for i := 1; i < 400; i++ {
		e := at + i*size
		if id := r.u16(e + 14); !r.ok(e, size) || id != 0 && id != i {
			break
		}
		n := r.text(e, 14)
		if strings.Trim(n, "?") == "" {
			n = ""
		}
		d.Items = append(d.Items, n)
	}
	if len(d.Items) < firstTM+numTM+numHM {
		return fmt.Errorf("the table of items ended too early (%d items)", len(d.Items))
	}
	// the machines are called just "TM01": say what they teach
	tms := r.find(u16s(264, 337, 352, 347, 46), nil)
	for i := 0; tms >= 0 && i < numTM+numHM; i++ {
		if m := r.u16(tms + 2*i); m > 0 && m < len(d.Moves) {
			d.Items[firstTM+i] += " " + d.Moves[m]
		}
	}
	return nil
}

func (r *rom) typeChart(d *games.Data) error {
	// triples (attacking type, defending type, ×10): starts with NORMAL against ROCK and STEEL
	at := r.find([]byte{0, 5, 5, 0, 8, 5, 10, 10, 5, 10, 11, 5}, nil)
	if at < 0 {
		return fmt.Errorf("the type chart was not found")
	}
	d.TypeInfo = map[string]map[string]float64{}
	for ; r.ok(at, 3) && r.b[at] != 0xFF; at += 3 {
		if r.b[at] == 0xFE { // what follows is ignored under Foresight; it still counts normally
			continue
		}
		a, t := games.Gen3TypeName(r.b[at]), games.Gen3TypeName(r.b[at+1])
		if d.TypeInfo[a] == nil {
			d.TypeInfo[a] = map[string]float64{}
		}
		d.TypeInfo[a][t] = float64(r.b[at+2]) / 10
	}
	return nil
}
