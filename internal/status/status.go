// Package status keeps the few facts about the computer that other parts of Aura need in Go.
// The widgets in Lua do not use it.
package status

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

const commandWait = 5 * time.Second

func wifiIface() string {
	dirs, _ := filepath.Glob("/sys/class/net/*/phy80211")
	if len(dirs) == 0 {
		return ""
	}
	return filepath.Base(filepath.Dir(dirs[0]))
}

func readTrim(p string) string {
	b, _ := os.ReadFile(p)
	return strings.TrimSpace(string(b))
}

func nmFields(line string) []string {
	f := []string{""}
	for i := 0; i < len(line); i++ {
		switch {
		case line[i] == '\\' && i+1 < len(line):
			i++
			f[len(f)-1] += line[i : i+1]
		case line[i] == ':':
			f = append(f, "")
		default:
			f[len(f)-1] += line[i : i+1]
		}
	}
	return f
}

// WifiName is the network that the computer is on, or "".
func WifiName() string {
	iface := wifiIface()
	if iface == "" {
		return ""
	}
	run := func(name string, args ...string) ([]byte, error) {
		ctx, cancel := context.WithTimeout(context.Background(), commandWait)
		defer cancel()
		c := exec.CommandContext(ctx, name, args...)
		c.Env = append(os.Environ(), "LC_ALL=C")
		return c.Output()
	}
	if _, err := exec.LookPath("nmcli"); err == nil {
		if out, err := run("nmcli", "-t", "-f", "RUNNING", "general"); err == nil && strings.TrimSpace(string(out)) == "running" {
			if out, err := run("nmcli", "-t", "-f", "IN-USE,SSID", "device", "wifi", "list", "ifname", iface, "--rescan", "no"); err == nil {
				for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
					f := nmFields(l)
					if len(f) >= 2 && f[0] == "*" {
						return f[1]
					}
				}
			}
			return ""
		}
	}
	if _, err := exec.LookPath("wpa_cli"); err == nil {
		if out, err := run("wpa_cli", "-i", iface, "status"); err == nil {
			for _, l := range strings.Split(string(out), "\n") {
				if s, ok := strings.CutPrefix(l, "ssid="); ok {
					return s
				}
			}
		}
	}
	_ = readTrim // kept for the same minimal file reads as the rest of the desktop
	return ""
}
