# Architecture

## Context

```mermaid
flowchart LR
  player([Player]) -- plays --> handheld[Handheld<br/>Knulli / Batocera + RetroArch]
  handheld -- "live game memory<br/>(outbound, TLS)" --> server[Detonator server]
  player -- "watches status, tips<br/>(browser)" --> server
  server -- "login codes" --> resend[Resend<br/>e-mail API]
```

## Containers

```mermaid
flowchart LR
  subgraph Handheld
    ra[RetroArch<br/>UDP 55355, localhost] <-- READ_CORE_MEMORY --> agent[agent<br/>Rust]
  end
  subgraph Server["Server (Go, first on an Android phone)"]
    api[device gateway<br/>WebSocket] --> dec[game decoders<br/>Pokémon gen 3 first]
    dec --> state[(latest state<br/>per device)]
    web[web app + HTTP API] --> state
    auth[auth<br/>e-mail codes, pairing] --> web
  end
  agent -- "wss: raw memory regions" --> api
  browser([Browser]) -- "https: page, live updates" --> web
```

- The agent never accepts commands; the only thing it receives is the list of memory regions to read ([0003](adr/0003-device-agent-pushes.md)).
- Decoders turn raw memory into game state on the server ([0004](adr/0004-decoders-on-server.md)).
- A person only sees devices paired to their account ([0007](adr/0007-passwordless-login.md)).

## Quality goals

| Goal | How |
|---|---|
| Never slow the game down | Agent in Rust, reads at most once per second, sends only changed regions ([0005](adr/0005-agent-in-rust.md)) |
| Works on any network | Outbound connection only, no ports opened on the device |
| Private by default | Each account sees only its own devices; device tokens are revocable |
| Easy to add a game | Decoder interface on the server; no device update needed |
| Movable hosting | Server is one static binary; storage behind an interface ([0006](adr/0006-server-in-go.md)) |
