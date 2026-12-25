#!/bin/bash
# Reads text aloud: Ukrainian with liltts, English with Pocket TTS in the same voice,
# other languages with Supertonic 3.
#
#   tts "some text"        echo "some text" | tts
#   tts -e sad "..."       emotion (default sad): neutral, excited, angry, happy, annoyed, sad,
#                          surprised, thoughtful, curious, whispers, shouting, sarcastic, laughing,
#                          or a mix: -e sad:0.7,curious:0.5
#   tts "Ого. [sad] Шкода." changes the emotion inside the text
#   tts -v boyd "..."      voice: siren (default) or boyd; 0 to 10 are the voices of Supertonic
#   tts -s 1.2 "..."       speed, 0.5 to 3 (default 1.3; English 1, voice 10 1.45)
#   tts -l de "..."        language, read by Supertonic (default: uk for Cyrillic text, otherwise en)
#   tts -o out.wav "..."   save to a file instead of playing
#
# Defaults can be set with TTS_VOICE, TTS_SPEED, TTS_EMOTION and TTS_STEPS (Supertonic).
set -euo pipefail

DIR="$(dirname "$(readlink -f "$0")")"
MODEL="$DIR/supertonic"
voice="${TTS_VOICE:-siren}" emotion="${TTS_EMOTION:-sad}" speed="${TTS_SPEED:-}" steps="${TTS_STEPS:-8}" lang="" out=""

while getopts "v:e:s:l:o:h" opt; do
	case "$opt" in
	v) voice="$OPTARG" ;;
	e) emotion="$OPTARG" ;;
	s) speed="$OPTARG" ;;
	l) lang="$OPTARG" ;;
	o) out="$OPTARG" ;;
	h) sed -n '2,16s/^# \{0,1\}//p' "$0"; exit 0 ;;
	*) exit 2 ;;
	esac
done
shift $((OPTIND - 1))

text="$*"
if [ -z "$text" ] && [ ! -t 0 ]; then
	text="$(cat)"
fi
if [ -z "${text//[[:space:]]/}" ]; then
	echo "Error: no text, neither as an argument nor on stdin." >&2
	exit 1
fi

if [ -z "$lang" ]; then
	lang=en
	if grep -qP '\p{Cyrillic}' <<<"$text"; then
		lang=uk
	fi
fi

voice="${voice,,}"
if ! [[ "$voice" =~ ^([0-9]|10|siren|boyd)$ ]]; then
	echo "Error: voice must be siren, boyd or 0 to 10." >&2
	exit 2
fi
if [[ "$voice" == [sb]* ]]; then
	if [ "$lang" = uk ]; then
		exec "$DIR/liltts/liltts" "$voice" "${speed:-1.3}" "$emotion" ${out:+"$out"} <<<"$text"
	fi
	if [ "$lang" = en ]; then
		if [ -z "$speed" ] || [ "$speed" = 1 ]; then
			exec "$DIR/liltts/liltts" english 1 "$emotion" ${out:+"$out"} <<<"$text"
		fi
		wav="$(mktemp "${XDG_RUNTIME_DIR:-/tmp}/tts.XXXXXX.wav")"
		trap 'rm -f "$wav" "$wav.fast"' EXIT
		trap 'exit 130' INT TERM
		"$DIR/liltts/liltts" english 1 "$emotion" "$wav" <<<"$text"
		"$DIR/tempo/tempo" "$speed" "$wav" "$wav.fast" 2>/dev/null
		if [ -n "$out" ]; then cp "$wav.fast" "$out"; else pw-play "$wav.fast"; fi
		exit 0
	fi
	voice=10 # for the languages that the other models do not speak
fi
if [ -z "$speed" ]; then
	speed=1.3
	[ "$voice" = 10 ] && speed=1.45
fi
# Supertonic would read the emotions aloud.
text="$(sed -E 's/\[(neutral|excited|angry|happy|annoyed|sad|surprised|thoughtful|curious|whispers|shouting|sarcastic|laughing)\]//gI' <<<"$text")"

tmp="$(mktemp -d "${XDG_RUNTIME_DIR:-/tmp}/tts.XXXXXX")"
producer=""
cleanup() {
	if [ -n "$producer" ]; then
		# The engine first: once its parent is gone, it can no longer be found.
		pkill -P "$producer" 2>/dev/null || true
		kill "$producer" 2>/dev/null || true
	fi
	rm -rf "$tmp"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

# synth TEXT FILE
synth() {
	"$DIR/sherpa-onnx/bin/sherpa-onnx-offline-tts" \
		--supertonic-duration-predictor="$MODEL/duration_predictor.int8.onnx" \
		--supertonic-text-encoder="$MODEL/text_encoder.int8.onnx" \
		--supertonic-vector-estimator="$MODEL/vector_estimator.int8.onnx" \
		--supertonic-vocoder="$MODEL/vocoder.int8.onnx" \
		--supertonic-tts-json="$MODEL/tts.json" \
		--supertonic-unicode-indexer="$MODEL/unicode_indexer.bin" \
		--supertonic-voice-style="$MODEL/voice.bin" \
		--num-threads=2 --num-steps="$steps" --lang="$lang" --sid="$voice" \
		--output-filename="$2" -- "$1" >"$tmp/log" 2>&1 </dev/null || return 1
	# The model drops sounds when it speaks fast, so speed up the finished audio instead.
	if [ "$speed" != 1.0 ] && [ "$speed" != 1 ]; then
		"$DIR/tempo/tempo" "$speed" "$2" "$2.fast" 2>"$tmp/log" && mv "$2.fast" "$2"
	fi
}

if [ -n "$out" ]; then
	synth "$text" "$tmp/out.wav" || { tail -5 "$tmp/log" >&2; exit 1; }
	cp "$tmp/out.wav" "$out"
	exit 0
fi

# Prints one chunk per line. The first is short, so that speech starts soon.
# The next ones grow: each is prepared while the one before it is playing.
split_text() {
	perl -CSDA -Mutf8 -0777 -e '
		my $t = <STDIN>; my @part;
		for my $para (split /\n\s*\n/, $t) {
			$para =~ s/\s+/ /g; $para =~ s/^ | $//g;
			$para =~ s/(?<!\bMr)(?<!\bMrs)(?<!\bDr)(?<!\bSt)(?<!\bvs)(?<!\bвул)(?<!\bім)([.!?…]["»”\x27)]*) (?=[\p{Lu}\d"«“(\x27—-])/$1\n/g;
			for my $s (split /\n/, $para) {
				while (length $s > 280) {    # a very long sentence: cut at a comma or a space
					$s =~ s/^(.{80,280}[,;:]) // or $s =~ s/^(.{1,280}) // or $s =~ s/^(.{280})// or last;
					push @part, $1;
				}
				push @part, $s if $s =~ /[\p{L}\p{N}]/;
			}
		}
		my @min = (60, 110, 200); my ($buf, $n) = ("", 0);
		for my $s (@part) {
			my $want = $min[$n < $#min ? $n : $#min];
			if (length $buf && length($buf) + length($s) > $want * 1.6 && length $buf >= $want / 2) {
				print "$buf\n"; $n++; $buf = "";
				$want = $min[$n < $#min ? $n : $#min];
			}
			$buf .= (length $buf ? " " : "") . $s;
			if (length $buf >= $want) { print "$buf\n"; $n++; $buf = ""; }
		}
		print "$buf\n" if length $buf;
	'
}

produce() {
	local i=0 chunk
	while IFS= read -r chunk; do
		while [ -e "$tmp/$((i - 3)).wav" ]; do sleep 0.2; done # stay at most three chunks ahead
		synth "$chunk" "$tmp/part.wav" || return 1
		mv "$tmp/part.wav" "$tmp/$i.wav"
		i=$((i + 1))
	done < <(split_text <<<"$text")
	touch "$tmp/done"
}

produce &
producer=$!
for ((i = 0; ; i++)); do
	until [ -e "$tmp/$i.wav" ]; do
		if [ -e "$tmp/done" ]; then
			[ -e "$tmp/$i.wav" ] && break
			exit 0
		fi
		if ! kill -0 "$producer" 2>/dev/null && [ ! -e "$tmp/done" ]; then
			tail -5 "$tmp/log" >&2
			exit 1
		fi
		sleep 0.05
	done
	pw-play "$tmp/$i.wav"
	rm "$tmp/$i.wav"
done
