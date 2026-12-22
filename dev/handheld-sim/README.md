# Pretend handheld

A container that behaves like a handheld for development: the real RetroArch with the mGBA core running a real
game, headless, and the agent next to it. It replaces "I need the device on my desk" for most of the work.

It ships no game. You mount a folder with **your own** ROM and, if you want, its save (`.srm`, same file name).
The folder is mounted read-only and copied inside the container: your files are never changed.

```sh
# 1. the agent, as built for a 64-bit ARM handheld (needs zig and cargo-zigbuild)
cd agent && cargo zigbuild --release --target aarch64-unknown-linux-gnu.2.28

# 2. a server
cd server && go run ./cmd/detonator-server -insecure-cookies

# 3. the handheld
dev/handheld-sim/up.sh ~/games/my-game-folder          # server defaults to http://127.0.0.1:8080
```

The first time it shows a pairing code: sign in on the server and claim it (`POST /v0/devices/claim`).
The pairing is kept in the `detonator-sim-state` Docker volume; `docker volume rm detonator-sim-state` forgets it.

What is and is not the same as a real handheld:

| | Pretend handheld | Real handheld |
|---|---|---|
| RetroArch, core, network commands, game memory | real | real |
| Agent binary | the ARM64 build, run through qemu (or this computer's build) | the ARM64 build |
| System (C library, init, where files live) | Debian | the handheld's firmware |
| Buttons | none: the game stays where it boots, or where `STATE_SLOT` puts it | real |
| Speed, battery, Wi-Fi dropping | not simulated | real |

`-e STATE_SLOT=3` loads a save state (`<game>.state3` in the game folder) so the game starts in the middle of play.
The image is large (about 1.6 GB) because RetroArch needs a display stack even when nothing is shown.
