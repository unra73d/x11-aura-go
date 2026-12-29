#!/bin/bash
# Builds Aura, checks spec/ and runs the scenarios on an invisible screen in a container. It needs Podman.
# Nothing of the own desktop is touched. Pictures and logs go to dist/scenarios.
#
#	test/run.sh [-test.run REGEX]
#
# With SCENARIOS=FILE it runs these built scenarios, for who must not see how they are written.
set -euo pipefail
[ -z "${SCENARIOS:-}" ] || SCENARIOS=$(realpath "$SCENARIOS")
cd "$(dirname "$(readlink -f "$0")")/.."
export GOEXPERIMENT=simd
./build.sh
go vet ./...
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
if [ "${SCENARIOS:-}" ]; then
	cp "$SCENARIOS" "$work/scenarios"
else
	go test ./test/spec
	CGO_ENABLED=0 go test -c -trimpath -o "$work/scenarios" ./test/scenario
fi
rm -rf dist/scenarios
mkdir -p dist/scenarios
podman=(podman --events-backend=none)
"${podman[@]}" build -q -t localhost/aura-scenarios -f test/Containerfile test >/dev/null
"${podman[@]}" run --rm --init --network=none --userns=keep-id -e AURA_SCENARIOS=1 -e AURA_OUT=/out \
	-e PATH=/aura:/usr/bin:/bin:/usr/sbin:/sbin \
	-v "$PWD/bin:/aura:ro" -v "$work/scenarios:/scenarios:ro" -v "$PWD/dist/scenarios:/out" \
	localhost/aura-scenarios /scenarios -test.v "$@"
