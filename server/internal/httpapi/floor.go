package httpapi

import (
	"fmt"
	"html/template"
	"strings"

	"github.com/edilsonribeiro/detonator-games/server/internal/games"
)

// The map of the place, drawn as two pictures of the same size, one over the other: the floor, which
// only changes with the map, and what moves. So a step sends a few hundred bytes, not the whole map.

func svgOpen(b *strings.Builder, class string, floor []string) bool {
	if len(floor) == 0 || len(floor[0]) == 0 {
		return false
	}
	fmt.Fprintf(b, `<svg class="%s" viewBox="0 0 %d %d" aria-hidden="true">`, class, len(floor[0]), len(floor))
	return true
}

// floorSVG draws runs of equal squares. Only numbers and fixed words go into the markup.
func floorSVG(p *games.Place) template.HTML {
	var b strings.Builder
	if p == nil || !svgOpen(&b, "floor", p.Floor) {
		return ""
	}
	class := func(c byte) string {
		switch c {
		case '#':
			return ""
		case '~', 'W':
			return "water"
		case '^', 'v', '<', '>':
			return "ledge"
		}
		return "ground"
	}
	for y, row := range p.Floor {
		for x := 0; x < len(row); {
			c, end := class(row[x]), x+1
			for end < len(row) && class(row[end]) == c {
				end++
			}
			if c != "" {
				fmt.Fprintf(&b, `<rect class="%s" x="%d" y="%d" width="%d" height="1"/>`, c, x, y, end-x)
			}
			x = end
		}
	}
	b.WriteString("</svg>")
	return template.HTML(b.String())
}

func markersSVG(p *games.Place, at games.Location) template.HTML {
	var b strings.Builder
	if p == nil || !svgOpen(&b, "markers", p.Floor) {
		return ""
	}
	if len(p.Route) > 1 {
		b.WriteString(`<polyline class="route" points="`)
		for _, s := range p.Route {
			fmt.Fprintf(&b, "%d.5,%d.5 ", s.X, s.Y)
		}
		b.WriteString(`"/>`)
	}
	square := func(class string, x, y int) {
		fmt.Fprintf(&b, `<rect class="%s" x="%d" y="%d" width="1" height="1"/>`, class, x, y)
	}
	for _, o := range p.Obstacles {
		square("obstacle", o.X, o.Y)
	}
	for _, e := range p.Exits {
		square("exit", e.X, e.Y)
	}
	circle := func(class string, x, y int, r string) {
		fmt.Fprintf(&b, `<circle class="%s" cx="%g" cy="%g" r="%s"/>`, class, float64(x)+.5, float64(y)+.5, r)
	}
	for _, i := range p.Items {
		if i.Hidden {
			circle("item hidden", i.X, i.Y, ".4")
		} else {
			circle("item", i.X, i.Y, ".45")
		}
	}
	circle("player", at.X, at.Y, ".6")
	b.WriteString("</svg>")
	return template.HTML(b.String())
}
