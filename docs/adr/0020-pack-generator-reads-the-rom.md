# 20. The data pack is generated from the user's ROM, by searching for the tables

Date: 2026-12-29 · Status: Accepted

## Context
[0018](0018-decoders-and-data-pack.md) left the data pack to be assembled by hand. The place, the map and the battle
advice need much more than names: moves, the type chart, and the floor, exits and items of hundreds of maps. All of
it is in the game itself, and none of it may be shipped with this project.

## Decision
- A command, `detonator-pack`, reads the user's own ROM and writes the pack. It is part of the Go module.
- Tables are found by what they look like (the first entries of each table, chains of valid pointers), not by
  addresses listed per version. Revisions and builds made from the community sources then work without a new list.
- Only English versions. The generator refuses anything else instead of guessing.
- One pack per game, because maps differ. Species, moves and items are shared by the whole generation, so any pack
  serves the names of the other games.

## Consequences
- Nobody needs the community sources, or a compiler, to have names and maps.
- Checked on FireRed Rev 1, LeafGreen Rev 1, Ruby Rev 2, Sapphire Rev 2, Emerald and a modified Emerald build. For
  FireRed and Emerald, maps matched data taken independently from the community sources.
- Place names are the ones the game shows ("CELADON CITY"), not the descriptive ones of the sources ("Celadon City,
  Department Store 3F"): the game does not contain those.
- Ruby and Sapphire packs have no maps yet; those games have no profile either.
- Doors that a script opens or closes are drawn as the map file has them.

## Alternatives considered
- **Addresses per known ROM checksum**: exact, but every revision or modified build needs someone to find them.
- **Reading the community sources**: friendlier place names, but asks users to clone large projects.
