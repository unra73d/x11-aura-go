package power

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/godbus/dbus/v5"
)

const (
	backlightRoot = "/sys/class/backlight"
	loginName     = "org.freedesktop.login1"
)

func readNumber(path string) (int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(b)))
}

// brighterBy is the next step of a backlight. The steps are smaller in the dark, where the eye sees more.
func brighterBy(now, top, dir int) int {
	step := max(1, top/20)
	if now < top/10 || now == top/10 && dir < 0 {
		step = max(1, top/100)
	}
	return max(max(1, top/100), min(top, now+dir*step)) // never quite dark
}

// Brightness reads the backlight, in percent.
func Brightness() (int, error) {
	_, now, top, err := backlight()
	if err != nil {
		return 0, err
	}
	return (now*100 + top/2) / top, nil
}

// SetBrightness sets the backlight to a percentage and returns the resulting percentage. It never
// turns the screen quite dark.
func SetBrightness(percent int) (int, error) {
	return changeBrightness(func(_, top int) int { return (percent*top + 50) / 100 })
}

// StepBrightness changes the backlight by one step, up for a positive dir and down for a negative
// one, and returns the new percentage. It never turns the screen quite dark.
func StepBrightness(dir int) (int, error) {
	return changeBrightness(func(now, top int) int { return brighterBy(now, top, dir) })
}

func backlight() (dir string, now, top int, err error) {
	dirs, _ := filepath.Glob(filepath.Join(backlightRoot, "*"))
	if len(dirs) == 0 {
		return "", 0, 0, fmt.Errorf("this screen has no backlight")
	}
	if now, err = readNumber(filepath.Join(dirs[0], "brightness")); err != nil {
		return "", 0, 0, err
	}
	if top, err = readNumber(filepath.Join(dirs[0], "max_brightness")); err != nil || top < 1 {
		return "", 0, 0, fmt.Errorf("max_brightness: %v", err)
	}
	return dirs[0], now, top, nil
}

// changeBrightness asks login1 to set the backlight, and writes the sysfs brightness file directly
// when the system bus or login1 is unavailable. It never sets the backlight to 0.
func changeBrightness(to func(now, top int) int) (int, error) {
	dir, now, top, err := backlight()
	if err != nil {
		return 0, err
	}
	next := max(max(1, top/100), min(top, to(now, top)))
	if loginErr := viaLogin1(filepath.Base(dir), next); loginErr != nil {
		if err := os.WriteFile(filepath.Join(dir, "brightness"), []byte(strconv.Itoa(next)), 0o644); err != nil {
			return 0, errors.Join(loginErr, err)
		}
	}
	return (next*100 + top/2) / top, nil
}

func viaLogin1(name string, value int) error {
	bus, err := dbus.ConnectSystemBus()
	if err != nil {
		return err
	}
	defer bus.Close()
	// logind lets the user of the screen do it without root.
	return bus.Object(loginName, "/org/freedesktop/login1/session/auto").Call(
		"org.freedesktop.login1.Session.SetBrightness", 0, "backlight", name, uint32(value)).Err
}
