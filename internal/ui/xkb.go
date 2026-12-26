package ui

import (
	"errors"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

// xgb has no XKEYBOARD support, so the few requests needed are encoded here.

const (
	xkbUseExtension   = 0
	xkbSelectEvents   = 1
	xkbGetState       = 4
	xkbLatchLockState = 5

	xkbCoreKbd         = 0x100
	XkbStateNotify     = 2
	xkbStateNotifyMask = 1 << XkbStateNotify
	xkbGroupState      = 1 << 4
)

type XkbEvent struct{ Kind, Group byte }

func (XkbEvent) Bytes() []byte  { return nil }
func (XkbEvent) String() string { return "XkbEvent" }

type Xkb struct {
	c  *xgb.Conn
	op byte
}

func (x *Xkb) send(minor byte, reply bool, body ...byte) ([]byte, error) {
	buf := append([]byte{x.op, minor, 0, 0}, body...)
	xgb.Put16(buf[2:], uint16(len(buf)/4))
	ck := x.c.NewCookie(true, reply)
	x.c.NewRequest(buf, ck)
	if !reply {
		return nil, ck.Check()
	}
	return ck.Reply()
}

func NewXkb(c *xgb.Conn) (*Xkb, error) {
	r, err := xproto.QueryExtension(c, 9, "XKEYBOARD").Reply()
	if err != nil {
		return nil, err
	}
	if !r.Present {
		return nil, errors.New("no XKEYBOARD extension")
	}
	x := &Xkb{c, r.MajorOpcode}
	xgb.NewEventFuncs[int(r.FirstEvent)] = func(b []byte) xgb.Event { return XkbEvent{b[1], b[13]} }
	if _, err := x.send(xkbUseExtension, true, 1, 0, 0, 0); err != nil {
		return nil, err
	}
	_, err = x.send(xkbSelectEvents, false,
		xkbCoreKbd&0xff, xkbCoreKbd>>8,
		xkbStateNotifyMask, 0, // affectWhich
		0, 0, 0, 0, 0, 0, 0, 0, // clear, selectAll, affectMap, map
		xkbGroupState, 0, xkbGroupState, 0)
	return x, err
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
