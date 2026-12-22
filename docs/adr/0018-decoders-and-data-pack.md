# 18. Decoders answer with ids; the game's own names come from a data pack

Date: 2026-12-22 · Status: Accepted

## Context
Decoding a generation 3 game needs two kinds of knowledge. The *structure* (where the save blocks are, how a
Pokémon is encrypted and laid out, the formulas for level and stats) is how the game works. The *content*
(the names of 386 species, 354 moves and 376 items, base stats, abilities) is the game's own data.
The project is public and must not redistribute game content ([0002](0002-agpl-and-donations.md)).

## Decision
- The decoders are code in this repository and answer with ids for everything.
- Names and per-species numbers come from an optional **data pack**, a JSON file the server operator builds from
  their own copy of the game and loads at start ([data-pack.md](../data-pack.md)).
- Small fixed vocabularies stay in the code: the 18 type names, the 25 nature names, status conditions, and the
  games' character table. They are needed to decode at all and are a handful of common words.
- Tests use made-up data. Real saves are used for checking while developing and are never committed.

## Consequences
- A server without a pack shows ids instead of names, and no level for Pokémon in the PC boxes.
- Supporting another language is another pack, not a code change.
- A pack generator that reads the user's ROM is still to be written; until then a pack is assembled by hand.
- The line between structure and content is a judgement. If a rights holder objects to the fixed vocabularies,
  they can move to the pack without changing the API.
