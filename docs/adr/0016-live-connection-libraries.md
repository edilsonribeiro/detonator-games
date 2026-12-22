# 16. Libraries for the live connection

Date: 2026-12-22 · Status: Accepted

## Context
The agent keeps an outbound WebSocket to the server ([0003](0003-agent-pushes-outbound.md)). Neither Rust's nor
Go's standard library has WebSocket, and Rust's has no HTTP client, TLS or JSON.

## Decision
- **Server (Go):** `github.com/coder/websocket`. Small, maintained, works with `net/http` and `context`.
- **Agent (Rust):** `tungstenite` (WebSocket) and `ureq` (the two pairing requests), both blocking and both on
  `rustls` with the bundled Mozilla root certificates; `serde` and `serde_json` for the messages.
- No async runtime in the agent: one thread, one loop, a read timeout as the clock.

## Consequences
- The agent is a single binary of about 5 MB (x86-64 build) using about 4 MB of memory, with no dependency on the handheld's
  TLS library or certificate store (firmwares differ and are often out of date). It still links to the system's
  C library; whether to link it statically is decided with the first real device.
- `rustls` uses `ring`, which has C and assembly: cross-compiling to the handheld needs an ARM C compiler.
  Not set up yet; to do with the first real device.
- Bundled root certificates only change with an agent release.
