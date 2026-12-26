#!/bin/bash
# Finds the best microphone boost: records the same sentence at three levels
# and transcribes each one. The recordings are deleted at the end.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")"

CARD="${CARD:-PCH}" CONTROL="${CONTROL:-Internal Mic Boost}" SECONDS_EACH=7
old="$(amixer -c "$CARD" sget "$CONTROL" | sed -n 's/.*Front Left: \([0-9]*\) .*/\1/p')"
[ -n "$old" ] || { echo "No control '$CONTROL' on card $CARD." >&2; exit 1; }
tmp="$(mktemp -d "${XDG_RUNTIME_DIR:-/tmp}/check-mic.XXXXXX")"
trap 'amixer -q -c "$CARD" sset "$CONTROL" "$old"; rm -rf "$tmp"' EXIT
trap 'exit 130' INT TERM

echo "Read this aloud each time, in your normal voice:"
echo
echo "   Перевір, будь ласка, чому не збирається проєкт, і напиши мені, що треба виправити."
for level in 3 1 0; do
	echo
	read -rp "Boost $level. Press Enter and read. " _
	amixer -q -c "$CARD" sset "$CONTROL" "$level"
	sleep 0.5
	echo "Recording for $SECONDS_EACH seconds..."
	timeout "$SECONDS_EACH" pw-record --raw --rate 16000 --channels 1 --format s16 - >"$tmp/$level.raw" || true
done
echo
echo "Transcribing..."
for level in 3 1 0; do
	echo
	python3 -I - "$tmp/$level.raw" "$level" <<'P'
import array, sys
b = open(sys.argv[1], "rb").read()
a = array.array("h", b[: len(b) // 2 * 2])
if not a:
    sys.exit("nothing was recorded")
loud = sorted(abs(x) for x in a)
clipped = sum(x > 32000 for x in loud) * 100 / len(a)
print(f"Boost {sys.argv[2]}: peak {loud[-1] * 100 // 32768}%, noise floor {loud[len(a) // 10] * 100 / 32768:.2f}%, clipped {clipped:.2f}%")
P
	./aura-listen -file "$tmp/$level.raw"
done
