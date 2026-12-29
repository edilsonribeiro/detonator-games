package romdata

import (
	"bytes"
	"fmt"

	"github.com/edilsonribeiro/detonator-games/server/internal/games"
)

const (
	headerSize = 0x1C
	maxSide    = 512
)

// family holds what differs between FireRed/LeafGreen and Emerald.
type family struct {
	primaryMetatiles int // metatiles in a primary tileset
	attrPtr          int // where a tileset points to its metatile attributes
	attrSize         int
	attrMask         int
	hiddenFlags      int // first flag of the hidden items
	cut, smash, push int // graphics of the obstacles
	water            map[int]bool
}

func set(v ...int) map[int]bool {
	m := map[int]bool{}
	for _, x := range v {
		m[x] = true
	}
	return m
}

var families = map[string]family{
	"frlg": {640, 0x14, 4, 0x1FF, 0x3E8, 95, 96, 97,
		set(0x10, 0x11, 0x12, 0x15, 0x1A, 0x1B, 0x50, 0x51, 0x52, 0x53)},
	"emerald": {512, 0x10, 2, 0xFF, 0x1F4, 82, 86, 87,
		set(0x10, 0x11, 0x12, 0x14, 0x15, 0x19, 0x50, 0x51, 0x52, 0x53)},
}

const waterfall = 0x13

var ledges = map[int]byte{0x38: '>', 0x39: '<', 0x3A: '^', 0x3B: 'v'}

func (r *rom) isTileset(at int) bool {
	return at > 0 && at%4 == 0 && r.ok(at, 0x18) && r.u8(at) <= 1 && r.u8(at+1) <= 1 && r.u16(at+2) == 0 &&
		r.ptr(at+4) > 0 && r.ptr(at+8) > 0 && r.ptr(at+12) > 0
}

func (r *rom) isLayout(at int) bool {
	if at <= 0 || at%4 != 0 || !r.ok(at, 0x18) {
		return false
	}
	w, h := r.u32(at), r.u32(at+4)
	return w > 0 && h > 0 && w <= maxSide && h <= maxSide && r.ptr(at+8) > 0 && r.ok(r.ptr(at+12), 2*w*h) && r.isTileset(r.ptr(at+16))
}

func (r *rom) isHeader(at int) bool {
	return at > 0 && at%4 == 0 && r.ok(at, headerSize) && r.isLayout(r.ptr(at)) &&
		(r.u32(at+4) == 0 || r.ptr(at+4) > 0) && (r.u32(at+12) == 0 || r.ptr(at+12) > 0)
}

// mapGroups finds the table of map groups: pointers to lists of pointers to map headers.
func (r *rom) mapGroups() (table []int) {
	known := map[int]bool{} // is this place a pointer to a map header?
	isEntry := func(at int) bool {
		if at <= 0 || at%4 != 0 {
			return false
		}
		v, seen := known[at]
		if !seen {
			v = r.isHeader(r.ptr(at))
			known[at] = v
		}
		return v
	}
	var run []int
	for at := 0; at+4 <= len(r.b); at += 4 {
		if p := r.ptr(at); p > 0 && isEntry(p) {
			run = append(run, p)
			continue
		}
		if len(run) > len(table) {
			table = append([]int(nil), run...)
		}
		run = run[:0]
	}
	return table
}

func (r *rom) maps(d *games.Data) error {
	f := families[r.family]
	groups := r.mapGroups()
	if len(groups) < 20 {
		return fmt.Errorf("the table of maps was not found")
	}
	starts := map[int]bool{}
	for _, g := range groups {
		starts[g] = true
	}
	headers := map[string]int{}
	for g, list := range groups {
		for n := 0; n < 256; n++ {
			at := list + 4*n
			if n > 0 && starts[at] || !r.isHeader(r.ptr(at)) {
				break
			}
			headers[fmt.Sprintf("%d.%d", g, n)] = r.ptr(at)
		}
	}
	sections, err := r.sectionNames()
	if err != nil {
		return err
	}

	attrs := map[int]int{} // tileset → its attributes
	d.Maps = map[string]*games.Map{}
	for key, h := range headers {
		m := &games.Map{Name: sections(r.u8(h + 0x14)), Indoor: r.u8(h+0x17) == 8}
		if r.family == "frlg" {
			if n := int(int8(r.u8(h + 0x1A))); n > 0 && n < 100 {
				m.Name += fmt.Sprintf(" %dF", n)
			} else if n < 0 && n > -100 {
				m.Name += fmt.Sprintf(" B%dF", -n)
			}
		}
		layout := r.ptr(h)
		m.Floor = r.floor(layout, f, attrs)
		if ev := r.ptr(h + 4); ev > 0 {
			r.events(m, ev, f, headers, len(d.Items))
		}
		if c := r.ptr(h + 12); c > 0 {
			if list, n := r.ptr(c+4), r.u32(c); list > 0 && n <= 16 {
				for i := 0; i < n; i++ {
					e := list + 12*i
					side := map[int]string{1: "down", 2: "up", 3: "left", 4: "right"}[r.u8(e)]
					to := fmt.Sprintf("%d.%d", r.u8(e+8), r.u8(e+9))
					if side == "" || headers[to] == 0 {
						continue
					}
					l, length := r.ptr(headers[to]), 0
					if side == "up" || side == "down" {
						length = r.u32(l)
					} else {
						length = r.u32(l + 4)
					}
					m.Borders = append(m.Borders, games.MapBorder{Side: side, To: to, Offset: int(int32(r.u32(e + 4))), Length: length})
				}
			}
		}
		d.Maps[key] = m
	}
	return nil
}

// behavior is what a metatile does when stepped on.
func (r *rom) behavior(tileset, i int, f family, attrs map[int]int) int {
	if tileset <= 0 {
		return 0
	}
	at, seen := attrs[tileset]
	if !seen {
		at = r.ptr(tileset + f.attrPtr)
		attrs[tileset] = at
	}
	if at < 0 {
		return 0
	}
	if f.attrSize == 4 {
		return r.u32(at+4*i) & f.attrMask
	}
	return r.u16(at+2*i) & f.attrMask
}

func (r *rom) floor(layout int, f family, attrs map[int]int) []string {
	w, h, blocks := r.u32(layout), r.u32(layout+4), r.ptr(layout+12)
	primary, secondary := r.ptr(layout+16), r.ptr(layout+20)
	out := make([]string, h)
	row := make([]byte, w)
	for y := range out {
		for x := range row {
			b := r.u16(blocks + 2*(y*w+x))
			tile, collision, elevation := b&0x3FF, b>>10&3, b>>12
			var mb int
			if tile < f.primaryMetatiles {
				mb = r.behavior(primary, tile, f, attrs)
			} else {
				mb = r.behavior(secondary, tile-f.primaryMetatiles, f, attrs)
			}
			switch {
			case ledges[mb] != 0:
				row[x] = ledges[mb]
			case collision != 0:
				row[x] = '#'
			case mb == waterfall:
				row[x] = 'W'
			case f.water[mb]:
				row[x] = '~'
			default:
				row[x] = byte('a' + elevation)
			}
		}
		out[y] = string(row)
	}
	return out
}

func (r *rom) events(m *games.Map, ev int, f family, headers map[string]int, items int) {
	objects, warps, signs := r.ptr(ev+4), r.ptr(ev+8), r.ptr(ev+16)
	for i := 0; objects > 0 && i < r.u8(ev); i++ {
		e := objects + 24*i
		if r.family == "frlg" && r.u8(e+2) == 255 { // a copy of a person from the next map
			continue
		}
		x, y, flag := r.s16(e+4), r.s16(e+6), r.u16(e+0x14)
		if item := r.foundItem(r.ptr(e + 0x10)); item > 0 && item < items {
			m.Items = append(m.Items, games.MapItem{X: x, Y: y, Item: item, Flag: flag})
			continue
		}
		kind := map[int]string{f.cut: "cut", f.smash: "rock smash", f.push: "strength"}[r.u8(e+1)]
		if kind != "" {
			if flag < 0x20 { // temporary flags are forgotten when the map is left
				flag = 0
			}
			m.Obstacles = append(m.Obstacles, games.MapBlocker{X: x, Y: y, Kind: kind, Flag: flag})
		}
	}
	for i := 0; warps > 0 && i < r.u8(ev+1); i++ {
		e := warps + 8*i
		to := fmt.Sprintf("%d.%d", r.u8(e+7), r.u8(e+6))
		if headers[to] != 0 {
			m.Exits = append(m.Exits, games.MapExit{X: r.s16(e), Y: r.s16(e + 2), To: to})
		}
	}
	for i := 0; signs > 0 && i < r.u8(ev+3); i++ {
		e := signs + 12*i
		if r.u8(e+5) != 7 { // hidden item
			continue
		}
		item, n := r.u16(e+8), r.u16(e+10)
		if r.family == "frlg" { // item, flag (8 bits), quantity (7 bits), underfoot
			n &= 0xFF
		}
		if item > 0 && item < items {
			m.Items = append(m.Items, games.MapItem{X: r.u16(e), Y: r.u16(e + 2), Item: item, Flag: f.hiddenFlags + n, Hidden: true})
		}
	}
}

// foundItem reads the script of an item lying on the floor: "put the item in 0x8000, the amount in
// 0x8001, call the standard find-item script". Any other script is not one.
func (r *rom) foundItem(script int) int {
	if !r.ok(script, 12) || script <= 0 {
		return 0
	}
	s := r.b[script:]
	if bytes.Equal(s[:3], []byte{0x1A, 0x00, 0x80}) && bytes.Equal(s[5:8], []byte{0x1A, 0x01, 0x80}) && s[10] == 9 && s[11] == 1 {
		return r.u16(script + 3)
	}
	return 0
}

// sectionNames finds the names shown on the town map, which is also what a place is called when entered.
func (r *rom) sectionNames() (func(int) string, error) {
	first, id, size, off := "LITTLEROOT TOWN", 0, 8, 4 // {x, y, width, height, name}
	second := "OLDALE TOWN"
	if r.family == "frlg" {
		first, second, id, size, off = "PALLET TOWN", "VIRIDIAN CITY", 0x58, 4, 0 // name
	}
	table := -1
	r.find(encode(first), func(at int) bool {
		p := []byte{byte(at), byte(at >> 8), byte(at >> 16), byte(at>>24) + 0x08}
		return r.find(p, func(ref int) bool {
			if ref%4 != 0 || r.text(r.ptr(ref+size), 20) != second {
				return false
			}
			table = ref - off - id*size
			return true
		}) >= 0
	})
	if table < 0 && r.family != "frlg" || table == -1 {
		return nil, fmt.Errorf("the names of the places were not found")
	}
	return func(sec int) string {
		if r.family == "frlg" && sec < id {
			return ""
		}
		if at := r.ptr(table + sec*size + off); at > 0 {
			return r.text(at, 24)
		}
		return ""
	}, nil
}
