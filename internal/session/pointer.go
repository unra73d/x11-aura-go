package session

import (
	"log"
	"time"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// speed is that of a pointer, from -100 to 100. Without a value the device stays as it is.
type speed struct {
	given   bool
	percent int
}

func (s *speed) set(k, v string) error {
	if v == "" {
		*s = speed{}
		return nil
	}
	n := 0
	if err := conf.SetInt(&n, k, v, -100, 100); err != nil {
		return err
	}
	*s = speed{true, n}
	return nil
}

// onOff is a boolean setting of a pointer. Without a value the device stays as it is.
type onOff struct {
	given bool
	value bool
}

func (o *onOff) set(k, v string) error {
	if v == "" {
		*o = onOff{}
		return nil
	}
	b := false
	if err := conf.SetBool(&b, v); err != nil {
		return err
	}
	*o = onOff{true, b}
	return nil
}

type speeds struct{ mouse, touchpad speed }

func (s speeds) of(p ui.Pointer) speed {
	if p.Touchpad {
		return s.touchpad
	}
	return s.mouse
}

// pointerWants are the settings that are applied to pointers.
type pointerWants struct {
	mouse, touchpad       speed
	mouseNaturalScroll    onOff
	mouseLeftHanded       onOff
	touchpadTap           onOff
	touchpadNaturalScroll onOff
	touchpadTypingOff     onOff
}

func (c *Config) pointerWants() pointerWants {
	return pointerWants{
		mouse:                 c.MouseSpeed,
		touchpad:              c.TouchpadSpeed,
		mouseNaturalScroll:    c.MouseNaturalScroll,
		mouseLeftHanded:       c.MouseLeftHanded,
		touchpadTap:           c.TouchpadTap,
		touchpadNaturalScroll: c.TouchpadNaturalScroll,
		touchpadTypingOff:     c.TouchpadTypingOff,
	}
}

// pointerDevice is the part of XInput the session needs to set pointers.
type pointerDevice interface {
	Pointers() ([]ui.Pointer, error)
	SetSpeed(dev byte, speed float32) error
	SetBool(dev byte, property string, on bool) error
}

// pointers sets the speed and other settings of mice and touchpads, also of those that are plugged in later.
type pointers struct {
	x    *ui.X
	xi   pointerDevice
	want pointerWants
	set  chan pointerWants
}

func newPointers() (*pointers, error) {
	x, err := ui.Open()
	if err != nil {
		return nil, err
	}
	xi, err := ui.NewXInput(x)
	if err != nil {
		x.Close()
		return nil, err
	}
	return &pointers{x: x, xi: xi, set: make(chan pointerWants, 1)}, nil
}

func (p *pointers) loop() {
	events := p.x.Events()
	settle := time.NewTimer(time.Hour)
	settle.Stop()
	for {
		select {
		case want := <-p.set:
			p.want = want
			p.apply()
		case ev, ok := <-events:
			if !ok {
				return
			}
			if e, ok := ev.(ui.DeviceEvent); ok && e.Change == ui.DeviceEnabled {
				settle.Reset(300 * time.Millisecond) // one device can come as several
			}
		case <-settle.C:
			p.apply()
		}
	}
}

func (p *pointers) apply() {
	if p.want == (pointerWants{}) {
		return
	}
	list, err := p.xi.Pointers()
	if err != nil {
		log.Print("pointers: ", err)
		return
	}
	for _, d := range list {
		if d.Touchpad {
			if p.want.touchpad.given {
				p.setSpeed(d, p.want.touchpad)
			}
			p.setBool(d, ui.PropTapping, p.want.touchpadTap)
			p.setBool(d, ui.PropNaturalScrolling, p.want.touchpadNaturalScroll)
			p.setBool(d, ui.PropDisableWhileTyping, p.want.touchpadTypingOff)
		} else {
			if p.want.mouse.given {
				p.setSpeed(d, p.want.mouse)
			}
			p.setBool(d, ui.PropNaturalScrolling, p.want.mouseNaturalScroll)
			p.setBool(d, ui.PropLeftHanded, p.want.mouseLeftHanded)
		}
	}
}

func (p *pointers) setSpeed(d ui.Pointer, s speed) {
	if err := p.xi.SetSpeed(d.ID, float32(s.percent)/100); err != nil {
		log.Printf("speed of the pointer %d: %v", d.ID, err)
	}
}

func (p *pointers) setBool(d ui.Pointer, property string, v onOff) {
	if !v.given {
		return
	}
	if err := p.xi.SetBool(d.ID, property, v.value); err != nil {
		log.Printf("%s of the pointer %d: %v", property, d.ID, err)
	}
}
