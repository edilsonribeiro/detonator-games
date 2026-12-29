# Detonator Games

Live status of the game running on your retro handheld, from anywhere, with optional tips and builds for that game.

> Status: early, working end to end in development. The decisions are in [`docs/adr/`](docs/adr/), the architecture in
> [`docs/architecture.md`](docs/architecture.md), the device protocol in [`docs/protocol.md`](docs/protocol.md).
> It grows out of a working prototype for Pokémon FireRed and Emerald on an Anbernic RG35XX SP.

## How it works

A small agent on the handheld reads the emulator's memory and sends it, over an outbound encrypted connection, to
the server. The server understands each supported game and shows its state on a web page that only you can open.

| Part | Language | Folder |
|---|---|---|
| Device agent (Knulli, Batocera) | Rust | `agent/` |
| Server and game decoders | Go | `server/` |
| Site | HTML built by the server, htmx | `server/internal/httpapi/web/` |

First release: the generation 3 Pokémon games (FireRed, LeafGreen, Ruby, Sapphire, Emerald).

## Build

```sh
cd agent && cargo test && cargo build --release            # device agent
cd server && go test ./... && go build -o bin/ ./cmd/...   # server
./bin/detonator-pack -o firered.json /path/to/game.gba     # names and maps, from your own copy (optional)
./bin/detonator-server -insecure-cookies -data firered.json # the site at http://localhost:8080, local development

# the real agent against the server and a pretend RetroArch
cd server && DETONATOR_AGENT_BIN=$PWD/../agent/target/release/detonator-agent go test ./... -run EndToEnd
```

No handheld on your desk? [`dev/handheld-sim`](dev/handheld-sim/README.md) runs the real RetroArch and the ARM64
agent in a container, with your own ROM.

On the handheld (RetroArch with Network Commands enabled):

```sh
detonator-agent pair --server https://your.server   # shows a code to type on the site
detonator-agent run                                 # sends the running game's memory
```

Or, from your computer, let [`dev/handheld-install/install.sh`](dev/handheld-install/install.sh) copy the ARM64 agent to a
Knulli or Batocera handheld, pair it and start it with the system.

So far: accounts, sign-in, device pairing ([`docs/api.md`](docs/api.md)) and the sync that carries
the game's memory from the handheld to the server ([`docs/protocol.md`](docs/protocol.md)). The server decodes Pokémon FireRed and Emerald
into a team, a bag, badges, PC boxes and battles (`GET /v0/devices/{id}/state`); names, maps
and battle advice come from an optional [data pack](docs/data-pack.md) that `detonator-pack` builds from your own copy
of the game, and the story and a suggested team from an optional [guide](docs/guides.md). The site shows it live, in English and Portuguese: sign up, type the code your
handheld shows, open the handheld's page.

Not there yet: running on a real handheld outside development.

## License

[GNU AGPL-3.0](LICENSE). If you run a modified server for others, you must publish your changes.
Pokémon and all game names, images and data belong to their owners; this project ships no game assets.
