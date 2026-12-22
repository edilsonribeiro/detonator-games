# Detonator Games

Live status of the game running on your retro handheld, from anywhere, with optional tips and builds for that game.

> Status: design. The decisions are in [`docs/adr/`](docs/adr/), the architecture in
> [`docs/architecture.md`](docs/architecture.md), the device protocol in [`docs/protocol.md`](docs/protocol.md).
> It grows out of a working prototype for Pokémon FireRed and Emerald on an Anbernic RG35XX SP.

## How it works

A small agent on the handheld reads the emulator's memory and sends it, over an outbound encrypted connection, to
the server. The server understands each supported game and shows its state on a web page that only you can open.

| Part | Language | Folder |
|---|---|---|
| Device agent (Knulli, Batocera) | Rust | `agent/` |
| Server and game decoders | Go | `server/` |
| Web page | HTML, CSS, JavaScript | `web/` |

First release: the generation 3 Pokémon games (FireRed, LeafGreen, Ruby, Sapphire, Emerald).

## Build

```sh
cd agent && cargo build                                    # device agent
cd server && go test ./... && go build -o bin/ ./cmd/...   # server
./bin/detonator-server -insecure-cookies                   # http://localhost:8080, local development
```

The server already has accounts, sign-in and device pairing: see [`docs/api.md`](docs/api.md).

## License

[GNU AGPL-3.0](LICENSE). If you run a modified server for others, you must publish your changes.
Pokémon and all game names, images and data belong to their owners; this project ships no game assets.
