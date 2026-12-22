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

`GET /v0/agent` upgraded to WebSocket (over TLS), with `Authorization: Bearer <device token>`.
`401` means the device was revoked: the agent stops and asks to be paired again.

1. Agent → server, text frame `hello`, first and again whenever the running game changes:
   `{"type":"hello","protocol":0,"agent":"0.1.0","source":"retroarch","game":{"system":"gba","name":"…","crc32":"…"}}`
   (`game` comes from the memory source, see [ADR 0013](adr/0013-memory-sources.md); `null` when nothing is running.)
2. Server → agent, text frame `watch`: the regions to read. An empty list means "unsupported game" or "nothing to read".
   `{"type":"watch","regions":[{"address":33702532,"length":600,"every_ms":1000}]}`
   A new `watch` replaces the previous one and can arrive at any time.
3. Agent → server, one binary frame per reading that changed:
   `kind (u8 = 1) · address (u32, little endian) · encoding (u8, 0 = raw) · bytes`.
   A region is sent the first time it is read and then only when its bytes changed.

A region is identified by its address and length on both sides. When a new `watch` keeps a region, neither side
forgets it: the agent does not send it again and the server keeps the bytes it has. A region that leaves the
`watch` is forgotten by both. A new `hello` or a new connection forgets everything.

### Regions behind pointers

The server follows pointers, not the agent. It asks for the pointer as a region; when the pointer arrives or
changes, it sends a new `watch` with the region the pointer leads to. The agent stays a plain reader, and each
game's rules stay on the server ([ADR 0004](adr/0004-decoders-on-server.md)). The server only follows a pointer
into the console's work RAM.

### What the agent guarantees

- It only reads, through its memory source, the addresses in the last `watch`. It never writes memory and never
  runs anything it receives. Messages it does not know are ignored.
- It refuses a `watch` with more than 64 regions, a region over 64 KiB, more than 256 KiB in total, or a region
  read more often than every 250 ms. Reading memory must never slow the game down.
- It refuses to send its token over plain `http://`, except to the same machine.

### Keeping the connection

- The server pings every 30 seconds and drops an agent that does not answer in 10.
- The agent reconnects when the server is silent for 90 seconds or the connection breaks, waiting 1, 2, 4… up to
  60 seconds between attempts.
- A device has one connection: a new one replaces the old one. Revoking a device closes its connection at once.

## Open points

- Compression: only `encoding` 0 (raw) exists. Only changed regions are sent, so traffic is already small;
  a codec will be added if measurements on a real connection ask for it.
- Sending only the changed bytes of a large region instead of the whole region.
