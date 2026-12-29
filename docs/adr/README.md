# Architecture Decision Records

One file per decision, in the [Michael Nygard format](https://cognitect.com/blog/2011/11/15/documenting-architecture-decisions):
context, decision, consequences. A decision is never edited after it is accepted; a new record supersedes it.

| # | Decision | Status |
|---|---|---|
| [0001](0001-record-decisions.md) | Record architecture decisions | Accepted |
| [0002](0002-open-source-agpl.md) | Open source under AGPL-3.0, funded by donations | Accepted |
| [0003](0003-device-agent-pushes.md) | A device agent pushes state out; nothing connects into the device | Accepted |
| [0004](0004-decoders-on-server.md) | Game decoders run on the server; the agent sends raw memory | Accepted |
| [0005](0005-agent-in-rust.md) | Device agent in Rust | Accepted |
| [0006](0006-server-in-go.md) | Server in Go | Accepted |
| [0007](0007-passwordless-login.md) | Passwordless login: e-mail code for people, pairing code for devices | Superseded by 0012 |
| [0008](0008-english-first-i18n.md) | English codebase, translated interface | Accepted |
| [0009](0009-first-release-scope.md) | First release: Pokémon generation 3 only | Accepted |
| [0010](0010-monorepo.md) | One repository for agent, server and web page | Accepted |
| [0011](0011-email-resend.md) | Login e-mails through Resend | Superseded by 0012 |
| [0012](0012-username-password-login.md) | Username and password login, no e-mail | Accepted |
| [0013](0013-memory-sources.md) | Memory sources behind one interface; RetroArch first | Accepted |
| [0014](0014-sqlite.md) | SQLite for accounts and devices | Accepted |
| [0015](0015-device-shows-pairing-code.md) | The handheld shows the pairing code; the person types it on the site | Accepted |
| [0016](0016-live-connection-libraries.md) | Libraries for the live connection | Superseded by 0017 |
| [0017](0017-http-sync-and-sse.md) | Plain HTTP from the handheld, Server-Sent Events to the page; no WebSocket | Accepted |
| [0018](0018-decoders-and-data-pack.md) | Decoders answer with ids; the game's own names come from a data pack | Accepted |
| [0019](0019-server-rendered-pages-with-htmx.md) | The site is HTML built by the server, with htmx and server-sent events | Accepted |
| [0020](0020-pack-generator-reads-the-rom.md) | The data pack is generated from the user's ROM, by searching for the tables | Accepted |
| [0021](0021-advice-in-the-server-guides-as-files.md) | Advice is computed by the server; guides are files | Accepted |
