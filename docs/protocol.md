# Agent ↔ server protocol (draft, version 0)

Status: draft. Nothing here is stable until version 1.

## Pairing

The handheld shows a code and the person types it on the site ([ADR 0015](adr/0015-device-shows-pairing-code.md)).

1. On the handheld: `detonator-agent pair --server https://…`. The agent calls `POST /v0/devices/pairings {"name": "…"}`
   and receives `code` (like `ABCD-EFGH`, valid for 10 minutes), a secret `poll_token` and `interval_seconds`.
2. The agent shows the code. The signed-in person types it on the site (`POST /v0/devices/claim`).
3. Meanwhile the agent calls `POST /v0/devices/pairings/poll {"poll_token": "…"}` every `interval_seconds`:
   `202` while pending, `201` with the device token once claimed (a single time), `404` if it expired.
4. The agent stores the device token in its config file (readable by root only). It can be revoked from the site.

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
