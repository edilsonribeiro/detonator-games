# 3. A device agent pushes state out; nothing connects into the device

Date: 2026-12-22 · Status: Accepted

## Context
The prototype (a private Python project) pulls memory from RetroArch over UDP 55355, which only works on the same home network. The status
must be live (about once per second) and work on any Wi-Fi or phone hotspot. Third-party status (RetroAchievements
rich presence) updates every two minutes and was rejected.

## Decision
A small agent runs on the handheld (Knulli, Batocera). It reads RetroArch locally (`READ_CORE_MEMORY` on localhost)
and pushes to the server over an outbound, encrypted connection (HTTPS requests, see [0017](0017-http-sync-and-sse.md); at first a WebSocket over TLS).

## Consequences
- No port forwarding, VPN or Tailscale on the device.
- The agent only sends. It never accepts commands, so a compromised server cannot drive the device.
- Without internet there is no remote status; the local page of the prototype can stay for home use.
