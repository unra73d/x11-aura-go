#!/bin/bash
# Downloads what the programs need and builds them, for Linux on x86-64.
#
#   ./setup.sh                 the desktop (aura), listen and frieren
#   ./setup.sh aura listen    only these
#
# Files that are already here are not downloaded again. listen downloads 1 GB and
# frieren 0.3 GB. It needs Go, and also gcc, curl, bzip2, Python and PipeWire for
# listen and frieren.
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")"

SHERPA=https://github.com/k2-fsa/sherpa-onnx/releases/download
ENGINE=sherpa-onnx-v2.0.4-linux-x64-shared
LILTTS=https://huggingface.co/skypro1111/liltts/resolve/main/web
VOICE=https://github.com/unra73d/frieren-tts/releases/download/v1.0

tmp="$(mktemp -d "$PWD/.setup.XXXXXX")" # next to the models, since /tmp may be in memory
trap 'rm -rf "$tmp"' EXIT

# fetch URL SHA256: downloads to $tmp and checks the file
fetch() {
	local file="$tmp/${1##*/}"
	[ -e "$file" ] && return
	echo "Downloading ${1##*/}"
	curl -fL --retry 5 -C - --progress-bar -o "$file.part" "$1"
	echo "$2  $file.part" | sha256sum -c --quiet
	mv "$file.part" "$file"
}

# unpack URL SHA256: downloads an archive and unpacks it; the folder is then $dir
unpack() {
	fetch "$1" "$2"
	dir="$tmp/$(basename "$1" .tar.bz2)"
	dir="${dir%.tgz}"
	[ -d "$dir" ] || tar -xf "$tmp/${1##*/}" -C "$tmp"
}

engine() {
	unpack "$SHERPA/v2.0.4/$ENGINE.tar.bz2" 941e4d2617bd6cc7a57c0b5db13d1066cecaf1972c500e885bbfd754d441f4d0
}

# model FOLDER NAME SHA256: a speech recognition model
model() {
	[ -d "$1" ] && return
	unpack "$SHERPA/asr-models/$2.tar.bz2" "$3"
	mv "$dir" "$1"
}

# add_voice FILE: adds voice 10 to the ten of Supertonic, a mix of the voices 0
# and 2 that speaks at the pace of voice 0
add_voice() {
	python3 -I - "$1" <<'E'
import array, struct, sys

b = open(sys.argv[1], "rb").read()
assert struct.unpack("<6q", b[:48]) == (10, 50, 256, 10, 8, 16), "unknown format of voice.bin"
a = array.array("f", b[48:])
A, B = 50 * 256, 8 * 16
tone, pace = a[: 10 * A], a[10 * A :]
new = array.array("f", (0.5 * a[i] + 0.5 * a[2 * A + i] for i in range(A)))
out = struct.pack("<6q", 11, 50, 256, 11, 8, 16) + (tone + new + pace + pace[:B]).tobytes()
open(sys.argv[1], "wb").write(out)
E
}

build() { (cd "$1" && GOEXPERIMENT=simd go build -trimpath -ldflags='-s -w' -o "$2" .); }

setup_aura() { ./build.sh; }

setup_dictate() {
	if [ ! -e listen/lib/libonnxruntime.so ] || [ ! -e listen/include/c-api.h ]; then
		engine
		mkdir -p listen/lib listen/include
		cp "$dir/include/sherpa-onnx/c-api/c-api.h" listen/include/
		cp "$dir"/lib/{libsherpa-onnx-c-api,libonnxruntime}.so listen/lib/
	fi
	model listen/model-live sherpa-onnx-nemotron-3.5-asr-streaming-0.6b-560ms-int8-2026-06-11 \
		c6bf5e0df765f9d5b43bc9e0536d4b4b3e7d40bdf5ecf13e45f134c51c05ae3a
	model listen/model-after sherpa-onnx-nemo-parakeet-tdt-0.6b-v3-int8 \
		45894326b0394a80b928be7f80dad937e94275acd0ebbd8de356c95f4d539f9d
	build listen aura-listen
}

setup_frieren() {
	local l=frieren/liltts
	if [ ! -e frieren/sherpa-onnx/lib/libonnxruntime.so ]; then
		engine
		mkdir -p frieren/sherpa-onnx/{bin,lib}
		cp "$dir/bin/sherpa-onnx-offline-tts" frieren/sherpa-onnx/bin/
		cp "$dir"/lib/{libsherpa-onnx-c-api,libonnxruntime}.so frieren/sherpa-onnx/lib/
	fi
	if [ ! -e $l/lib/libonnxruntime.so ]; then
		unpack https://github.com/microsoft/onnxruntime/releases/download/v1.32.0/onnxruntime-linux-x64-1.32.0.tgz \
			bb169b7e374731730d2ae406fb39de7be4b315f413a9132efe896261c31bb503
		mkdir -p $l/lib
		cp -L "$dir/lib/libonnxruntime.so.1" "$dir/LICENSE" $l/lib/
		ln -s libonnxruntime.so.1 $l/lib/libonnxruntime.so
	fi
	if [ ! -d frieren/supertonic ]; then
		unpack "$SHERPA/tts-models/sherpa-onnx-supertonic-3-tts-int8-2026-05-11.tar.bz2" \
			82fa96f91c4ef8abaae3a14a3f4153facf88bed821d1f7331cec2700f432c427
		add_voice "$dir/voice.bin"
		mv "$dir" frieren/supertonic
	fi
	if [ ! -e $l/frieren.onnx ]; then
		fetch "$VOICE/frieren.onnx" ac2335deb5265d266f38ce8b4a27f0961a0ac64bc9b924c4d8da8ee60c96b340
		mv "$tmp/frieren.onnx" $l/
	fi
	if [ ! -e $l/stress.bin ]; then
		fetch "$LILTTS/stress.bin.gz" 49c4f452e063183c12859caf546d447ddd9268a83146a974c0f2205858cd3e39
		gunzip "$tmp/stress.bin.gz"
		mv "$tmp/stress.bin" $l/
	fi
	build frieren/tempo tempo
	build $l liltts
}

[ $# -gt 0 ] || set -- aura listen frieren
for name; do
	case "$name" in
	aura | listen | frieren) ;;
	*) echo "Error: there is no program $name. Choose aura, listen or frieren." >&2; exit 2 ;;
	esac
done
for name; do
	echo "== $name"
	"setup_$name"
done
echo "Done."
