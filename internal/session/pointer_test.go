package session

import (
	"testing"

	"github.com/unra73d/x11-aura-go/internal/ui"
)

func TestPointerSpeeds(t *testing.T) {
	config(t, "mouse_speed = -40\ntouchpad_speed = 0\n")
	c, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if c.MouseSpeed != (speed{true, -40}) || c.TouchpadSpeed != (speed{true, 0}) {
		t.Errorf("got %+v and %+v", c.MouseSpeed, c.TouchpadSpeed)
	}
	config(t, "mouse_speed =\ntouchpad_speed =\n")
	c, err = loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if c.MouseSpeed != (speed{}) || c.TouchpadSpeed != (speed{}) {
		t.Errorf("got %+v and %+v", c.MouseSpeed, c.TouchpadSpeed)
	}
	config(t, "mouse_speed = -100\ntouchpad_speed = 100\n")
	c, err = loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if c.MouseSpeed != (speed{true, -100}) || c.TouchpadSpeed != (speed{true, 100}) {
		t.Errorf("got %+v and %+v", c.MouseSpeed, c.TouchpadSpeed)
	}
}

func TestSpeedsOf(t *testing.T) {
	s := speeds{mouse: speed{true, 10}, touchpad: speed{true, -20}}
	if got := s.of(ui.Pointer{Touchpad: true}); got != s.touchpad {
		t.Errorf("touchpad got %+v", got)
	}
	if got := s.of(ui.Pointer{Touchpad: false}); got != s.mouse {
		t.Errorf("mouse got %+v", got)
	}
}

func TestPointerFlags(t *testing.T) {
	config(t, "mouse_natural_scroll = true\nmouse_left_handed = false\ntouchpad_tap = true\ntouchpad_natural_scroll = false\ntouchpad_typing_off = true\n")
	c, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	want := pointerWants{
		mouseNaturalScroll:    onOff{true, true},
		mouseLeftHanded:       onOff{true, false},
		touchpadTap:           onOff{true, true},
		touchpadNaturalScroll: onOff{true, false},
		touchpadTypingOff:     onOff{true, true},
	}
	if got := c.pointerWants(); got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	config(t, "mouse_natural_scroll =\nmouse_left_handed =\ntouchpad_tap =\ntouchpad_natural_scroll =\ntouchpad_typing_off =\n")
	c, err = loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	if got := c.pointerWants(); got != (pointerWants{}) {
		t.Errorf("empty values left %+v", got)
	}
	config(t, "mouse_natural_scroll = maybe\ntouchpad_tap = yes\n")
	c, err = loadConfig()
	if err == nil || c.MouseNaturalScroll.given || c.TouchpadTap.given {
		t.Errorf("bad values were accepted: %v, %+v", err, c)
	}
}

type pointerCall struct {
	kind  string
	dev   byte
	speed float32
	prop  string
	on    bool
}

type fakePointers struct {
	list  []ui.Pointer
	err   error
	calls []pointerCall
}

func (f *fakePointers) Pointers() ([]ui.Pointer, error) { return f.list, f.err }
func (f *fakePointers) SetSpeed(dev byte, speed float32) error {
	f.calls = append(f.calls, pointerCall{kind: "speed", dev: dev, speed: speed})
	return nil
}
func (f *fakePointers) SetBool(dev byte, prop string, on bool) error {
	f.calls = append(f.calls, pointerCall{kind: "bool", dev: dev, prop: prop, on: on})
	return nil
}

func TestPointersApply(t *testing.T) {
	f := &fakePointers{list: []ui.Pointer{{ID: 1}, {ID: 2, Touchpad: true}}}
	p := &pointers{xi: f, want: pointerWants{
		mouse:                 speed{true, 25},
		touchpad:              speed{true, -50},
		mouseNaturalScroll:    onOff{true, true},
		mouseLeftHanded:       onOff{true, false},
		touchpadTap:           onOff{true, true},
		touchpadNaturalScroll: onOff{true, true},
		touchpadTypingOff:     onOff{true, false},
	}}
	p.apply()
	if len(f.calls) != 7 {
		t.Fatalf("got %d calls: %+v", len(f.calls), f.calls)
	}
	want := []pointerCall{
		{kind: "speed", dev: 1, speed: 0.25},
		{kind: "bool", dev: 1, prop: ui.PropNaturalScrolling, on: true},
		{kind: "bool", dev: 1, prop: ui.PropLeftHanded, on: false},
		{kind: "speed", dev: 2, speed: -0.5},
		{kind: "bool", dev: 2, prop: ui.PropTapping, on: true},
		{kind: "bool", dev: 2, prop: ui.PropNaturalScrolling, on: true},
		{kind: "bool", dev: 2, prop: ui.PropDisableWhileTyping, on: false},
	}
	for i := range want {
		got := f.calls[i]
		if got.kind != want[i].kind || got.dev != want[i].dev || got.prop != want[i].prop || got.on != want[i].on ||
			got.kind == "speed" && (got.speed-want[i].speed > 1e-6 || want[i].speed-got.speed > 1e-6) {
			t.Errorf("call %d: got %+v, want %+v", i, got, want[i])
		}
	}
}

func TestPointersLeaveUnsetAlone(t *testing.T) {
	f := &fakePointers{list: []ui.Pointer{{ID: 1}, {ID: 2, Touchpad: true}}}
	p := &pointers{xi: f, want: pointerWants{mouse: speed{true, 10}, touchpadTap: onOff{true, true}}}
	p.apply()
	if len(f.calls) != 2 || f.calls[0] != (pointerCall{kind: "speed", dev: 1, speed: 0.1}) ||
		f.calls[1] != (pointerCall{kind: "bool", dev: 2, prop: ui.PropTapping, on: true}) {
		t.Errorf("got %+v", f.calls)
	}
	f.calls = nil
	p.want = pointerWants{}
	p.apply()
	if len(f.calls) != 0 {
		t.Errorf("nothing was set, but got %+v", f.calls)
	}
}
