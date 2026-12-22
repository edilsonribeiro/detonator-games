#!/bin/sh
# Starts RetroArch on the mounted ROM and then the agent, as on a handheld.
set -eu

ROM=$(find /game -maxdepth 1 -type f \( -name '*.gba' -o -name '*.gbc' -o -name '*.gb' \) | head -n 1)
[ -n "$ROM" ] || { echo "mount a folder with a ROM at /game" >&2; exit 1; }
[ -x /agent/detonator-agent ] || { echo "mount the folder with the detonator-agent binary at /agent" >&2; exit 1; }

# Work on a copy: the mounted game folder is never written to.
mkdir -p /run/game /run/retroarch
cp /game/* /run/game/
ROM="/run/game/$(basename "$ROM")"

cat > /run/retroarch/retroarch.cfg <<CFG
network_cmd_enable = "true"
network_cmd_port = "55355"
video_driver = "sdl2"
audio_driver = "null"
input_driver = "null"
audio_enable = "false"
pause_nonactive = "false"
savefile_directory = "/run/game"
savestate_directory = "/run/game"
sort_savefiles_enable = "false"
sort_savestates_enable = "false"
config_save_on_exit = "false"
CFG

echo "starting RetroArch with $(basename "$ROM")"
xvfb-run -a -s "-screen 0 640x480x24" retroarch --config /run/retroarch/retroarch.cfg \
    -L /usr/lib/x86_64-linux-gnu/libretro/mgba_libretro.so ${STATE_SLOT:+--entryslot "$STATE_SLOT"} "$ROM" \
    > /run/retroarch/log 2>&1 &
sleep 3
kill -0 $! 2>/dev/null || { cat /run/retroarch/log >&2; echo "RetroArch did not start" >&2; exit 1; }

# The agent binary may be ARM64 (the real handheld build): qemu runs it on any computer.
AGENT=/agent/detonator-agent
if [ "$(od -An -tx1 -j18 -N1 "$AGENT" | tr -d ' ')" = "b7" ] && [ "$(uname -m)" != "aarch64" ]; then
    echo "the agent is an ARM64 binary: running it under qemu"
    AGENT="qemu-aarch64 $AGENT"
fi
[ -f "$DETONATOR_CONFIG" ] || $AGENT pair --server "$SERVER" --name "$NAME" ${ALLOW_HTTP:+--allow-insecure-http}
exec $AGENT run
