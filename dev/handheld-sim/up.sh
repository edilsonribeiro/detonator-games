#!/bin/sh
# Starts the pretend handheld in the foreground. Ctrl+C stops it.
#   dev/handheld-sim/up.sh <folder with your ROM and save> [server address]
set -eu
here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../.." && pwd)
game=$(realpath "${1:?usage: up.sh <folder with your ROM and save> [server address]}")
server=${2:-http://127.0.0.1:8080}

# Prefer the ARM64 build (what a real handheld runs); fall back to this computer's build.
agent=$root/agent/target/aarch64-unknown-linux-gnu/release
[ -x "$agent/detonator-agent" ] || agent=$root/agent/target/release
[ -x "$agent/detonator-agent" ] || { echo "build the agent first (see README.md)" >&2; exit 1; }

docker build -q -t detonator-handheld-sim "$here" > /dev/null
tty=; [ -t 0 ] && tty=-it
exec docker run --rm $tty --name detonator-sim --network host -e SERVER="$server" \
    -v "$game":/game:ro -v "$agent":/agent:ro -v detonator-sim-state:/state detonator-handheld-sim
