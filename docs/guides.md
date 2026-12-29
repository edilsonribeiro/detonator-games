# Guides

A guide is an optional file, written by a person, with the steps of a game's story and a suggested team. The site then
shows what to do now, and how your party compares with that team. This project ships none; write your own and start the
server with it:

```sh
detonator-server -data firered.json -guide my-guide.json
```

`-guide` can be repeated, one file per game. The server refuses to start with a guide it cannot understand.

```json
{
  "game": "pokemon-firered",
  "steps": [
    {"text": {"en": "Beat the first gym", "pt-BR": "Vença o primeiro ginásio"}, "done": [{"badge": 1}]},
    {"text": {"en": "Bring the parcel back"}, "if": [{"item": 349}], "done": [{"flag": 2089}]}
  ],
  "finished": {"en": "You finished the story."},
  "team": [
    {
      "species": [1, 2, 3],
      "role": {"en": "Sleep and Grass damage"},
      "where": {"en": "Your first Pokémon"},
      "evolves": {"en": "Levels 16 and 32"},
      "natures": ["Modest"],
      "moves": [{"move": 75, "from": {"en": "level 22"}}],
      "tip": {"en": "Teach it Cut early on."}
    }
  ]
}
```

- **game**: the profile, `pokemon-firered` or `pokemon-emerald`.
- **steps**: in order. A step is over when **any** condition in `done` holds. It is skipped while **any** condition in
  `if` does not hold. The page shows the first two that are left.
- **team**: `species` is the whole family by internal id, the final form last.
- **Texts** are by language tag. A missing language falls back to English, then to whatever there is.

Each condition states one fact:

| Condition | Holds when |
|---|---|
| `{"flag": 2089}` | the event flag is set |
| `{"badge": 1}` | the player has that badge, 1 to 8 |
| `{"item": 349}` | the item is in the bag |
| `{"var": 16530, "op": ">=", "value": 6}` | the script variable compares so; `op` is `==`, `!=`, `>=` or `<` |

Ids are the game's own, the same ones `GET /v0/devices/{id}/state` answers with. JSON has no hexadecimal: 0x829 is 2089.
