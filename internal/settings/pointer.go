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

// pointerAPI is the part of XInput that reads pointer settings.
type pointerAPI interface {
	Pointers() ([]ui.Pointer, error)
	Bool(dev byte, property string) (bool, bool, error)
	Speed(dev byte) (float32, bool, error)
	SpeedDefault(dev byte) (float32, bool, error)
}

// detectPointers is replaceable in tests, which must not look at the devices of the computer.
var detectPointers = xPointers

// xPointers reads the pointers over XInput. Without an X connection it opens one of its own.
func xPointers(x *ui.X) ([]pointerDevice, error) {
	if conf.InTest() { // tests replace detectPointers when they want devices
		return nil, nil
	}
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
func readPointers(xi pointerAPI) ([]pointerDevice, error) {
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
	devices, err := detectPointers(x)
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
	mouse := option{kind: heading, label: "Mouse"}
	if !hasMouse {
		mouse.help = "Not found"
	}
	list := []option{mouse}
	if hasMouse {
		if o, ok := pointerSpeedOption("mouse_speed", "Mouse speed", "Also of a trackball and a TrackPoint", devices, false, file); ok {
			list = append(list, o)
		}
		if o, ok := pointerBoolOption("mouse_natural_scroll", "Natural scrolling", ui.PropNaturalScrolling, devices, false, file); ok {
			list = append(list, o)
		}
		if o, ok := pointerBoolOption("mouse_left_handed", "Left-handed", ui.PropLeftHanded, devices, false, file); ok {
			list = append(list, o)
		}
	}
	touchpad := option{kind: heading, label: "Touchpad"}
	if !hasTouchpad {
		touchpad.help = "Not found"
	}
	list = append(list, touchpad)
	if hasTouchpad {
		if o, ok := pointerSpeedOption("touchpad_speed", "Touchpad speed", "", devices, true, file); ok {
			list = append(list, o)
		}
		if o, ok := pointerBoolOption("touchpad_tap", "Tap to click", ui.PropTapping, devices, true, file); ok {
			list = append(list, o)
		}
		if o, ok := pointerBoolOption("touchpad_natural_scroll", "Natural scrolling", ui.PropNaturalScrolling, devices, true, file); ok {
			list = append(list, o)
		}
		if o, ok := pointerBoolOption("touchpad_typing_off", "Disable while typing", ui.PropDisableWhileTyping, devices, true, file); ok {
			list = append(list, o)
		}
	}
	return list
}
