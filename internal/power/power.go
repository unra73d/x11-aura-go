// Package power is the one place in Go that asks the power system of the computer: the source and
// the batteries, the brightness of the screen and the performance profile.
package power

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const powerSupply = "/sys/class/power_supply"

// Source is where the computer runs: on the battery or on the mains.
type Source int

const (
	BatterySource Source = iota
	MainsSource
)

// CurrentSource reports whether the computer runs on the battery or on the mains: the battery
// when there is at least one supply with an online file and all of them read 0, the mains when
// any reads another value or there is no online file.
func CurrentSource() Source {
	list, _ := filepath.Glob(filepath.Join(powerSupply, "*", "online"))
	for _, p := range list {
		if b, err := os.ReadFile(p); err == nil && strings.TrimSpace(string(b)) != "0" {
			return MainsSource
		}
	}
	if len(list) > 0 {
		return BatterySource
	}
	return MainsSource
}

// OnBattery reports whether the computer runs on the battery.
func OnBattery() bool { return CurrentSource() == BatterySource }

// Battery is one battery of the computer.
type Battery struct {
	Percent     int
	State       string
	Plugged     bool
	Discharging bool
}

// Batteries lists the batteries of the computer; those of mice and the like do not count, only
// BAT* folders with a capacity. Charging, Full and Not charging count as plugged, Discharging as discharging.
func Batteries() []Battery {
	dirs, _ := filepath.Glob(filepath.Join(powerSupply, "BAT*"))
	var list []Battery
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
		state := strings.TrimSpace(string(st))
		battery := Battery{Percent: c, State: state}
		switch state {
		case "Discharging":
			battery.Discharging = true
		case "Charging", "Full", "Not charging":
			battery.Plugged = true
		}
		list = append(list, battery)
	}
	return list
}

// BatteryStatus adds up the batteries of the computer. It is plugged in when none of them is
// discharging and one says that it charges or is full. A machine without a battery reports no battery.
func BatteryStatus() (pct int, plugged, discharging, ok bool) {
	list := Batteries()
	if len(list) == 0 {
		return 0, false, false, false
	}
	sum := 0
	for _, b := range list {
		sum += min(b.Percent, 100)
		plugged = plugged || b.Plugged
		discharging = discharging || b.Discharging
	}
	return sum / len(list), plugged && !discharging, discharging, true
}
