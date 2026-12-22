# 9. First release: Pokémon generation 3 only

Date: 2026-12-22 · Status: Accepted

## Context
"Any game" means one decoder per game or family. The prototype already decodes FireRed and a modified Emerald.

## Decision
The first release is agent + server + page, in English, with login, for the generation 3 Pokémon games
(FireRed, LeafGreen, Ruby, Sapphire, Emerald). Other games come later.

## Consequences
- The decoder interface is designed for many games from the start, but only one family is implemented.
- Ruby, Sapphire and LeafGreen still need their memory addresses mapped and checked.
