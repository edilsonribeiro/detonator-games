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

## Sync

About once a second the agent calls `POST /v0/agent/sync` over HTTPS with `Authorization: Bearer <device token>`
([ADR 0017](adr/0017-http-sync-and-sse.md)). The request brings the memory that changed; the response says what
to read from now on.

**Request body** (binary):

```
header length (u32, little endian) · header (JSON)
then, for each reading:  address (u32 LE) · length (u32 LE) · bytes
```

Header: `{"protocol":0,"agent":"0.1.0","source":"retroarch","session":"…","game":{"system":"…","name":"…","crc32":"…"}}`.
`game` comes from the memory source ([ADR 0013](adr/0013-memory-sources.md)) and is `null` when nothing is running.
`session` is the one from the last response, empty on the first request.

**Response** (JSON):
`{"session":"…","interval_ms":1000,"regions":[{"address":33702532,"length":600,"every_ms":1000}]}`.
An empty list means "unsupported game" or "nothing to read". The agent calls again after `interval_ms`.

`401`: the device was revoked; the agent stops and asks to be paired again. `400`: the server does not understand
this agent; it stops. Anything else, or no answer: it tries again after 1, 2, 4… up to 60 seconds.

### Only what changed

A region is sent the first time it is read and then only when its bytes changed. A region is identified by its
address and length on both sides, so when the list keeps a region neither side forgets it. For this to work both
sides must agree on what was already sent:

- **Session.** The server answers every request with its session id for the device. When the agent's id is not
  the server's (first request, server restarted, device idle for 5 minutes), the server starts an empty session
  and ignores the readings in that request; the agent sees a new id and sends everything again.
- **Game change.** When the header names another game, the server forgets what it had and ignores the readings
  in that request; the agent forgets what it sent as soon as it notices the game changed.
- **Failed request.** The agent cannot know whether it arrived, so it sends everything again.

### Regions behind pointers

The server follows pointers, not the agent. It asks for the pointer as a region; the answer to the request that
brings the pointer already lists the region it leads to. The agent stays a plain reader, and each game's rules
stay on the server ([ADR 0004](adr/0004-decoders-on-server.md)). The server only follows a pointer into the
console's work RAM.

### What the agent guarantees

- It only reads, through its memory source, the addresses in the last response. It never writes memory and never
  runs anything it receives. Fields it does not know are ignored.
- It refuses a list with more than 64 regions, a region over 64 KiB, more than 256 KiB in total, or a region
  read more often than every 250 ms. Reading memory must never slow the game down.
- It refuses to send its token over plain `http://`, except to the same machine.

### What the server guarantees

- It keeps only readings of regions it asked for, with the size it asked for. A request is at most 320 KiB.
- A device is online while its last request is less than 10 seconds old.
- Game memory is kept in RAM only and is dropped when the device is revoked or idle for 5 minutes.

## Open points

- Compression. Only changed regions are sent, so traffic is already small; a codec will be added if measurements
  on a real connection ask for it.
- Sending only the changed bytes of a large region instead of the whole region.
