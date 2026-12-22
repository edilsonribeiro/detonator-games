# 10. One repository for agent, server and web page

Date: 2026-12-22 · Status: Accepted

## Context
The agent (Rust), the server (Go) and the page talk through a versioned protocol (see `docs/protocol.md`).
They change together while the protocol is young.

## Decision
Keep them in one repository: `agent/`, `server/`, `web/`, `docs/`. Each part has its own build and tests.

## Consequences
- A protocol change and both sides of it land in one commit and one review.
- CI must build each part only when its folder changes, to stay fast.
- Releases are tagged per part (`agent-v0.1.0`, `server-v0.1.0`), since devices update less often than the server.

Amended by [0019](0019-server-rendered-pages-with-htmx.md): the site is built by the server and lives in
`server/internal/httpapi/web/`; there is no separate `web/` folder.
