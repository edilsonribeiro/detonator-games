package games

import (
	"encoding/json"
	"fmt"
	"os"
)

// Data is a data pack: the names and numbers that belong to the game itself (species, moves, items,
// abilities, base stats). The project ships none: whoever runs a server generates a pack from their
// own copy of the game and loads it. Without a pack the decoders still work and answer with ids.
type Data struct {
	Species   []Species `json:"species"`   // by internal species id
	Moves     []string  `json:"moves"`     // by move id
	Items     []string  `json:"items"`     // by item id
	Abilities []string  `json:"abilities"` // by ability id
	// NationalToInternal maps a Pokédex number to the internal species id.
	NationalToInternal []int `json:"national_to_internal"`
}

type Species struct {
	Name      string    `json:"name"`
	Types     []string  `json:"types"`
	BaseStats [6]int    `json:"base_stats"` // HP, Attack, Defense, Speed, Sp. Attack, Sp. Defense
	Growth    string    `json:"growth"`     // FAST, MEDIUM_FAST, MEDIUM_SLOW, SLOW, ERRATIC, FLUCTUATING
	Abilities [2]string `json:"abilities"`
}

// LoadData reads a data pack file.
func LoadData(path string) (*Data, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var d Data
	if err := json.Unmarshal(raw, &d); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(d.Species) == 0 {
		return nil, fmt.Errorf("%s: no species: not a data pack", path)
	}
	return &d, nil
}

func (d *Data) species(id int) *Species {
	if d == nil || id <= 0 || id >= len(d.Species) {
		return nil
	}
	return &d.Species[id]
}

func name(list []string, id int) string {
	if id <= 0 || id >= len(list) {
		return ""
	}
	return list[id]
}

func (d *Data) move(id int) string {
	if d == nil {
		return ""
	}
	return name(d.Moves, id)
}

func (d *Data) item(id int) string {
	if d == nil {
		return ""
	}
	return name(d.Items, id)
}

func (d *Data) ability(id int) string {
	if d == nil {
		return ""
	}
	return name(d.Abilities, id)
}
