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
./build.sh deb
deb=$(ls -t dist/aura-desktop_*.deb | head -n 1)
contents=$(dpkg-deb -c "$deb" | awk '{print $6}')
for path in ./usr/bin/aura-power ./usr/share/polkit-1/actions/org.aura.power.policy; do
	if ! grep -qxF "$path" <<<"$contents"; then
		echo "the package $deb has no $path" >&2
		exit 1
	fi
done
test -x bin/aura-power
test -f packaging/org.aura.power.policy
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
mkdir -p dist/scenarios/without-helper dist/scenarios/without-policy
podman=(podman --events-backend=none)
"${podman[@]}" build -q -t localhost/aura-scenarios -f test/Containerfile test >/dev/null
# The scenarios play battery, network and radio switch with these: they write into them as the kernel would.
# The backlight and the platform profile are fake devices too, so features needing /sys/firmware stay off the host.
mkdir -p "$work/power" "$work/net" "$work/rfkill" "$work/backlight" "$work/firmware"
# Programs for administrators, such as wpa_cli, are in a folder that is not in the PATH of a user.
mkdir -p "$work/sbin"
: >"$work/switch"
scenarios=("${podman[@]}" run --rm --init --network=none --userns=keep-id --security-opt unmask=ALL
	-e AURA_SCENARIOS=1 -e AURA_OUT=/out -e PATH=/aura:/usr/bin:/bin
	-v "$PWD/bin:/aura:ro" -v "$work/scenarios:/scenarios:ro"
	-v "$work/power:/sys/class/power_supply" -v "$work/net:/sys/class/net"
	-v "$work/rfkill:/sys/class/rfkill" -v "$work/switch:/dev/rfkill" -v "$work/sbin:/usr/local/sbin"
	-v "$work/backlight:/sys/class/backlight" -v "$work/firmware:/sys/firmware")
helper=(-v "$PWD/bin/aura-power:/usr/bin/aura-power:ro")
policy=(-v "$PWD/packaging/org.aura.power.policy:/usr/share/polkit-1/actions/org.aura.power.policy:ro")
"${scenarios[@]}" -v "$PWD/dist/scenarios:/out" "${helper[@]}" "${policy[@]}" \
	localhost/aura-scenarios /scenarios -test.v "$@"
# The helper is also tested when the installed helper or the installed policy is missing.
"${scenarios[@]}" -v "$PWD/dist/scenarios/without-helper:/out" "${policy[@]}" \
	localhost/aura-scenarios /scenarios -test.v -test.run '^TestPowerProfileHelper$'
"${scenarios[@]}" -v "$PWD/dist/scenarios/without-policy:/out" "${helper[@]}" \
	localhost/aura-scenarios /scenarios -test.v -test.run '^TestPowerProfileHelper$'
