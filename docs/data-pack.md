# Data pack

The decoders turn memory into ids: species 6, move 53, item 13. The **names** and the numbers that go with them
(types, base stats, growth curve, abilities) belong to the game, so this project does not ship them.
Whoever runs a server builds a *data pack* from their own copy of the game and starts the server with it:

```sh
detonator-server -data /path/to/gen3-data.json
```

Without a pack everything still works; answers carry ids and empty names, and Pokémon in the PC boxes have no
level or stats (the game does not store them: they are computed from base stats and growth curve).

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
  "national_to_internal": [0, 1, 2]
}
```

- `base_stats`: HP, Attack, Defense, Speed, Sp. Attack, Sp. Defense.
- `growth`: `FAST`, `MEDIUM_FAST`, `MEDIUM_SLOW`, `SLOW`, `ERRATIC` or `FLUCTUATING`.
- `abilities`: the species' two ability names; the second is empty when it has only one.
- `national_to_internal`: Pokédex number → internal species id (they differ from number 252 on).

The generation 3 games (Ruby, Sapphire, FireRed, LeafGreen, Emerald) share these ids, so one pack serves all.

## Where to get one

A generator that builds the pack from your own ROM is planned. Until then it has to be assembled by hand, for
example from the community disassembly projects of these games, which list all of the above.
