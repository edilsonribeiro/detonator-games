# 5. Device agent in Rust

Date: 2026-12-22 · Status: Accepted

## Context
The agent runs on handhelds with little RAM, next to the emulator, and must never slow the game down.
Options considered: Go and Rust, both producing a single static binary for ARM Linux.

## Decision
Write the agent in Rust.

## Consequences
- Small binary (about 1–3 MB) and no garbage collector, so minimal memory and CPU next to the emulator.
- Cross-compiling needs the target toolchain (musl, ARM linker); it goes in the build scripts and CI.
- The agent and the server use different languages, so the wire protocol must be specified and versioned.
