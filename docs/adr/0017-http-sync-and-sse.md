# 17. Plain HTTP from the handheld, Server-Sent Events to the page; no WebSocket

Date: 2026-12-22 · Status: Accepted · Supersedes [0016](0016-live-connection-libraries.md); amends the transport in [0003](0003-device-agent-pushes.md)

## Context
The first version of the live connection was a WebSocket kept open by the agent (0016). It worked, but the traffic
is small and slow: about once a second the handheld sends what changed, and the server answers with a short list.
The page has the opposite shape: everything flows from the server to the browser, which only watches.

## Decision
- **Handheld → server:** one HTTPS request per round, `POST /v0/agent/sync`. The request carries the memory that
  changed; the response carries the list of what to read. The connection is reused between requests (keep-alive).
- **Server → browser:** Server-Sent Events (to be built with the page). One-way, plain HTTP, reconnects by itself
  in the browser (`EventSource`), needs no library on the server.
- No WebSocket anywhere. `tungstenite` (agent) and `coder/websocket` (server) are removed.

Still in use from 0016: `ureq` on `rustls` with bundled root certificates, `serde`/`serde_json`, no async runtime,
and `cargo zigbuild` to cross-compile (`ring` needs a C compiler for ARM).

## Alternatives considered
- **WebSocket** (the previous choice): the server can speak at any moment and there is a little less overhead.
  Neither matters at one exchange per second, and it costs a library on each side plus connection state to manage.
- **HTTP for the memory plus SSE for the list of regions:** two channels to keep in step where one request does both.
- **gRPC, MQTT, raw TCP:** heavier, an extra broker to operate, or not able to cross an HTTP tunnel or proxy.

## Consequences
- A new list of regions (a pointer moved, a battle began) reaches the agent with the answer to its next request,
  up to one second later. The page also refreshes about once a second, so this is not visible.
- There is no connection to tell that a handheld is gone: it is offline after 10 seconds without a request.
- Reconnecting is not a special case: the next request simply works. The agent only backs off when requests fail.
- Because the agent sends only what changed, both sides must agree on what was already sent. A session id in every
  request and response is that agreement; when they differ (server restarted, handheld idle for long) the agent
  sends everything again.
- A revoked device is refused at its next request and what it had sent is dropped at once.
- About 300 bytes of headers per request; `curl` is enough to debug the whole exchange.
- With SSE, a tunnel or proxy that buffers responses would delay the page: the server must send a comment line
  every few seconds, and this must be checked on the real host.
