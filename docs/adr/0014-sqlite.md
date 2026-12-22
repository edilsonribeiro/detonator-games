# 14. SQLite for accounts and devices

Date: 2026-12-22 · Status: Accepted

## Context
The server stores accounts, sessions, pairing codes and devices. It first runs on a phone (0006) for a few dozen users.

## Decision
Use SQLite, one file, through the pure-Go driver `modernc.org/sqlite`. All access goes through the `Store` interface.

## Consequences
- Nothing to install or operate on the phone; a backup is a file copy.
- The pure-Go driver keeps cross-compilation to ARM a single command (no C toolchain).
- One writer at a time. Enough at this scale; a move to PostgreSQL is a new `Store` implementation.
- The live game state is not stored here: it stays in memory (latest state per device).
