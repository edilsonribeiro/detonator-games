# Data pack

The decoders turn memory into ids: species 6, move 53, item 13. The **names** and the numbers that go with them
(types, base stats, growth curve, abilities) belong to the game, so this project does not ship them.
Whoever runs a server builds a *data pack* from their own copy of the game and starts the server with it. Repeat `-data` for more games:

```sh
cd server && go build -o bin/ ./cmd/...
./bin/detonator-pack -o firered.json "/path/to/your FireRed.gba"
./bin/detonator-server -data firered.json -data emerald.json
```

The generator works with the English Ruby, Sapphire, FireRed, LeafGreen and Emerald, any revision, and with builds made
from the community sources ([0020](adr/0020-pack-generator-reads-the-rom.md)). It only reads the file you give it.
Ruby and Sapphire packs have no maps yet. **Do not publish a pack**: it is the game's own content.

Without a pack everything still works; answers carry ids and empty names, and Pokémon in the PC boxes have no
level or stats (the game does not store them: they are computed from base stats and growth curve). The place, the map
and the battle advice need a pack.

## Format

One JSON file. Every list is indexed by the game's own id; index 0 is "none".

```json
{
  "species": [
    {"name": "", "types": [], "base_stats": [0, 0, 0, 0, 0, 0], "growth": "", "abilities": ["", ""]},
    {"name": "…", "types": ["GRASS", "POISON"], "base_stats": [45, 49, 49, 45, 65, 65],
     "growth": "MEDIUM_SLOW", "abilities": ["…", ""]}
  ],
  "moves": ["", "…"],
  "items": ["", "…"],
  "abilities": ["", "…"],
  "national_to_internal": [0, 1, 2],
  "game": "pokemon-firered",
  "move_info": [{}, {"effect": 0, "power": 40, "type": "NORMAL", "accuracy": 100, "pp": 35}],
  "type_chart": {"FIRE": {"GRASS": 2, "WATER": 0.5}},
  "maps": {
    "3.1": {
      "name": "…",
      "floor": ["dd#~", "dddd"],
      "items": [{"x": 1, "y": 0, "item": 13, "flag": 340, "hidden": true}],
      "exits": [{"x": 0, "y": 1, "to": "4.0"}],
      "borders": [{"side": "up", "to": "3.19", "offset": 12, "length": 24}],
      "obstacles": [{"x": 2, "y": 1, "kind": "cut"}]
    }
  }
}
```

- `base_stats`: HP, Attack, Defense, Speed, Sp. Attack, Sp. Defense.
- `growth`: `FAST`, `MEDIUM_FAST`, `MEDIUM_SLOW`, `SLOW`, `ERRATIC` or `FLUCTUATING`.
- `abilities`: the species' two ability names; the second is empty when it has only one.
- `national_to_internal`: Pokédex number → internal species id (they differ from number 252 on).

The generation 3 games (Ruby, Sapphire, FireRed, LeafGreen, Emerald) share these ids, so one pack serves all.

These are optional, and what depends on them is left out when they are missing:

- `game`: the profile the maps belong to.
- `move_info`: by move id. `type_chart`: attacking type → defending type → multiplier; 1 is left out.
- `maps`: by `group.number`. `floor` has one character per square: `#` wall, `a` to `p` floor at elevation 0 to 15,
  `~` water, `W` waterfall, and `^ v < >` ledges. `flag` is the event flag set when an item is taken.
- `catch_rate` inside each species.
