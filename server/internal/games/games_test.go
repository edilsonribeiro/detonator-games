package games

import "testing"

func TestLookup(t *testing.T) {
	for _, c := range []struct {
		game     Game
		id       string
		pointers uint32
	}{
		{Game{"gba", "Pokemon - FireRed Version (USA, Europe) (Rev 1)", "84ee4776"}, "pokemon-firered", 0x03005008},
		{Game{"gba", "Pokemon - Emerald Version (USA, Europe)", "1f1c08fb"}, "pokemon-emerald", 0x03005D8C},
		// same file name, another build: the checksum decides
		{Game{"gba", "Pokemon - Emerald Version (USA, Europe)", "79E98D22"}, "pokemon-emerald", 0x030071F0},
		{Game{"snes", "Some Other Game", "00000000"}, "", 0},
		{Game{"gba", "", ""}, "", 0},
	} {
		p := Lookup(c.game)
		if c.id == "" {
			if p != nil {
				t.Errorf("%v: got %s, want unsupported", c.game, p.ID())
			}
			continue
		}
		if p == nil || p.ID() != c.id || p.Regions(func(string) []byte { return nil })[0].Address != c.pointers {
			t.Errorf("%v: wrong profile %v", c.game, p)
		}
	}
}
