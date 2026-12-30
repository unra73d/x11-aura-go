// Package status keeps the few facts about the computer that other parts of Aura need in Go.
// The widgets in Lua do not use it.
package status

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// PowerSupply is where the kernel tells about the batteries.
const PowerSupply = "/sys/class/power_supply"

// Battery adds up the batteries of the computer; those of mice and the like do not count. It is plugged in when
// none of them is discharging and one says that it charges or is full.
func Battery(dir string) (pct int, plugged, discharging, ok bool) {
	dirs, _ := filepath.Glob(filepath.Join(dir, "BAT*"))
	sum, n := 0, 0
	for _, d := range dirs {
		b, err := os.ReadFile(filepath.Join(d, "capacity"))
		if err != nil {
			continue
		}
		c, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil {
			continue
		}
		st, _ := os.ReadFile(filepath.Join(d, "status"))
		switch strings.TrimSpace(string(st)) {
		case "Discharging":
			discharging = true
		case "Charging", "Full", "Not charging":
			plugged = true
		}
		sum, n = sum+min(c, 100), n+1
	}
	if n == 0 {
		return 0, false, false, false
	}
	return sum / n, plugged && !discharging, discharging, true
}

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
	if _, err := exec.LookPath("nmcli"); err == nil {
		c := exec.Command("nmcli", "-t", "-f", "RUNNING", "general")
		c.Env = append(os.Environ(), "LC_ALL=C")
		if out, err := c.Output(); err == nil && strings.TrimSpace(string(out)) == "running" {
			c = exec.Command("nmcli", "-t", "-f", "IN-USE,SSID", "device", "wifi", "list", "ifname", iface, "--rescan", "no")
			c.Env = append(os.Environ(), "LC_ALL=C")
			if out, err := c.Output(); err == nil {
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
		c := exec.Command("wpa_cli", "-i", iface, "status")
		if out, err := c.Output(); err == nil {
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
