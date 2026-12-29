package httpapi

import (
	"strings"
	"testing"

	"github.com/edilsonribeiro/detonator-games/server/internal/games"
)

func TestDevicePageShowsThePlaceAndOnlyMovesTheMarkers(t *testing.T) {
	e := newEnvWith(t, games.NewLibrary(&games.Data{Game: "pokemon-firered", Species: make([]games.Species, 2), Items: []string{"", "SHINY <THING>"},
		Maps: map[string]*games.Map{"3.1": {Name: "TEST TOWN", Floor: []string{"ddd#", "~~dd"},
			Items: []games.MapItem{{X: 2, Y: 1, Item: 1, Flag: 40}}, Exits: []games.MapExit{{X: 2, Y: 0, To: "3.1"}}}}}))
	ash := e.browser()
	ash.signup("ash")
	id, token := ash.pairDevice("rg35xx")
	path := "/d/" + toString(id)
	a := &fakeAgent{e: e, token: token, game: fireRed}
	a.sync()
	a.sync(pointersTo(0x02025000, 0x02024000, 0x02029000))
	at := func(x byte) reading {
		sb1 := make([]byte, 0x3D68)
		sb1[0], sb1[4], sb1[5] = x, 3, 1
		return reading{0x02025000, sb1}
	}
	a.sync(at(0), reading{0x02024000, fireRedSaveBlock2(0xBB)}, reading{0x02024284, make([]byte, 600)}, reading{0x02024029, []byte{0}})

	ash.see(200, "GET", path, nil, "TEST TOWN", "SHINY &lt;THING&gt;", "2 steps", `class="ground" x="0" y="0" width="3"`, `class="water" x="0" y="1" width="2"`,
		`class="player" cx="0.5" cy="0.5"`, `points="0.5,0.5 1.5,0.5 2.5,0.5 "`)
	ash.see(200, "GET", path+"?lang=pt-BR", nil, "Falta pegar", "2 passos")

	s := ash.stream(path + "/events")
	for range fragments {
		s.next()
	}
	a.sync(at(1))
	changed := map[string]string{}
	for range 2 {
		name, html := s.next()
		changed[name] = html
	}
	if !strings.Contains(changed["markers"], `cx="1.5"`) || !strings.Contains(changed["place"], "1 passos") {
		t.Errorf("after a step: %v", changed)
	}
}
