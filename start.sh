#!/bin/bash
# Starts only the glow, for other desktops than Aura, when the sound server has a speaker and a microphone.
# At login they can appear later than the desktop, and it exits without them.
for _ in {1..60}; do
	wpctl inspect @DEFAULT_AUDIO_SINK@ >/dev/null 2>&1 &&
		wpctl inspect @DEFAULT_AUDIO_SOURCE@ >/dev/null 2>&1 && break
	sleep 1
done
exec "$(dirname "$(readlink -f "$0")")/bin/aura-glow" "$@"
