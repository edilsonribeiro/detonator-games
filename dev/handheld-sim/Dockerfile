# A pretend handheld for development: the real RetroArch with the mGBA core, headless,
# plus what is needed to run the ARM64 build of the agent on any computer.
# It ships no game: you mount your own ROM (and save) when running it. See README.md.
FROM debian:bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends \
        retroarch libretro-mgba xvfb xauth libgl1-mesa-dri \
        qemu-user libc6-arm64-cross libgcc-s1-arm64-cross ca-certificates \
    && rm -rf /var/lib/apt/lists/*
COPY entrypoint.sh /entrypoint.sh
ENV SERVER=http://127.0.0.1:8080 NAME=handheld-sim DETONATOR_CONFIG=/state/agent.json QEMU_LD_PREFIX=/usr/aarch64-linux-gnu
VOLUME /state
ENTRYPOINT ["/entrypoint.sh"]
