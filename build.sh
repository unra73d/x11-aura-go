#!/bin/bash
# Builds the desktop. It needs only Go. Dictation and the voice also need gcc and the headers and
# libraries that ./setup.sh listen frieren downloads; without them they are left out of the package.
#
#   ./build.sh          the programs, into bin/
#   ./build.sh deb      also a package for Debian and Ubuntu, into dist/
#
# GOAMD64=v3 ./build.sh deb makes a package only for processors with AVX2, and adds +v3 to its version.
set -euo pipefail
umask 022 # or the package may have folders and files that only root can use
cd "$(dirname "$(readlink -f "$0")")"
VERSION=0.25.0
case "${GOAMD64:-v1}" in v1) ;; *) VERSION+="+$GOAMD64" ;; esac

# With this, drawing and sound are quicker on processors with AVX2. Others use the plain code.
export GOEXPERIMENT=simd

mkdir -p bin
rm -f bin/aura-session # it was a link to aura
CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o bin/ ./cmd/aura ./cmd/aura-session ./cmd/aura-power
for p in auth dock notify run switch clip glow shot menu settings files view get key notes calc wm greeter ring mcp; do
	ln -sfn aura "bin/aura-$p"
done
[ "${1:-}" = deb ] || exit 0

arch="$(dpkg --print-architecture)"
root="$(mktemp -d)"
trap 'rm -rf "$root"' EXIT
chmod 755 "$root"
install -Dm755 -t "$root/usr/bin" bin/aura bin/aura-power
cp -P bin/aura-* "$root/usr/bin/"
if [ -e listen/lib/libonnxruntime.so ] && [ -e frieren/liltts/lib/libonnxruntime.so ]; then
	lib="$root/usr/lib/aura"
	mkdir -p "$lib/listen" "$lib/frieren/liltts"
	(cd listen && go build -trimpath -ldflags='-s -w' -o "$lib/listen/aura-listen" .)
	(cd frieren/liltts && go build -trimpath -ldflags='-s -w' -o "$lib/frieren/liltts/liltts" .)
	install -m755 frieren/aura-frieren "$lib/frieren/"
	install -m644 frieren/liltts/{NOTICE,LICENSE.code,LICENSE.model} "$lib/frieren/liltts/"
	ln -s ../lib/aura/frieren/aura-frieren "$root/usr/bin/aura-frieren"
else
	echo "Dictation and the voice are left out: run ./setup.sh listen frieren first." >&2
fi
install -Dm644 packaging/copyright "$root/usr/share/doc/aura-desktop/copyright"
install -Dm644 -t "$root/usr/share/doc/aura-desktop/licenses" licenses/*.txt
install -m644 internal/key/LICENSE "$root/usr/share/doc/aura-desktop/licenses/linux-id.txt"
[ ! -d "$root/usr/lib/aura" ] || install -m644 frieren/liltts/include/LICENSE.onnxruntime "$root/usr/share/doc/aura-desktop/licenses/onnxruntime.txt"
[ ! -d "$root/usr/lib/aura" ] || install -m644 frieren/liltts/lang/data/LICENSE "$root/usr/share/doc/aura-desktop/licenses/cmudict.txt"
install -Dm644 packaging/aura.desktop "$root/usr/share/xsessions/aura.desktop"
install -Dm644 packaging/aura-greeter.desktop "$root/usr/share/xgreeters/aura-greeter.desktop"
install -Dm644 packaging/lightdm.conf "$root/usr/share/lightdm/lightdm.conf.d/00-aura-greeter.conf"
install -Dm644 packaging/aura-settings.desktop "$root/usr/share/applications/aura-settings.desktop"
install -Dm644 -t "$root/usr/share/applications" packaging/aura-files.desktop packaging/aura-{view,notes,calc}.desktop packaging/aura-mimeapps.list
install -Dm644 -t "$root/usr/share/icons/hicolor/scalable/apps" packaging/aura-{files,settings,view,notes,calc}{,-light}.svg
install -Dm644 packaging/org.aura.power.policy "$root/usr/share/polkit-1/actions/org.aura.power.policy"
install -Dm644 packaging/aura.portal "$root/usr/share/xdg-desktop-portal/portals/aura.portal"
install -Dm644 packaging/aura-portals.conf "$root/usr/share/xdg-desktop-portal/aura-portals.conf"
mkdir "$root/DEBIAN"
install -m755 packaging/{postinst,prerm} "$root/DEBIAN/"
cat >"$root/DEBIAN/control" <<C
Package: aura-desktop
Version: $VERSION
Architecture: $arch
Maintainer: unra73d <unra73d@users.noreply.github.com>
Section: x11
Priority: optional
Installed-Size: $(du -sk "$root/usr" | cut -f1)
Depends: dbus-user-session | dbus, pkexec | policykit-1
Provides: lightdm-greeter
Recommends: xcompmgr | picom, x11-xkb-utils, fonts-dejavu-core | fonts-noto-core, pipewire-bin, wireplumber,
 pipewire-pulse | pulseaudio, pulseaudio-utils, xserver-xorg | xserver, lightdm | x-display-manager, i3lock | xsecurelock,
 polkitd | policykit-1, udisks2, shared-mime-info
Suggests: openbox, fprintd, libpam-fprintd, network-manager, xdg-desktop-portal-gtk, adwaita-icon-theme
Homepage: https://github.com/unra73d/x11-aura-go
Description: small X11 desktop written in Go
 A session, a window manager, a login window for LightDM, a dock with a tray, notifications, a launcher, a file manager,
 a picture viewer, a notepad, a calculator, clipboard history, screenshots, a password dialog, settings, and a glow that
 follows the sound. It is one static program and uses no toolkit. The compositor
 is the one that you like.
C
mkdir -p dist
dpkg-deb --root-owner-group --build "$root" "dist/aura-desktop_${VERSION}_$arch.deb"
