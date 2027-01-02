#!/bin/bash
# Builds Aura, checks spec/ and runs the scenarios on an invisible screen in a container. It needs Podman.
# Nothing of the own desktop is touched. Pictures and logs go to dist/scenarios.
#
#	test/run.sh [-long] [-test.run REGEX]
#
# Each scenario gets a container of its own, and several run at the same time: JOBS=N says how many. A scenario whose
# name ends with Long takes more than a minute. It runs only with -long, or when REGEX finds nothing else.
#
# With SCENARIOS=FILE it runs these built scenarios, for who must not see how they are written.
set -euo pipefail
[ -z "${SCENARIOS:-}" ] || SCENARIOS=$(realpath "$SCENARIOS")
cd "$(dirname "$(readlink -f "$0")")/.."
export GOEXPERIMENT=simd
long= regex=.
while [ $# -gt 0 ]; do
	case $1 in
	-long) long=1 ;;
	-test.run) regex=${2:?-test.run needs a REGEX} && shift ;;
	-test.run=*) regex=${1#*=} ;;
	*) echo "usage: test/run.sh [-long] [-test.run REGEX]" >&2 && exit 2 ;;
	esac
	shift
done
jobs=${JOBS:-$(($(nproc) / 2))}
[ "$jobs" -ge 1 ] || jobs=1
[ -n "${JOBS:-}" ] || [ "$jobs" -le 8 ] || jobs=8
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
# box OUT NAME FLAGS... runs the scenarios that FLAGS name in a container of their own. Its log is $work/NAME.log.
box() {
	local out=$PWD/dist/scenarios$1 name=$2 w=$work/$2 mounts=()
	shift 2
	# The scenarios play battery, network and radio switch with these: they write into them as the kernel would.
	# The backlight and the platform profile are fake devices too, so features needing /sys/firmware stay off the host.
	# Programs for administrators, such as wpa_cli, are in a folder that is not in the PATH of a user.
	mkdir -p "$w"/{power,net,rfkill,backlight,firmware,sbin}
	: >"$w/switch"
	[ "$name" = without-helper ] || mounts+=(-v "$PWD/bin/aura-power:/usr/bin/aura-power:ro")
	[ "$name" = without-policy ] || mounts+=(-v "$PWD/packaging/org.aura.power.policy:/usr/share/polkit-1/actions/org.aura.power.policy:ro")
	"${podman[@]}" run --rm --init --network=none --userns=keep-id --security-opt unmask=ALL \
		-e AURA_SCENARIOS=1 -e AURA_OUT=/out -e PATH=/aura:/usr/bin:/bin \
		-v "$PWD/bin:/aura:ro" -v "$work/scenarios:/scenarios:ro" -v "$out:/out" \
		-v "$w/power:/sys/class/power_supply" -v "$w/net:/sys/class/net" \
		-v "$w/rfkill:/sys/class/rfkill" -v "$w/switch:/dev/rfkill" -v "$w/sbin:/usr/local/sbin" \
		-v "$w/backlight:/sys/class/backlight" -v "$w/firmware:/sys/firmware" \
		"${mounts[@]}" localhost/aura-scenarios /scenarios "$@" >"$work/$name.log" 2>&1
}
# play is box for one scenario: it prints the log in one piece when the scenario has ended, and notes a failure.
play() {
	local bad=
	box "$@" || bad=1
	# A scenario that never ran would look like a good one.
	grep -q '^--- ' "$work/$2.log" || bad=1
	[ -z "$bad" ] || echo "$2" >>"$work/failed"
	flock "$work/print" cat "$work/$2.log"
}
# A name has no slash: what stands after it chooses the parts of a scenario.
part=
[[ $regex != */* ]] || part=/${regex#*/}
box "" list -test.list "${regex%%/*}" || { cat "$work/list.log" >&2 && exit 1; }
mapfile -t found < <(grep '^Test' "$work/list.log" || true)
[ ${#found[@]} -gt 0 ] || { echo "no scenario has the name $regex" >&2 && exit 1; }
slow=() names=()
for name in "${found[@]}"; do
	if [[ $name == *Long ]]; then slow+=("$name"); else names+=("$name"); fi
done
if [ -n "$long" ] || [ ${#names[@]} -eq 0 ]; then
	names=("${slow[@]}" "${names[@]}") slow=()
fi
# turn waits until one more can run.
turn() {
	while [ "$(jobs -rp | wc -l)" -ge "$jobs" ]; do wait -n || true; done
}
trap 'kill $(jobs -p) 2>/dev/null || true; wait; rm -rf "$work"' EXIT
for name in "${names[@]}"; do
	turn
	play "" "$name" -test.v -test.run "^$name\$$part" &
	# The helper is also tested when the installed helper or the installed policy is missing.
	if [ "$name" = TestPowerProfileHelper ]; then
		for missing in without-helper without-policy; do
			turn
			play "/$missing" "$missing" -test.v -test.run "^$name\$$part" &
		done
	fi
done
wait
[ ${#slow[@]} -eq 0 ] || echo "not run without -long: ${slow[*]}"
if [ -e "$work/failed" ]; then
	echo "FAIL: $(sort "$work/failed" | tr '\n' ' ')"
	exit 1
fi
echo "all ${#names[@]} scenarios pass"
