# 8. English codebase, translated interface

Date: 2026-12-22 · Status: Accepted

## Context
The prototype is written in Portuguese (code, comments, commits, docs). The project is for anyone in the world.

## Decision
Code, comments, commits and documentation are in English. The interface loads its text from translation files,
starting with English and Brazilian Portuguese, chosen from the browser language.

## Consequences
- The rewrite into the new architecture is also the move to English; the prototype is not translated first.
- Game names (Pokémon, moves, items) come from the English game; other languages need official translated tables.
