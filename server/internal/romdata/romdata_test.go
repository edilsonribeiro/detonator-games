package romdata

import (
	"encoding/binary"
	"reflect"
	"strings"
	"testing"
)

// These tests build a tiny make-believe ROM: a few entries of each table, at arbitrary places.
// The generator was also run on real copies of the games, and its result compared with data taken
// from the community sources; no ROM or pack is part of the repository.

type maker struct {
	b    []byte
	next int
}

func (m *maker) put(at int, b ...byte) { copy(m.b[at:], b) }
func (m *maker) w16(at int, v ...int) {
	for i, x := range v {
		binary.LittleEndian.PutUint16(m.b[at+2*i:], uint16(x))
	}
}
func (m *maker) w32(at int, v ...int) {
	for i, x := range v {
		binary.LittleEndian.PutUint32(m.b[at+4*i:], uint32(x))
	}
}
func (m *maker) room(n int) int { at := m.next; m.next += (n + 7) &^ 3; return at }
func ptr(at int) int            { return at + romBase }

// build makes a ROM of a family. Every map of its 20 groups is the same 3×2 room.
func build(code string) *maker {
	m := &maker{b: make([]byte, 0x110000), next: 0x1234}
	copy(m.b[0xAC:], code)
	frlg := code == "BPRE"
	names := func(size, n int, first ...string) {
		at := m.room(size * n)
		for i := 0; i < n; i++ {
			m.put(at+i*size, encode("X")...)
		}
		for i, s := range first {
			m.put(at+(i+1)*size, encode(s)...)
		}
	}
	names(11, numSpecies, "BULBASAUR", "IVYSAUR")
	names(13, numMoves, "POUND", "KARATE CHOP")
	names(13, numAbilities, "STENCH", "DRIZZLE")
	stats := m.room(28 * numSpecies)
	m.put(stats+28, 45, 49, 49, 45, 65, 65, 12, 3, 45)
	m.put(stats+28+19, 3, 0, 0, 1, 2)
	m.put(stats+56, 60, 62, 63, 60, 80, 80, 12, 12)
	dex := m.room(2 * numSpecies)
	for i := 0; i < 251; i++ {
		m.w16(dex+2*i, i+1)
	}
	m.w16(dex+502, 387)
	m.w16(dex+504, 252)
	moves := m.room(12 * numMoves)
	m.put(moves+12, 0, 40, 0, 100, 35, 0)
	m.put(moves+24, 43, 50, 1, 100, 25, 0)
	items := m.room(44 * 360)
	for i := 1; i < 350; i++ {
		m.put(items+44*i, encode("THING")...)
		m.w16(items+44*i+14, i)
	}
	m.put(items+44, encode("MASTER BALL")...)
	m.w16(items+44*350+14, 9999) // whatever follows the table
	m.w16(m.room(200), 264, 337, 352, 347, 46, 1)
	m.put(m.room(64), 0, 5, 5, 0, 8, 5, 10, 10, 5, 10, 11, 5, 0xFE, 0xFE, 0, 0, 7, 0, 0xFF)

	// the names of the places
	town, second := m.room(20), m.room(20)
	if frlg {
		m.put(town, encode("PALLET TOWN")...)
		m.put(second, encode("VIRIDIAN CITY")...)
		m.w32(m.room(8), ptr(town), ptr(second))
	} else {
		m.put(town, encode("LITTLEROOT TOWN")...)
		m.put(second, encode("OLDALE TOWN")...)
		m.w32(m.room(16), 0x01010101, ptr(town), 0x01010101, ptr(second))
	}

	// a tileset with four squares: ground, water, a ledge, a waterfall
	attrs, tileset := m.room(64), m.room(24)
	for i, mb := range []int{0, 0x15, 0x3B, 0x13} {
		if frlg {
			m.w32(attrs+4*i, mb|0x20000000) // the high bits mean other things
		} else {
			m.w16(attrs+2*i, mb|0x1000)
		}
	}
	any := m.room(16)
	m.w32(tileset, 0, ptr(any), ptr(any), ptr(any))
	if frlg {
		m.w32(tileset+0x14, ptr(attrs))
	} else {
		m.w32(tileset+0x10, ptr(attrs))
	}
	blocks := m.room(12)
	m.w16(blocks, 3<<12, 1|1<<12, 1<<10, 2|1<<10, 3, 4<<12)
	layout := m.room(24)
	m.w32(layout, 3, 2, ptr(any), ptr(blocks), ptr(tileset), ptr(tileset))

	script := m.room(12)
	m.put(script, 0x1A, 0, 0x80, 13, 0, 0x1A, 1, 0x80, 1, 0, 9, 1)
	objects := m.room(24 * 3)
	m.put(objects, 1, 20)
	m.w16(objects+4, 2, 1)
	m.w32(objects+0x10, ptr(script))
	m.w16(objects+0x14, 0x150)
	m.put(objects+24, 2, byte(families[map[bool]string{true: "frlg", false: "emerald"}[frlg]].cut))
	m.w16(objects+24+4, 1, 1)
	m.w16(objects+24+0x14, 0x11)      // a flag that does not last
	m.put(objects+48, 3, 77, 255)     // on FireRed: a copy of someone from the next map
	m.w32(objects+48+0x10, ptr(0x40)) // a person: the script is something else
	warps := m.room(16)
	m.w16(warps, 0, 1)
	m.put(warps+6, 1, 2) // map 1 of group 2
	m.w16(warps+8, 1, 1)
	m.put(warps+14, 250, 250) // nowhere
	signs := m.room(12)
	m.w16(signs, 1, 0)
	m.put(signs+5, 7)
	m.w16(signs+8, 14, 5)
	if frlg {
		m.w16(signs+10, 5|1<<8) // one of them
	}
	events := m.room(20)
	m.put(events, 3, 2, 0, 1)
	m.w32(events+4, ptr(objects), ptr(warps), 0, ptr(signs))
	links, conns := m.room(12), m.room(8)
	m.put(links, 2)
	m.w32(links+4, 0xFFFFFFFE) // two to the left
	m.put(links+8, 0, 1)
	m.w32(conns, 1, ptr(links))

	header := m.room(headerSize)
	m.w32(header, ptr(layout), ptr(events), ptr(any), ptr(conns))
	if frlg {
		m.put(header+0x14, 0x58, 0, 0, 8, 0, 0, 0xFF) // first basement
	} else {
		m.put(header+0x14, 1, 0, 0, 1)
	}
	var groups []int
	for range 20 {
		g := m.room(8)
		m.w32(g, ptr(header), ptr(header))
		groups = append(groups, ptr(g))
	}
	m.w32(m.room(4*len(groups)), groups...)
	return m
}

func TestPack(t *testing.T) {
	for code, want := range map[string]struct {
		game, place string
		hidden      int
	}{"BPRE": {"pokemon-firered", "PALLET TOWN B1F", 0x3E8 + 5}, "BPEE": {"pokemon-emerald", "OLDALE TOWN", 0x1F4 + 5}} {
		d, missing, err := Pack(build(code).b)
		if err != nil || len(missing) > 0 {
			t.Fatalf("%s: %v %v", code, err, missing)
		}
		if d.Game != want.game || d.Moves[2] != "KARATE CHOP" || d.Items[1] != "MASTER BALL" || len(d.Items) != 350 {
			t.Errorf("%s: %s %q %q %d items", code, d.Game, d.Moves[2], d.Items[1], len(d.Items))
		}
		if d.Items[289+5] != "THING POUND" {
			t.Errorf("%s: a machine does not say what it teaches: %q", code, d.Items[289+5])
		}
		s := d.Species[1]
		if s.Name != "BULBASAUR" || s.BaseStats[3] != 45 || !reflect.DeepEqual(s.Types, []string{"GRASS", "POISON"}) || s.Growth != "MEDIUM_SLOW" ||
			s.CatchRate != 45 || s.Abilities != [2]string{"STENCH", "DRIZZLE"} || len(d.Species[2].Types) != 1 {
			t.Errorf("%s: %+v", code, s)
		}
		if d.NationalToInternal[251] != 251 || d.NationalToInternal[252] != 253 {
			t.Errorf("%s: pokedex numbers %v", code, d.NationalToInternal[250:254])
		}
		if m := d.MoveInfo[2]; m.Effect != 43 || m.Power != 50 || m.Type != "FIGHTING" || m.PP != 25 {
			t.Errorf("%s: %+v", code, m)
		}
		if d.TypeInfo["FIRE"]["WATER"] != .5 || d.TypeInfo["NORMAL"]["GHOST"] != 0 || len(d.TypeInfo["NORMAL"]) != 3 {
			t.Errorf("%s: type chart %v", code, d.TypeInfo)
		}
		m := d.Maps["2.1"]
		if len(d.Maps) != 40 || m == nil || m.Name != want.place || !reflect.DeepEqual(m.Floor, []string{"d~#", "vWe"}) {
			t.Fatalf("%s: %d maps, %+v", code, len(d.Maps), m)
		}
		if len(m.Items) != 2 || m.Items[0].Item != 13 || m.Items[0].Flag != 0x150 || m.Items[0].Hidden || m.Items[1].Item != 14 || m.Items[1].Flag != want.hidden || !m.Items[1].Hidden {
			t.Errorf("%s: items %+v", code, m.Items)
		}
		if len(m.Exits) != 1 || m.Exits[0].To != "2.1" || len(m.Obstacles) != 1 || m.Obstacles[0].Kind != "cut" || m.Obstacles[0].Flag != 0 {
			t.Errorf("%s: %+v %+v", code, m.Exits, m.Obstacles)
		}
		if len(m.Borders) != 1 || m.Borders[0].Side != "up" || m.Borders[0].Offset != -2 || m.Borders[0].Length != 3 {
			t.Errorf("%s: %+v", code, m.Borders)
		}
	}
}

func TestPackRefusesWhatItCannotRead(t *testing.T) {
	if _, _, err := Pack([]byte("short")); err == nil {
		t.Error("a file that is not a game")
	}
	if _, _, err := Pack(build("BPRF").b); err == nil || !strings.Contains(err.Error(), "BPRF") {
		t.Errorf("another language: %v", err)
	}
	empty := make([]byte, 0x110000)
	copy(empty[0xAC:], "BPRE")
	if _, _, err := Pack(empty); err == nil {
		t.Error("a game without tables")
	}
	d, missing, err := Pack(build("AXVE").b)
	if err != nil || d.Game != "" || len(d.Maps) != 0 || len(missing) != 1 {
		t.Errorf("Ruby has names and no maps yet: %v %v", missing, err)
	}
	broken := build("BPRE") // pointers to beyond the end must not crash it
	for i := 0x1234; i < len(broken.b); i += 4 {
		if v := binary.LittleEndian.Uint32(broken.b[i:]); v > romBase+0x8000 && v < romBase+0x110000 && i%3 == 0 {
			binary.LittleEndian.PutUint32(broken.b[i:], romBase+0x10FFFE)
		}
	}
	Pack(broken.b)
}
