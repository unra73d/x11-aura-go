// Package sky draws the wallpaper "aura": polar lights among stars. The picture comes from the hardware and
// the name of the user, so everybody has another one, and it is always the same.
package sky

import (
	"crypto/sha256"
	"os"
	"os/user"
	"path/filepath"
	"strings"
)

type Seed [32]byte

// Own is the seed of this user on this computer. It is a hash, so the picture tells nothing about either.
func Own() Seed {
	name := os.Getenv("USER")
	if u, err := user.Current(); err == nil {
		name = u.Username
	}
	return seedOf("/", name)
}

// seedOf reads what stays the same when the system is installed again.
func seedOf(root, name string) Seed {
	parts := []string{"aura sky 1", name}
	for _, f := range []string{"sys_vendor", "product_name", "board_vendor", "board_name"} {
		parts = append(parts, text(root, "sys/class/dmi/id", f))
	}
	for l := range strings.Lines(text(root, "proc/cpuinfo")) {
		if k, v, ok := strings.Cut(l, ":"); ok && strings.TrimSpace(k) == "model name" {
			parts = append(parts, strings.TrimSpace(v))
			break
		}
	}
	parts = append(parts, unique(root))
	return sha256.Sum256([]byte(strings.Join(parts, "\x00")))
}

func text(root string, path ...string) string {
	b, _ := os.ReadFile(filepath.Join(append([]string{root}, path...)...))
	return strings.TrimSpace(string(b))
}

// unique is a number that no other computer has. Only root may read the serial number of the board, but the
// address of its network card is as good.
func unique(root string) string {
	cards, _ := filepath.Glob(filepath.Join(root, "sys/class/net/*")) // in the order of their names
	for _, c := range cards {
		device, err := filepath.EvalSymlinks(filepath.Join(c, "device"))
		if err != nil || strings.Contains(device, "/usb") { // not real, or it can be pulled out
			continue
		}
		if _, err := os.Stat(filepath.Join(c, "wireless")); err == nil { // its address may be made up
			continue
		}
		if a := text(c, "address"); a != "" && text(c, "addr_assign_type") == "0" {
			return a
		}
	}
	for _, pattern := range []string{"nvme*/device/serial", "mmcblk*/device/serial", "sd*/device/wwid"} {
		disks, _ := filepath.Glob(filepath.Join(root, "sys/block", pattern))
		for _, d := range disks {
			device, _ := filepath.EvalSymlinks(filepath.Dir(d))
			if s := text(d); s != "" && !strings.Contains(device, "/usb") {
				return s
			}
		}
	}
	return text(root, "etc/machine-id")
}
