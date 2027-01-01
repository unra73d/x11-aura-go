package settings

import (
	"math"
	"strconv"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// pointerBool is an 8-bit boolean property of one pointer, and its default if the driver has one.
type pointerBool struct {
	value      bool
	has        bool
	def        bool
	hasDefault bool
}

// pointerDevice is what the settings page knows about one mouse or touchpad.
type pointerDevice struct {
	touchpad        bool
	speed           float32
	hasSpeed        bool
	speedDefault    float32
	hasSpeedDefault bool
	props           map[string]pointerBool
}

// xPointers reads the pointers over XInput. Without an X connection it opens one of its own.
func xPointers(x *ui.X) ([]pointerDevice, error) {
	own := false
	if x == nil {
		var err error
		if x, err = ui.Open(); err != nil {
			return nil, err
		}
		own = true
	}
	if own {
		defer x.Close()
	}
	xi, err := ui.NewXInput(x)
	if err != nil {
		return nil, err
	}
	return readPointers(xi)
}

var pointerProperties = []string{ui.PropNaturalScrolling, ui.PropLeftHanded, ui.PropTapping, ui.PropDisableWhileTyping}

// readPointers reads the settings of every pointer, skipping what a device does not have.
func readPointers(xi *ui.XInput) ([]pointerDevice, error) {
	list, err := xi.Pointers()
	if err != nil {
		return nil, err
	}
	devices := make([]pointerDevice, 0, len(list))
	for _, p := range list {
		d := pointerDevice{touchpad: p.Touchpad, props: map[string]pointerBool{}}
		if v, ok, err := xi.Speed(p.ID); err == nil && ok {
			d.speed, d.hasSpeed = v, true
		}
		if v, ok, err := xi.SpeedDefault(p.ID); err == nil && ok {
			d.speedDefault, d.hasSpeedDefault = v, true
		}
		for _, property := range pointerProperties {
			var b pointerBool
			if v, ok, err := xi.Bool(p.ID, property); err == nil && ok {
				b.value, b.has = v, true
			}
			if v, ok, err := xi.Bool(p.ID, property+" Default"); err == nil && ok {
				b.def, b.hasDefault = v, true
			}
			if b.has || b.hasDefault {
				d.props[property] = b
			}
		}
		devices = append(devices, d)
	}
	return devices, nil
}

func speedPercent(f float32) string {
	x := float64(f) * 100
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return "0"
	}
	return strconv.Itoa(max(-100, min(100, int(math.Round(x)))))
}

func boolFileValue(v string) string {
	if v == "" {
		return ""
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return ""
	}
	return strconv.FormatBool(b)
}

func speedFileValue(v string) string {
	if v == "" {
		return ""
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < -100 || n > 100 {
		return ""
	}
	return strconv.Itoa(n)
}

func sessionValue(f *conf.File, key string) string {
	if f == nil {
		return ""
	}
	return f.Get(key, "")
}

func firstPointer(devices []pointerDevice, touchpad bool, has func(pointerDevice) bool) (pointerDevice, bool) {
	for _, d := range devices {
		if d.touchpad == touchpad && has(d) {
			return d, true
		}
	}
	return pointerDevice{}, false
}

func pointerSpeedOption(key, label, help string, devices []pointerDevice, touchpad bool, file *conf.File) (option, bool) {
	d, ok := firstPointer(devices, touchpad, func(d pointerDevice) bool { return d.hasSpeed })
	if !ok {
		return option{}, false
	}
	current := speedPercent(d.speed)
	def := "0"
	if d.hasSpeedDefault {
		def = speedPercent(d.speedDefault)
	}
	fromFile := speedFileValue(sessionValue(file, key))
	return option{kind: number, file: "session", key: key, label: label, help: help, value: def, low: -100, high: 100, step: 5, show: pointerSpeed,
		read: func() string {
			if fromFile != "" {
				return fromFile
			}
			return current
		}}, true
}

func pointerBoolOption(key, label, property string, devices []pointerDevice, touchpad bool, file *conf.File) (option, bool) {
	d, ok := firstPointer(devices, touchpad, func(d pointerDevice) bool {
		b, ok := d.props[property]
		return ok && b.has
	})
	if !ok {
		return option{}, false
	}
	b := d.props[property]
	current := strconv.FormatBool(b.value)
	def := "false"
	if b.hasDefault {
		def = strconv.FormatBool(b.def)
	}
	fromFile := boolFileValue(sessionValue(file, key))
	return option{kind: toggle, file: "session", key: key, label: label, value: def,
		read: func() string {
			if fromFile != "" {
				return fromFile
			}
			return current
		}}, true
}

// pointerOptions makes the page "Mouse and touchpad" from the devices that are there now.
func pointerOptions(t *trial) []option {
	var x *ui.X
	if t != nil {
		x = t.x
	}
	devices, err := xPointers(x)
	if err != nil {
		devices = nil
	}
	var file *conf.File
	if f, err := conf.Open(conf.Path("session")); err == nil {
		file = f
	}
	hasMouse, hasTouchpad := false, false
	for _, d := range devices {
		if d.touchpad {
			hasTouchpad = true
		} else {
			hasMouse = true
		}
	}
	type row struct {
		key, label, help, property string
		speed                      bool
	}
	groups := []struct {
		touchpad bool
		title    string
		rows     []row
	}{
		{false, "Mouse", []row{
			{key: "mouse_speed", label: "Mouse speed", help: "Also of a trackball and a TrackPoint", speed: true},
			{key: "mouse_natural_scroll", label: "Natural scrolling", property: ui.PropNaturalScrolling},
			{key: "mouse_left_handed", label: "Left-handed", property: ui.PropLeftHanded},
		}},
		{true, "Touchpad", []row{
			{key: "touchpad_speed", label: "Touchpad speed", speed: true},
			{key: "touchpad_tap", label: "Tap to click", property: ui.PropTapping},
			{key: "touchpad_natural_scroll", label: "Natural scrolling", property: ui.PropNaturalScrolling},
			{key: "touchpad_typing_off", label: "Disable while typing", property: ui.PropDisableWhileTyping},
		}},
	}
	var list []option
	for _, g := range groups {
		has := hasMouse
		if g.touchpad {
			has = hasTouchpad
		}
		headingOption := option{kind: heading, label: g.title}
		if !has {
			headingOption.help = "Not found"
		}
		list = append(list, headingOption)
		if !has {
			continue
		}
		for _, r := range g.rows {
			var o option
			var ok bool
			if r.speed {
				o, ok = pointerSpeedOption(r.key, r.label, r.help, devices, g.touchpad, file)
			} else {
				o, ok = pointerBoolOption(r.key, r.label, r.property, devices, g.touchpad, file)
			}
			if ok {
				list = append(list, o)
			}
		}
	}
	return list
}
