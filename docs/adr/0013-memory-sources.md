# 13. Memory sources behind one interface; RetroArch first

Date: 2026-12-22 · Status: Accepted

## Context
Game memory lives inside the emulator, so the agent needs some way to read it. Depending only on RetroArch would
exclude standalone emulators (mGBA, PPSSPP, DuckStation).

## Decision
The agent reads memory through a `MemorySource` interface. Each way of reading is one implementation:

1. **RetroArch network commands** (`READ_CORE_MEMORY` on localhost). First release: it is the default emulator on
   Knulli, Batocera, muOS and ArkOS, and it is proven by the prototype.
2. **Emulator process memory** (`/proc/<pid>/mem`). Later, one emulator at a time: each keeps the game RAM at a
   different place, and reading needs root.
3. **Save file.** Fallback, not live: it only changes when the player saves.

The rest of the agent and the server do not know which source is in use.

## Consequences
- The protocol speaks of game addresses, never of RetroArch; the `hello` frame names the source for diagnostics.
- Adding an emulator is an agent release, but never a server or protocol change.
- Process-memory sources need a per-emulator way to locate the game RAM, with tests against real emulator builds.
