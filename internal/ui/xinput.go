package ui

import (
	"errors"
	"math"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

// xgb has no XInput support, so the few requests needed are encoded here. Only version 1 is used: the events
// of version 2 are longer than 32 bytes, which xgb cannot read.

const (
	xiName = "XInputExtension"

	xiListInputDevices     = 2
	xiSelectExtensionEvent = 6
	xiChangeDeviceProperty = 37
	xiGetDeviceProperty    = 39
	xiQueryVersion         = 47
	xiQueryDevice          = 48
	xiGetProperty          = 59

	xiPresenceNotify   = 15
	xiPresenceClass    = 0x10000
	xiExtensionPointer = 4

	xiMasterPointer = 1
	xiButtonClass   = 1
)

// Properties of the libinput driver of XInput devices.
const (
	PropAccelSpeed         = "libinput Accel Speed"
	PropNaturalScrolling   = "libinput Natural Scrolling Enabled"
	PropLeftHanded         = "libinput Left Handed Enabled"
	PropTapping            = "libinput Tapping Enabled"
	PropDisableWhileTyping = "libinput Disable While Typing Enabled"
)

// DeviceEnabled is the change when a device is ready to use.
const DeviceEnabled = 2

// DeviceEvent tells that an input device was plugged in or out.
type DeviceEvent struct{ Change, Device byte }

func (DeviceEvent) Bytes() []byte  { return nil }
func (DeviceEvent) String() string { return "DeviceEvent" }

type xiError struct {
	name string
	seq  uint16
}

func (e xiError) SequenceId() uint16 { return e.seq }
func (e xiError) BadId() uint32      { return 0 }
func (e xiError) Error() string      { return e.name }

func init() { // Connect takes them from here
	xgb.NewExtEventFuncs[xiName] = map[int]xgb.NewEventFun{
		xiPresenceNotify: func(b []byte) xgb.Event { return DeviceEvent{b[8], b[9]} },
	}
	errs := map[int]xgb.NewErrorFun{}
	for i, name := range []string{"BadDevice", "BadEvent", "BadMode", "DeviceBusy", "BadClass"} {
		errs[i] = func(b []byte) xgb.Error { return xiError{name, xgb.Get16(b[2:])} }
	}
	xgb.NewExtErrorFuncs[xiName] = errs
}

// Pointer is a mouse, a touchpad or the like.
type Pointer struct {
	ID       byte
	Touchpad bool
}

type XInput struct {
	x   *X
	op  byte
	xi2 bool
}

// NewXInput also asks for a DeviceEvent when a device is plugged in or out.
func NewXInput(x *X) (*XInput, error) {
	r, err := xproto.QueryExtension(x.Conn, uint16(len(xiName)), xiName).Reply()
	if err != nil {
		return nil, err
	}
	if !r.Present {
		return nil, errors.New("the X server has no extension " + xiName)
	}
	i := &XInput{x: x, op: r.MajorOpcode}
	b := make([]byte, 12)
	xgb.Put32(b, uint32(x.Root))
	xgb.Put16(b[4:], 1)
	xgb.Put32(b[8:], xiPresenceClass)
	if _, err = request(x.Conn, i.op, xiSelectExtensionEvent, false, b...); err != nil {
		return nil, err
	}
	// XI2 replies are asked with the version negotiated once; the events stay those of version 1.
	v := make([]byte, 4)
	xgb.Put16(v, 2) // major
	xgb.Put16(v[2:], 0)
	if r, err := request(x.Conn, i.op, xiQueryVersion, true, v...); err == nil && len(r) >= 12 && xgb.Get16(r[8:]) >= 2 {
		i.xi2 = true
	}
	return i, nil
}

// Natural is whether the device that sent the last scroll step has natural scrolling.
// The slave is the source of the button class of the master pointer, and its property is read now,
// without a cache. Without XInput 2, or on any error, it is false.
func (i *XInput) Natural() bool {
	if i == nil || !i.xi2 {
		return false
	}
	dev, err := i.lastPointer()
	if err != nil || dev == 0 {
		return false
	}
	on, ok, err := i.bool16(dev, PropNaturalScrolling)
	return err == nil && ok && on
}

// lastPointer finds the slave that last sent a button step to the master pointer.
func (i *XInput) lastPointer() (uint16, error) {
	b := make([]byte, 4)
	xgb.Put16(b, 0) // all devices
	r, err := request(i.x.Conn, i.op, xiQueryDevice, true, b...)
	if err != nil {
		return 0, err
	}
	if len(r) < 32 {
		return 0, errors.New("short XIQueryDevice reply")
	}
	p, n := 32, int(xgb.Get16(r[8:]))
	for range n {
		if p+12 > len(r) {
			return 0, errors.New("short XIQueryDevice reply")
		}
		use := xgb.Get16(r[p+2:])
		classes := int(xgb.Get16(r[p+6:]))
		nameLen := int(xgb.Get16(r[p+8:]))
		p += 12 + (nameLen+3)&^3
		for range classes {
			if p+8 > len(r) {
				return 0, errors.New("short XIQueryDevice reply")
			}
			typ, length := xgb.Get16(r[p:]), int(xgb.Get16(r[p+2:]))
			source := xgb.Get16(r[p+4:])
			if length < 2 || p+length*4 > len(r) {
				return 0, errors.New("short XIQueryDevice reply")
			}
			if use == xiMasterPointer && typ == xiButtonClass && source != 0 {
				return source, nil
			}
			p += length * 4
		}
	}
	return 0, nil
}

// bool16 reads an 8-bit boolean property of a device of XI2.
func (i *XInput) bool16(dev uint16, property string) (on, ok bool, err error) {
	b := make([]byte, 20)
	xgb.Put16(b, dev)
	xgb.Put32(b[4:], uint32(i.x.Atom(property)))
	xgb.Put32(b[16:], 1)
	r, err := request(i.x.Conn, i.op, xiGetProperty, true, b...)
	if err != nil {
		return false, false, err
	}
	on, ok = parseBoolProperty(r, xproto.AtomInteger)
	return on, ok, nil
}

func (i *XInput) Pointers() ([]Pointer, error) {
	b, err := request(i.x.Conn, i.op, xiListInputDevices, true)
	if err != nil {
		return nil, err
	}
	return parsePointers(b, i.x.Atom("TOUCHPAD")), nil
}

// parsePointers reads the reply of ListInputDevices.
func parsePointers(b []byte, touchpad xproto.Atom) (list []Pointer) {
	if len(b) < 32 {
		return nil
	}
	for i := range int(b[8]) {
		p := 32 + 8*i
		if p+8 > len(b) {
			break
		}
		if b[p+6] == xiExtensionPointer {
			list = append(list, Pointer{b[p+4], touchpad != 0 && xproto.Atom(xgb.Get32(b[p:])) == touchpad})
		}
	}
	return list
}

// speed is the value of a floating point property of a device, by its name.
func (i *XInput) speed(dev byte, property string) (speed float32, ok bool, err error) {
	b := make([]byte, 20)
	xgb.Put32(b, uint32(i.x.Atom(property)))
	xgb.Put32(b[12:], 1)
	b[16] = dev
	r, err := request(i.x.Conn, i.op, xiGetDeviceProperty, true, b...)
	if err != nil {
		return 0, false, err
	}
	if len(r) < 36 || xproto.Atom(xgb.Get32(r[8:])) != i.x.Atom("FLOAT") || xgb.Get32(r[16:]) != 1 || r[20] != 32 {
		return 0, false, nil
	}
	return math.Float32frombits(xgb.Get32(r[32:])), true, nil
}

// Speed is from -1 to 1. ok is false if the driver of the device has no such setting.
func (i *XInput) Speed(dev byte) (speed float32, ok bool, err error) {
	return i.speed(dev, PropAccelSpeed)
}

// SpeedDefault is the speed the driver of the device would use without a setting.
func (i *XInput) SpeedDefault(dev byte) (speed float32, ok bool, err error) {
	return i.speed(dev, PropAccelSpeed+" Default")
}

// SetSpeed does nothing to a device that has no such setting.
func (i *XInput) SetSpeed(dev byte, speed float32) error {
	if _, ok, err := i.Speed(dev); !ok {
		return err
	}
	b := make([]byte, 20)
	xgb.Put32(b, uint32(i.x.Atom(PropAccelSpeed)))
	xgb.Put32(b[4:], uint32(i.x.Atom("FLOAT")))
	b[8], b[9] = dev, 32
	xgb.Put32(b[12:], 1)
	xgb.Put32(b[16:], math.Float32bits(speed))
	_, err := request(i.x.Conn, i.op, xiChangeDeviceProperty, false, b...)
	return err
}

// parseBoolProperty reads the reply of GetDeviceProperty for one 8-bit boolean.
func parseBoolProperty(r []byte, integer xproto.Atom) (on, ok bool) {
	if len(r) < 36 || xproto.Atom(xgb.Get32(r[8:])) != integer || xgb.Get32(r[16:]) != 1 || r[20] != 8 {
		return false, false
	}
	return r[32] != 0, true
}

// Bool reads an 8-bit boolean property of a device. ok is false if the device has no such property.
func (i *XInput) Bool(dev byte, property string) (on bool, ok bool, err error) {
	b := make([]byte, 20)
	xgb.Put32(b, uint32(i.x.Atom(property)))
	xgb.Put32(b[12:], 1)
	b[16] = dev
	r, err := request(i.x.Conn, i.op, xiGetDeviceProperty, true, b...)
	if err != nil {
		return false, false, err
	}
	on, ok = parseBoolProperty(r, xproto.AtomInteger)
	return on, ok, nil
}

// SetBool does nothing to a device that has no such property.
func (i *XInput) SetBool(dev byte, property string, on bool) error {
	if _, ok, err := i.Bool(dev, property); !ok {
		return err
	}
	b := make([]byte, 20)
	xgb.Put32(b, uint32(i.x.Atom(property)))
	xgb.Put32(b[4:], uint32(xproto.AtomInteger))
	b[8], b[9] = dev, 8
	xgb.Put32(b[12:], 1)
	if on {
		b[16] = 1
	}
	_, err := request(i.x.Conn, i.op, xiChangeDeviceProperty, false, b...)
	return err
}
