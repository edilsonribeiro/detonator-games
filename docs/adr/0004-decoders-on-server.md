# 4. Game decoders run on the server; the agent sends raw memory

Date: 2026-12-22 · Status: Accepted

## Context
Each game (or family of games) needs a decoder that turns memory into state: party, bag, map, battle. The decoder
can live in the agent or in the server.

## Decision
Decoders run on the server. The agent sends the raw memory regions the server asks for, identified by game.

## Consequences
- The agent stays small and game-agnostic; supporting a new game is a server deploy, not a device update.
- More data on the wire (a few KB per second per device). Mitigation: send only changed regions and compress.
- The server needs more CPU per device, which matters on the A71 (see 0006).
- The server tells the agent which regions to read: a read-only memory map, not a command channel.

## Alternatives considered
- **Decoders as code in the agent.** CPU cost on the device is negligible (decoding once per second takes
  microseconds), and traffic is small. Rejected because every new game or fix would need an update on every device.
- **Rules as data, interpreted by the agent** (the RetroAchievements model: rcheevos evaluates downloaded,
  per-game conditions every frame and only sends events). Small traffic and no device updates, but generation 3
  decoding (per-Pokémon encryption, substructure order from the PID, stat formulas) does not fit simple memory
  comparisons; it would need a small language of its own. Worth revisiting when many games are supported.
