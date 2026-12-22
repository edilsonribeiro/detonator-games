# Agent ↔ server protocol (draft, version 0)

Status: draft. Nothing here is stable until version 1.

## Pairing

1. The signed-in person asks the site for a pairing code (8 characters, valid for 10 minutes, single use).
2. On the handheld: `detonator-agent pair <CODE> --server https://…`.
3. The agent calls `POST /v0/devices/pair {"code": "…", "name": "…"}` and receives a device token, stored in
   the agent's config file (readable by root only). The token can be revoked from the site.

## Live connection

`GET /v0/agent` upgraded to WebSocket over TLS, with `Authorization: Bearer <device token>`.

1. Agent → server, text frame `hello`:
   `{"type":"hello","protocol":0,"agent":"0.1.0","source":"retroarch","game":{"system":"…","name":"…","crc32":"…"}}`
   (`game` comes from the memory source, see [ADR 0013](adr/0013-memory-sources.md); `null` when nothing is running.)
2. Server → agent, text frame `watch`: the regions to read, or an empty list for an unsupported game.
   `{"type":"watch","regions":[{"id":1,"address":"0x02024284","length":600,"every_ms":1000}]}`
3. Agent → server, binary frame per reading: `region id (u16) · sequence (u32) · compressed bytes`.
   A region is sent only when it changed since the last send; all regions are sent after (re)connecting.
4. The agent sends a new `hello` whenever the running game changes.

The agent only reads addresses listed in the last `watch`, through its memory source. It never writes memory
and never runs anything it receives.

## Open points

- Compression codec.
- Regions behind pointers (the Pokémon save blocks move): the agent may need to follow a pointer read from memory.
- Backoff and reconnection timings.
