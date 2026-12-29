#!/bin/bash
# Tries the package on bare systems: installs it in containers, starts the session on an invisible screen and
# uses all programs. It needs Podman, and downloads the images. Nothing of the own desktop is touched.
#
#	./build.sh deb && test/smoke/distros.sh [image...]
#
# With MINIMAL=1 the Debian and Ubuntu ones get only the packages of the short list in the README.
set -eu
cd "$(dirname "$0")/../.."
images=("$@")
[ $# -gt 0 ] || images=(docker.io/library/{debian:12,debian:13,ubuntu:22.04,ubuntu:24.04,fedora:latest,archlinux:latest} docker.io/opensuse/leap:latest)
deb=$(ls -t dist/aura-desktop_*_amd64.deb | head -1)
work=${OUT:-$(mktemp -d)}
rm -rf "$work/in"
mkdir -p "$work/in/root"
cp "$deb" "$work/in/aura.deb"
dpkg-deb -x "$deb" "$work/in/root"
CGO_ENABLED=0 go build -trimpath -o "$work/in/smoke" ./test/smoke
CGO_ENABLED=0 go test -c -trimpath -o "$work/in/scenarios" ./test/scenario
cp test/smoke/inside.sh "$work/in/"
one() {
	local name=${1##*/}
	name=${name/:/-}
	podman unshare rm -rf "${work:?}/$name" # some files belong to users of the container
	mkdir -p "$work/$name"
	timeout 900 podman --events-backend=none run --rm -e MINIMAL="${MINIMAL:-}" --name "aura-smoke-$name-$$" --userns=keep-id:uid=1000,gid=1000 --user 0 \
		-v "$work/in:/in:ro" -v "$work/$name:/out" "$1" sh /in/inside.sh >"$work/$name/result" 2>"$work/$name/errors" ||
		echo "FAIL the container ended with $?" >>"$work/$name/result"
}
echo "$deb, pictures in $work"
for i in "${images[@]}"; do one "$i" & done
wait
bad=0
for i in "${images[@]}"; do
	name=${i##*/}
	name=${name/:/-}
	echo
	grep -v '^ok' "$work/$name/result" || true
	echo "$(grep -c '^ok' "$work/$name/result" || true) ok"
	if ! grep -q '^ok' "$work/$name/result" || grep -q '^FAIL' "$work/$name/result"; then
		echo "$name FAILED"
		bad=1
	fi
done
exit $bad
