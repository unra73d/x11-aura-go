#!/bin/bash
# Sets the microphone level and starts dictation on the right Ctrl key.
# The digital microphone of the ThinkPad is quiet, so it needs a boost above 1.
VOLUME="${VOLUME:-2.50}"

# The sound server may still be starting at login. It can also restore an old
# level late, so make sure that the new one stays.
ok=0
for _ in {1..60}; do
	if wpctl get-volume @DEFAULT_AUDIO_SOURCE@ 2>/dev/null | grep -qF "Volume: $VOLUME"; then
		ok=$((ok + 1))
		[ "$ok" -ge 5 ] && break
	else
		ok=0
		wpctl set-volume @DEFAULT_AUDIO_SOURCE@ "$VOLUME" 2>/dev/null
	fi
	sleep 1
done
[ "$ok" -ge 5 ] || echo "Could not set the microphone level." >&2

pgrep -u "$UID" -x dictate >/dev/null && exit 0
exec "$(dirname "$(readlink -f "$0")")/dictate" -level "$VOLUME" -after "" -live Control_R -lang uk-UA -tag dictated
