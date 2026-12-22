# 6. Server in Go

Date: 2026-12-22 · Status: Accepted

## Context
The first server runs on an Android phone (Samsung Galaxy A71, Termux, ARM64) that already hosts other sites
behind a tunnel. Options considered: TypeScript, Go and Rust.

## Decision
Write the server in Go and run it first on the A71.

## Consequences
- One static binary, cross-compiled with `GOOS=linux GOARCH=arm64`; no runtime to install on the phone.
- The decoders from the prototype (Python) are ported to Go.
- A phone serves a few dozen users. The design must allow moving to a regular host without a rewrite: storage and
  configuration behind interfaces, no assumptions about the phone.
