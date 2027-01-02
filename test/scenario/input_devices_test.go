package scenario

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"testing"
	"time"
)

// spec: input-devices/settings
func TestInputDevices(t *testing.T) {
	d := start(t)
	m := d.mouse()
	m.give("libinput Accel Speed", float32(-0.5))
	m.give("libinput Natural Scrolling Enabled", false)
	// Left Handed is left out, like a device whose driver does not have it.

	d.step("What the user never set stays as the driver has it.")
	// Nothing is set first, then the user sets only the speed. Natural scrolling is left
	// out with the driver true and false, and left handed is always absent.
	for _, c := range []struct {
		speed   string
		natural bool
		want    float32
	}{{"", true, -0.5}, {"10", true, 0.1}, {"10", false, 0.1}} {
		m.give("libinput Accel Speed", float32(-0.5))
		m.give("libinput Natural Scrolling Enabled", c.natural)
		d.setConfig("session", "mouse_speed", c.speed)
		d.setConfig("session", "mouse_natural_scroll", "")
		d.setConfig("session", "mouse_left_handed", "")
		d.start()
		if !isFloat(m.has("libinput Accel Speed"), c.want) {
			d.fail(fmt.Sprint(c.want), fmt.Sprint(m.has("libinput Accel Speed")))
		}
		if !isBool(m.has("libinput Natural Scrolling Enabled"), c.natural) {
			d.fail(fmt.Sprint(c.natural), fmt.Sprint(m.has("libinput Natural Scrolling Enabled")))
		}
		if v := m.has("libinput Left Handed Enabled"); v != nil {
			d.fail("no left handed property", fmt.Sprint(v))
		}
	}
	d.setConfig("session", "mouse_speed", "")

	d.step("The window offers only what the devices that are there can do.")
	if got, want := ids(d.settings("session.mouse")), []string{"session.mouse_natural_scroll", "session.mouse_speed"}; !slices.Equal(got, want) {
		d.fail(fmt.Sprint(want), fmt.Sprint(got))
	}
	if got := ids(d.settings("session.touchpad")); len(got) != 0 {
		d.fail("no touchpad options", fmt.Sprint(got))
	}
	m.give("libinput Left Handed Enabled", false)
	d.start()
	if got, want := ids(d.settings("session.mouse")), []string{"session.mouse_left_handed", "session.mouse_natural_scroll", "session.mouse_speed"}; !slices.Equal(got, want) {
		d.fail(fmt.Sprint(want), fmt.Sprint(got))
	}

	d.step("A change in the settings window works at once, and is still there after the next login.")
	m.give("libinput Accel Speed", float32(0.2))
	m.give("libinput Natural Scrolling Enabled", false)
	m.give("libinput Left Handed Enabled", false)
	d.start()
	d.until("the driver's values are on the device", func() bool {
		return isFloat(m.has("libinput Accel Speed"), 0.2) &&
			isBool(m.has("libinput Natural Scrolling Enabled"), false) &&
			isBool(m.has("libinput Left Handed Enabled"), false)
	})
	d.must(d.With("aura-settings", []string{"-page", "Mouse and touchpad"}, func() error {
		d.Key("Right")
		d.until("the speed changes at once", func() bool {
			return isFloat(m.has("libinput Accel Speed"), 0.25)
		})
		d.Key("Down")
		d.Key("Right")
		d.until("natural scrolling changes at once", func() bool {
			return isBool(m.has("libinput Natural Scrolling Enabled"), true)
		})
		d.Key("Down")
		d.Key("Right")
		d.until("left handed changes at once", func() bool {
			return isBool(m.has("libinput Left Handed Enabled"), true)
		})
		d.until("the new values are in the file", func() bool {
			return hasConfig(d.config("session"), "mouse_speed", "25") &&
				hasConfig(d.config("session"), "mouse_natural_scroll", "true") &&
				hasConfig(d.config("session"), "mouse_left_handed", "true")
		})
		return nil
	}))
	m.give("libinput Accel Speed", float32(-0.5))
	m.give("libinput Natural Scrolling Enabled", false)
	m.give("libinput Left Handed Enabled", false)
	d.start()
	d.until("the settings come back after a login", func() bool {
		return isFloat(m.has("libinput Accel Speed"), 0.25) &&
			isBool(m.has("libinput Natural Scrolling Enabled"), true) &&
			isBool(m.has("libinput Left Handed Enabled"), true)
	})

	d.step("A device that is plugged in later gets the same settings.")
	d.start()
	m.give("libinput Accel Speed", float32(-0.5))
	m.give("libinput Natural Scrolling Enabled", false)
	m.give("libinput Left Handed Enabled", false)
	m.plug()
	d.until("the new device gets the settings", func() bool {
		return isFloat(m.has("libinput Accel Speed"), 0.25) &&
			isBool(m.has("libinput Natural Scrolling Enabled"), true) &&
			isBool(m.has("libinput Left Handed Enabled"), true)
	})

	d.step("A wrong value in the config file is ignored, and the other settings still work.")
	d.setConfig("session", "mouse_speed", "20")
	d.setConfig("session", "mouse_natural_scroll", "false")
	d.setConfig("session", "mouse_left_handed", "false")
	d.start()
	d.until("the settings before it are on the device", func() bool {
		return isFloat(m.has("libinput Accel Speed"), 0.2) &&
			isBool(m.has("libinput Natural Scrolling Enabled"), false) &&
			isBool(m.has("libinput Left Handed Enabled"), false)
	})
	// The session can still be busy with an earlier reload, which sets the speed once more.
	given := time.Now()
	m.give("libinput Accel Speed", float32(-0.5))
	d.until("the speed given by hand stays", func() bool {
		if !isFloat(m.has("libinput Accel Speed"), -0.5) {
			given = time.Now()
			m.give("libinput Accel Speed", float32(-0.5))
		}
		return time.Since(given) > 500*time.Millisecond
	})
	d.setConfig("session", "mouse_speed", "fast")
	d.setConfig("session", "mouse_natural_scroll", "true")
	d.setConfig("session", "mouse_left_handed", "true")
	d.until("the other settings still work", func() bool {
		return isBool(m.has("libinput Natural Scrolling Enabled"), true) &&
			isBool(m.has("libinput Left Handed Enabled"), true)
	})
	if v := m.has("libinput Accel Speed"); !isFloat(v, -0.5) {
		d.fail("the speed unchanged at -0.5", fmt.Sprint(v))
	}
	d.setConfig("session", "mouse_speed", "150")
	d.setConfig("session", "mouse_natural_scroll", "true")
	d.setConfig("session", "mouse_left_handed", "false")
	d.until("the next valid setting works", func() bool {
		return isBool(m.has("libinput Left Handed Enabled"), false)
	})
	if v := m.has("libinput Accel Speed"); !isFloat(v, -0.5) {
		d.fail("the speed out of range unchanged at -0.5", fmt.Sprint(v))
	}
}

// ids lists the option ids in a fixed order.
func ids(list []setting) []string {
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = s.ID
	}
	slices.Sort(out)
	return out
}

func isFloat(v any, want float32) bool {
	f, ok := v.(float32)
	return ok && math.Abs(float64(f-want)) < 0.001
}

func isBool(v any, want bool) bool {
	b, ok := v.(bool)
	return ok && b == want
}

// hasConfig tells whether a line of a config file has the key and value.
func hasConfig(text, key, value string) bool {
	return regexp.MustCompile(`(?m)^\s*` + regexp.QuoteMeta(key) + `\s*=\s*` + regexp.QuoteMeta(value) + `\s*$`).MatchString(text)
}
