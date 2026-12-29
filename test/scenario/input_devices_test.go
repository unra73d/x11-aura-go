package scenario

import (
	"math"
	"regexp"
	"slices"
	"testing"

	"github.com/unra73d/x11-aura-go/test/desk"
)

// spec: input-devices/settings
func TestInputDevices(t *testing.T) {
	d := newDesktop(t)
	m := d.mouse()
	m.give("libinput Accel Speed", float32(-0.5))
	m.give("libinput Natural Scrolling Enabled", false)
	// Left Handed is left out, like a device whose driver does not have it.

	step := func(name string, f func(t *testing.T)) {
		t.Run(name, func(t *testing.T) {
			d.T = t
			f(t)
		})
	}

	step("what the user never set stays as the driver has it", func(t *testing.T) {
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
				t.Errorf("the speed became %v, not %v", m.has("libinput Accel Speed"), c.want)
			}
			if !isBool(m.has("libinput Natural Scrolling Enabled"), c.natural) {
				t.Errorf("natural scrolling became %v, not %v", m.has("libinput Natural Scrolling Enabled"), c.natural)
			}
			if v := m.has("libinput Left Handed Enabled"); v != nil {
				t.Errorf("a property that was not there became %v", v)
			}
		}
		d.setConfig("session", "mouse_speed", "")
	})

	step("the window offers only what the devices that are there can do", func(t *testing.T) {
		if got, want := ids(d.settings("session.mouse")), []string{"session.mouse_natural_scroll", "session.mouse_speed"}; !slices.Equal(got, want) {
			t.Errorf("the mouse offers %v, not %v", got, want)
		}
		if got := ids(d.settings("session.touchpad")); len(got) != 0 {
			t.Errorf("there is no touchpad, but it offers %v", got)
		}

		m.give("libinput Left Handed Enabled", false)
		d.start()
		if got, want := ids(d.settings("session.mouse")), []string{"session.mouse_left_handed", "session.mouse_natural_scroll", "session.mouse_speed"}; !slices.Equal(got, want) {
			t.Errorf("with left handed the mouse offers %v, not %v", got, want)
		}
	})

	step("a change in the settings window works at once, and is still there after the next login", func(t *testing.T) {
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
			if err := desk.Until("the speed changes at once", func() bool {
				return isFloat(m.has("libinput Accel Speed"), 0.25)
			}); err != nil {
				return err
			}
			d.Key("Down")
			d.Key("Right")
			if err := desk.Until("natural scrolling changes at once", func() bool {
				return isBool(m.has("libinput Natural Scrolling Enabled"), true)
			}); err != nil {
				return err
			}
			d.Key("Down")
			d.Key("Right")
			if err := desk.Until("left handed changes at once", func() bool {
				return isBool(m.has("libinput Left Handed Enabled"), true)
			}); err != nil {
				return err
			}
			return desk.Until("the new values are in the file", func() bool {
				return hasConfig(d.config("session"), "mouse_speed", "25") &&
					hasConfig(d.config("session"), "mouse_natural_scroll", "true") &&
					hasConfig(d.config("session"), "mouse_left_handed", "true")
			})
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
	})

	step("a device that is plugged in later gets the same settings", func(t *testing.T) {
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
	})

	step("a wrong value in the config file is ignored, and the other settings still work", func(t *testing.T) {
		d.setConfig("session", "mouse_speed", "20")
		d.setConfig("session", "mouse_natural_scroll", "false")
		d.setConfig("session", "mouse_left_handed", "false")
		d.start()
		d.until("the settings before it are on the device", func() bool {
			return isFloat(m.has("libinput Accel Speed"), 0.2) &&
				isBool(m.has("libinput Natural Scrolling Enabled"), false) &&
				isBool(m.has("libinput Left Handed Enabled"), false)
		})

		m.give("libinput Accel Speed", float32(-0.5))
		d.setConfig("session", "mouse_speed", "fast")
		d.setConfig("session", "mouse_natural_scroll", "true")
		d.setConfig("session", "mouse_left_handed", "true")
		d.until("the other settings still work", func() bool {
			return isBool(m.has("libinput Natural Scrolling Enabled"), true) &&
				isBool(m.has("libinput Left Handed Enabled"), true)
		})
		if v := m.has("libinput Accel Speed"); !isFloat(v, -0.5) {
			t.Errorf("a wrong speed changed it to %v", v)
		}

		d.setConfig("session", "mouse_speed", "150")
		d.setConfig("session", "mouse_natural_scroll", "true")
		d.setConfig("session", "mouse_left_handed", "false")
		d.until("the next valid setting works", func() bool {
			return isBool(m.has("libinput Left Handed Enabled"), false)
		})
		if v := m.has("libinput Accel Speed"); !isFloat(v, -0.5) {
			t.Errorf("a speed out of range changed it to %v", v)
		}
	})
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
