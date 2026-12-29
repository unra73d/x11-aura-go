package ui

import (
	"errors"
	"strings"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

// xgb has no XKEYBOARD support, so the few requests needed are encoded here.

const (
	xkbUseExtension   = 0
	xkbSelectEvents   = 1
	xkbGetState       = 4
	xkbLatchLockState = 5
	xkbPerClientFlags = 21

	xkbCoreKbd         = 0x100
	XkbStateNotify     = 2
	xkbStateNotifyMask = 1 << XkbStateNotify
	xkbGroupState      = 1 << 4
	xkbModifierBase    = 1 << 1

	xkbGrabsUseXkbState       = 1 << 1
	xkbLookupStateWhenGrabbed = 1 << 3
)

type XkbEvent struct {
	Kind, Group byte
	Key         xproto.Keycode // that has changed the state
	Down        bool
}

func (XkbEvent) Bytes() []byte  { return nil }
func (XkbEvent) String() string { return "XkbEvent" }

type Xkb struct {
	c  *xgb.Conn
	op byte
}

// request sends a request of an extension that xgb does not know.
func request(c *xgb.Conn, op, minor byte, reply bool, body ...byte) ([]byte, error) {
	buf := append([]byte{op, minor, 0, 0}, body...)
	xgb.Put16(buf[2:], uint16(len(buf)/4))
	ck := c.NewCookie(true, reply)
	c.NewRequest(buf, ck)
	if !reply {
		return nil, ck.Check()
	}
	return ck.Reply()
}

func (x *Xkb) send(minor byte, reply bool, body ...byte) ([]byte, error) {
	return request(x.c, x.op, minor, reply, body...)
}

func NewXkb(c *xgb.Conn) (*Xkb, error) { return watch(c, xkbGroupState) }

// WatchModifiers sends an event for every key like Control that goes down or up, whoever has the keyboard.
func WatchModifiers(c *xgb.Conn) error {
	_, err := watch(c, xkbModifierBase)
	return err
}

func watch(c *xgb.Conn, what byte) (*Xkb, error) {
	r, err := xproto.QueryExtension(c, 9, "XKEYBOARD").Reply()
	if err != nil {
		return nil, err
	}
	if !r.Present {
		return nil, errors.New("no XKEYBOARD extension")
	}
	x := &Xkb{c, r.MajorOpcode}
	if _, err := x.send(xkbUseExtension, true, 1, 0, 0, 0); err != nil {
		return nil, err
	}
	_, err = x.send(xkbSelectEvents, false,
		xkbCoreKbd&0xff, xkbCoreKbd>>8,
		xkbStateNotifyMask, 0, // affectWhich
		0, 0, 0, 0, 0, 0, 0, 0, // clear, selectAll, affectMap, map
		what, 0, what, 0)
	return x, err
}

// realGroups asks for the keyboard layout in the state of every key press.
// Without this the server reports the second layout as AltGr while a program
// holds the keyboard.
func realGroups(c *xgb.Conn) error {
	r, err := xproto.QueryExtension(c, 9, "XKEYBOARD").Reply()
	if err != nil || !r.Present {
		return err
	}
	x := &Xkb{c, r.MajorOpcode}
	if _, err := x.send(xkbUseExtension, true, 1, 0, 0, 0); err != nil {
		return err
	}
	const flags = xkbGrabsUseXkbState | xkbLookupStateWhenGrabbed
	_, err = x.send(xkbPerClientFlags, true,
		xkbCoreKbd&0xff, xkbCoreKbd>>8, 0, 0,
		flags, 0, 0, 0, // change
		flags, 0, 0, 0, // value
		0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0) // no controls
	return err
}

func (x *Xkb) Group() int {
	b, err := x.send(xkbGetState, true, xkbCoreKbd&0xff, xkbCoreKbd>>8, 0, 0)
	if err != nil || len(b) < 13 {
		return 0
	}
	return int(b[12])
}

func (x *Xkb) Lock(group int) {
	x.send(xkbLatchLockState, false, xkbCoreKbd&0xff, xkbCoreKbd>>8,
		0, 0, 1, byte(group), 0, 0, 0, 0, 0, 0)
}

func (x *X) Layouts() []string {
	p := strings.Split(string(x.Prop(x.Root, "_XKB_RULES_NAMES", 256)), "\x00")
	if len(p) < 3 {
		return nil
	}
	return strings.Split(p[2], ",")
}

// LayoutName is the short name of a layout, such as EN.
func (x *X) LayoutName(group int) string {
	l := x.Layouts()
	if group >= len(l) {
		return "?"
	}
	if text := strings.ToUpper(l[group]); text != "US" && text != "GB" {
		return text
	}
	return "EN"
}
