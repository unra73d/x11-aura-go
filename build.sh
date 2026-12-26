#!/bin/bash
# Builds the desktop. It needs only Go.
#
#   ./build.sh          the programs, into bin/
#   ./build.sh deb      also a package for Debian and Ubuntu, into dist/
set -euo pipefail
cd "$(dirname "$(readlink -f "$0")")"
VERSION=0.1.0

mkdir -p bin
for p in cmd/*/; do
	CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o bin/ "./$p"
done
[ "${1:-}" = deb ] || exit 0

arch="$(dpkg --print-architecture)"
root="$(mktemp -d)"
trap 'rm -rf "$root"' EXIT
chmod 755 "$root"
install -Dm755 -t "$root/usr/bin" bin/aura-*
install -Dm644 packaging/aura.desktop "$root/usr/share/xsessions/aura.desktop"
install -Dm644 packaging/aura-settings.desktop "$root/usr/share/applications/aura-settings.desktop"
mkdir "$root/DEBIAN"
cat >"$root/DEBIAN/control" <<C
Package: aura-desktop
Version: $VERSION
Architecture: $arch
Maintainer: unra73d <unra73d@users.noreply.github.com>
Section: x11
Priority: optional
Installed-Size: $(du -sk "$root/usr" | cut -f1)
Depends: openbox | x-window-manager, dbus-user-session | dbus
Recommends: xcompmgr | picom, x11-xkb-utils, fonts-noto-core | fonts-dejavu-core, pipewire-bin, wireplumber
Suggests: i3lock | xsecurelock, network-manager
Homepage: https://github.com/unra73d/x11-aura-go
Description: small X11 desktop written in Go
 A session, a dock with a tray, notifications, a launcher, a glow that follows
 the sound, and settings. The programs are static and use no toolkit. The window
 manager and the compositor are the ones that you like.
C
mkdir -p dist
dpkg-deb --root-owner-group --build "$root" "dist/aura-desktop_${VERSION}_$arch.deb"
