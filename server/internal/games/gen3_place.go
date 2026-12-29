package games

import (
	"slices"
	"sort"
	"strconv"
)

// Where the player is: the map's floor, what is left to pick up, the exits, and the way to each.
// It needs a data pack with maps. The way is only worked out inside the current map, and it does not
// know about people standing in the way, boulder puzzles, or doors that a switch or an event opens.

type Point struct{ X, Y int }

type Place struct {
	Map       string         `json:"map"` // "group.number"
	Name      string         `json:"name"`
	Indoor    bool           `json:"indoor"`
	Items     []PlaceItem    `json:"items"`     // not taken yet, nearest first
	Exits     []PlaceExit    `json:"exits"`     // nearest first
	Obstacles []PlaceBlocker `json:"obstacles"` // still there
	Floor     []string       `json:"-"`
	Route     []Point        `json:"-"` // to the nearest item
}

type PlaceItem struct {
	Item   Named `json:"item"`
	X      int   `json:"x"`
	Y      int   `json:"y"`
	Hidden bool  `json:"hidden"`
	Steps  *int  `json:"steps"` // null when there is no way from here
}

type PlaceExit struct {
	Name   string `json:"name"`
	Indoor bool   `json:"indoor"`
	X      int    `json:"x"`
	Y      int    `json:"y"`
	Steps  *int   `json:"steps"`
}

type PlaceBlocker struct {
	Kind string `json:"kind"`
	X    int    `json:"x"`
	Y    int    `json:"y"`
}

// Field moves by move id, and the badge (from 0) that allows each one outside battle.
const (
	moveCut, moveSurf, moveStrength, moveWaterfall, moveRockSmash = 15, 57, 70, 127, 249
)

type square struct {
	Point
	elevation int
}

type walk struct {
	from map[square]square
	best map[Point]square // the first (nearest) way each place was reached
	dist map[square]int
}

const (
	anyElevation  = 0  // squares that join different elevations
	keepElevation = 15 // bridges: the walker keeps the elevation it had
	seaLevel      = 1
	groundLevel   = 3
)

// explore walks the floor from a square, with the games' rules: elevation only changes on the squares
// that join levels, ledges go one way, and water needs Surf.
func explore(floor []string, start Point, blocked map[Point]bool, surf, waterfall bool) walk {
	w := walk{map[square]square{}, map[Point]square{}, map[square]int{}}
	at := func(p Point) byte {
		if p.Y < 0 || p.Y >= len(floor) || p.X < 0 || p.X >= len(floor[p.Y]) || blocked[p] {
			return '#'
		}
		return floor[p.Y][p.X]
	}
	if start.Y < 0 || start.Y >= len(floor) || start.X < 0 || start.X >= len(floor[start.Y]) {
		return w
	}
	first := square{start, groundLevel}
	switch c := floor[start.Y][start.X]; {
	case c == '~' || c == 'W':
		first.elevation = seaLevel
	case c >= 'a' && c <= 'p':
		first.elevation = int(c - 'a')
	}
	w.best[start], w.dist[first] = first, 0
	queue := []square{first}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		for _, d := range [4]struct {
			Point
			ledge byte
		}{{Point{0, -1}, '^'}, {Point{0, 1}, 'v'}, {Point{-1, 0}, '<'}, {Point{1, 0}, '>'}} {
			next := square{Point{cur.X + d.X, cur.Y + d.Y}, cur.elevation}
			c := at(next.Point)
			if c == d.ledge { // jumped over, landing on the other side
				next.Point = Point{next.X + d.X, next.Y + d.Y}
				if c = at(next.Point); c < 'a' || c > 'p' {
					continue
				}
				if int(c-'a') != keepElevation {
					next.elevation = int(c - 'a')
				}
			} else if c == '~' || c == 'W' {
				if !surf || c == 'W' && !waterfall {
					continue
				}
				next.elevation = seaLevel
			} else if c >= 'a' && c <= 'p' {
				to, e := int(c-'a'), cur.elevation
				free := to == anyElevation || to == keepElevation || e == anyElevation || e == keepElevation
				if !free && to != e && !(e == seaLevel && to == groundLevel) {
					continue
				}
				if to != keepElevation {
					next.elevation = to
				}
			} else {
				continue
			}
			if _, seen := w.dist[next]; seen {
				continue
			}
			w.dist[next], w.from[next] = w.dist[cur]+1, cur
			if _, seen := w.best[next.Point]; !seen {
				w.best[next.Point] = next
			}
			queue = append(queue, next)
		}
	}
	return w
}

// to is the way to a square, or next to it when it is something one walks up to. Nil: no way.
func (w walk) to(p Point, beside bool) []Point {
	options := []Point{p}
	if beside {
		options = append(options, Point{p.X, p.Y + 1}, Point{p.X - 1, p.Y}, Point{p.X + 1, p.Y}, Point{p.X, p.Y - 1})
	}
	var end square
	found := false
	for _, o := range options {
		if s, ok := w.best[o]; ok && (!found || w.dist[s] < w.dist[end]) {
			end, found = s, true
		}
	}
	if !found {
		return nil
	}
	way := []Point{end.Point}
	for {
		prev, ok := w.from[end]
		if !ok {
			break
		}
		way, end = append(way, prev.Point), prev
	}
	slices.Reverse(way)
	return way
}

func steps(way []Point) *int {
	if way == nil {
		return nil
	}
	n := len(way) - 1
	return &n
}

// nearer orders by steps, what cannot be reached last.
func nearer(a, b *int) bool {
	if a == nil || b == nil {
		return a != nil && b == nil
	}
	return *a < *b
}

func border(m *Map, b MapBorder) []Point {
	h, w := len(m.Floor), len(m.Floor[0])
	n := h
	if b.Side == "up" || b.Side == "down" {
		n = w
	}
	var out []Point
	for i := max(0, b.Offset); i < min(n, b.Offset+b.Length); i++ {
		out = append(out, map[string]Point{"up": {i, 0}, "down": {i, h - 1}, "left": {0, i}, "right": {w - 1, i}}[b.Side])
	}
	return out
}

func (l *gen3Layout) place(loc Location, data *Data, s save, party []Pokemon) *Place {
	if data == nil {
		return nil
	}
	key := strconv.Itoa(loc.MapGroup) + "." + strconv.Itoa(loc.MapNum)
	m := data.Maps[key]
	if m == nil {
		return nil
	}
	out := &Place{Map: key, Name: m.Name, Indoor: m.Indoor, Floor: m.Floor, Items: []PlaceItem{}, Exits: []PlaceExit{}, Obstacles: []PlaceBlocker{}}
	if len(m.Floor) == 0 || len(m.Floor[0]) == 0 {
		return out
	}

	can := func(move int) bool {
		if b := l.fieldBadges[move]; b >= len(s.badges) || !s.badges[b] {
			return false
		}
		for _, p := range party {
			for _, mv := range p.Moves {
				if mv.ID == move && !p.Egg {
					return true
				}
			}
		}
		return false
	}
	here := Point{loc.X, loc.Y}
	blocked := map[Point]bool{}
	for _, o := range m.Obstacles {
		if o.Flag != 0 && s.flag(o.Flag) {
			continue
		}
		out.Obstacles = append(out.Obstacles, PlaceBlocker{o.Kind, o.X, o.Y})
		if !(o.Kind == "cut" && can(moveCut) || o.Kind == "rock smash" && can(moveRockSmash)) {
			blocked[Point{o.X, o.Y}] = true
		}
	}
	var left []MapItem
	for _, i := range m.Items {
		if s.flag(i.Flag) {
			continue
		}
		left = append(left, i)
		if !i.Hidden {
			blocked[Point{i.X, i.Y}] = true
		}
	}
	delete(blocked, here)
	w := explore(m.Floor, here, blocked, can(moveSurf), can(moveWaterfall))

	for _, i := range left {
		way := w.to(Point{i.X, i.Y}, true)
		out.Items = append(out.Items, PlaceItem{Named{i.Item, data.item(i.Item)}, i.X, i.Y, i.Hidden, steps(way)})
		if way != nil && (out.Route == nil || len(way) < len(out.Route)) {
			out.Route = way
		}
	}

	add := func(to string, at Point, way []Point) {
		e := PlaceExit{X: at.X, Y: at.Y, Steps: steps(way)}
		if dest := data.Maps[to]; dest != nil {
			e.Name, e.Indoor = dest.Name, dest.Indoor
		}
		out.Exits = append(out.Exits, e)
	}
	type door struct {
		to string
		y  int
	}
	doors := map[door]int{} // a wide door has two or three squares: the nearest one stands for it
	for _, x := range m.Exits {
		at := Point{x.X, x.Y}
		wall := at.Y >= 0 && at.Y < len(m.Floor) && at.X >= 0 && at.X < len(m.Floor[0]) && m.Floor[at.Y][at.X] == '#'
		way := w.to(at, wall)
		if i, seen := doors[door{x.To, x.Y}]; seen && abs(out.Exits[i].X-x.X) <= 2 {
			if e := &out.Exits[i]; nearer(steps(way), e.Steps) {
				e.X, e.Steps = x.X, steps(way)
			}
			continue
		}
		doors[door{x.To, x.Y}] = len(out.Exits)
		add(x.To, at, way)
	}
	for _, b := range m.Borders {
		edge := border(m, b)
		if len(edge) == 0 {
			continue
		}
		at, way := edge[len(edge)/2], []Point(nil)
		for _, p := range edge {
			if c := w.to(p, false); c != nil && (way == nil || len(c) < len(way)) {
				at, way = p, c
			}
		}
		add(b.To, at, way)
	}
	sort.SliceStable(out.Items, func(i, j int) bool { return nearer(out.Items[i].Steps, out.Items[j].Steps) })
	sort.SliceStable(out.Exits, func(i, j int) bool { return nearer(out.Exits[i].Steps, out.Exits[j].Steps) })
	return out
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
