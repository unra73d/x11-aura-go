#!/bin/sh
# Runs as root inside of a container that distros.sh has made: installs Aura, starts it on an invisible screen
# and lets smoke use it. /in has the package, its files and smoke. Pictures and logs go to /out.
. /etc/os-release
echo "SYSTEM $PRETTY_NAME"
quiet() { "$@" >/tmp/said 2>&1 || { echo "FAIL $1 $2 $3"; tail -5 /tmp/said; return 1; }; }
if command -v apt-get >/dev/null; then
	export DEBIAN_FRONTEND=noninteractive
	quiet apt-get update
	size() { dpkg-query -W -f='${Installed-Size}\n' | awk '{ n++; s += $1 } END { print n, int(s / 1024) }'; }
	had=$(size)
	if [ "${MINIMAL:-}" ]; then # the command in the README
		polkit=polkitd
		[ "$VERSION_ID" != 22.04 ] || polkit=policykit-1
		quiet apt-get install -y --no-install-recommends /in/aura.deb xcompmgr xserver-xorg-core \
			xserver-xorg-input-libinput libgl1-mesa-dri x11-xkb-utils lightdm libpam-systemd \
			pipewire pipewire-bin pipewire-pulse wireplumber pulseaudio-utils i3lock $polkit udisks2 \
			shared-mime-info fonts-dejavu-core || exit 1
	else
		quiet apt-get install -y /in/aura.deb || exit 1
	fi
	echo "$had $(size)" | awk '{ print "PULLED", $3 - $1, "packages,", $4 - $2, "MB" }'
	for p in xserver-xorg-core lightdm pipewire-pulse; do dpkg-query -W -f='${db:Status-Abbrev}' $p 2>/dev/null | grep -q ii || echo "WITHOUT $p"; done
	quiet apt-get install -y xvfb procps
elif command -v dnf >/dev/null; then
	quiet dnf install -y xorg-x11-server-Xvfb dbus-daemon util-linux procps-ng xcompmgr dejavu-sans-fonts \
		pipewire pipewire-utils wireplumber pipewire-pulseaudio pulseaudio-utils
elif command -v pacman >/dev/null; then
	quiet pacman -Syu --noconfirm --needed xorg-server-xvfb dbus util-linux procps-ng xcompmgr ttf-dejavu \
		pipewire wireplumber pipewire-pulse pipewire-audio libpulse
elif command -v zypper >/dev/null; then
	quiet zypper -n install xorg-x11-server-Xvfb dbus-1-daemon util-linux procps xcompmgr dejavu-fonts \
		pipewire pipewire-tools wireplumber pipewire-pulseaudio pulseaudio-utils
fi
# There is no package for the others yet, so only its files are tried there.
command -v aura-session >/dev/null || cp -a /in/root/usr/. /usr/
command -v aura-session >/dev/null || { echo "FAIL aura is not installed"; exit 1; }

id tester >/dev/null 2>&1 || useradd -m tester
id=$(id -u tester)
mkdir -p "/run/user/$id" /tmp/.X11-unix
chmod 1777 /tmp/.X11-unix
chown tester "/run/user/$id" /out
chmod 700 "/run/user/$id"
cat >/tmp/session.sh <<'S'
cd
export DISPLAY=:5 LANG=C.UTF-8
Xvfb :5 -screen 0 1280x800x24 >/tmp/xvfb.log 2>&1 &
sleep 2
dbus-run-session -- sh -c '
if command -v pipewire-pulse && command -v pactl; then
	pipewire & sleep 1; wireplumber & pipewire-pulse & sleep 2
	pactl load-module module-null-sink sink_name=test && pactl set-default-sink test
fi >/dev/null 2>&1
aura-session & sleep 6; timeout 240 /in/smoke -yes -out /out' 2>/tmp/session.log
Xvfb :6 -screen 0 1280x800x24 >/dev/null 2>&1 &
sleep 1
AURA_TEST_DISPLAY=:6 AURA_WM=$(command -v aura-wm) /in/wm.test -test.v -test.run Screen >/out/wm.log 2>&1
sed -n "s/^ *--- PASS: TestScreen\/\([^ ]*\).*/ok windows: \1/p; s/^ *--- FAIL: TestScreen\/\([^ ]*\).*/FAIL windows: \1/p; s/^panic/FAIL &/p" /out/wm.log
echo "PROCESSES $(ps -C aura,aura-session,aura-wm,xcompmgr -o comm= | sort | uniq -c | tr -s ' \n' ' ')"
grep -iE 'panic|goroutine|SIGSEGV|not found|error' /tmp/session.log | sort | uniq -c | sort -rn | head -8 | sed 's/^ */LOG /'
S
env -i PATH="$PATH" HOME=/home/tester USER=tester XDG_RUNTIME_DIR="/run/user/$id" \
	setpriv --reuid "$id" --regid "$(id -g tester)" --clear-groups sh /tmp/session.sh
cp /tmp/session.log /out/session.log 2>/dev/null
# The real LightDM, on an X server without a screen.
if command -v lightdm >/dev/null; then
	echo tester:test-pass-1 | chpasswd
	! id ubuntu >/dev/null 2>&1 || userdel ubuntu # it would be the first one in the list
	cat >/tmp/x.sh <<'X'
#!/bin/sh
display=$1
while [ $# -gt 0 ] && [ "$1" != -auth ]; do shift; done
exec Xvfb "$display" -screen 0 1280x800x24 -noreset -auth "$2"
X
	chmod 755 /tmp/x.sh
	mkdir -p /run/dbus /etc/lightdm/lightdm.conf.d
	pgrep -x dbus-daemon >/dev/null || dbus-daemon --system --fork 2>/dev/null
	printf '[LightDM]\nlogind-check-graphical=false\n[Seat:*]\nxserver-command=/tmp/x.sh\ngreeter-hide-users=false\n' >/etc/lightdm/lightdm.conf.d/99-test.conf
	# LightDM ends with its login window, and systemd starts it again. Here a loop does that.
	(while [ ! -e /tmp/enough ]; do lightdm --debug; sleep 1; done) >/tmp/lightdm.out 2>&1 &
	greeter() { # waits for another one than $1
		for _ in $(seq 40); do
			now=$(pgrep -u lightdm -f '^/usr/bin/aura-greeter' | head -1)
			[ -z "$now" ] || [ "$now" = "$1" ] || { echo "$now"; return; }
			sleep .5
		done
	}
	first=$(greeter)
	sleep 1
	[ -z "$first" ] || kill -9 "$first"
	again=$(greeter "$first")
	sleep 2
	if [ -n "$again" ] && [ "$again" != "$first" ]; then echo "ok   login window after a fall"; else echo "FAIL login window after a fall: $first $again"; fi
	export XAUTHORITY=/var/run/lightdm/root/:0
	DISPLAY=:0 timeout 60 /in/smoke -yes -login test-pass-1 -out /out
	echo "LOGIN $(ps -u tester -o comm= | sort | uniq -c | tr -s ' \n' ' ')"
	mkdir -p /out/lightdm && cp /var/log/lightdm/*.log /tmp/lightdm.out /out/lightdm/ 2>/dev/null && chmod -R a+rX /out/lightdm
	touch /tmp/enough
	pkill -x lightdm
fi
for p in /usr/lib/aura/listen/aura-listen /usr/lib/aura/frieren/liltts/liltts; do
	[ ! -f $p ] || ldd $p 2>&1 | grep -iE 'not found' | sed "s|^[[:space:]]*|MISSING for ${p##*/}: |" | head -3
done
