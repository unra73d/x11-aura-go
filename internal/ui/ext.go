package ui

import (
	"errors"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

const xkbName = "XKEYBOARD"

// Prepare fills the tables of xgb that tell what the events of extensions look like. All connections
// of a process share them, and xgb reads them without a lock. Call Prepare once at program start,
// before any connection is opened and before goroutines that open X. Use Extension and not the Init
// functions of xgb, so nothing changes the tables later.
func Prepare() error {
	c, err := xgb.NewConn()
	if err != nil {
		return err
	}
	defer c.Close()
	names := map[string]bool{xkbName: true}
	for n := range xgb.NewExtEventFuncs {
		names[n] = true
	}
	for n := range xgb.NewExtErrorFuncs {
		names[n] = true
	}
	for n := range names {
		r, err := xproto.QueryExtension(c, uint16(len(n)), n).Reply()
		if err != nil {
			return err
		}
		if !r.Present {
			continue
		}
		if int(r.FirstEvent)+len(xgb.NewExtEventFuncs[n]) > 1<<8 ||
			int(r.FirstError)+len(xgb.NewExtErrorFuncs[n]) > 1<<8 {
			return errors.New("the X server gave an extension impossible event numbers")
		}
		for i, f := range xgb.NewExtEventFuncs[n] {
			xgb.NewEventFuncs[int(r.FirstEvent)+i] = f
		}
		for i, f := range xgb.NewExtErrorFuncs[n] {
			xgb.NewErrorFuncs[int(r.FirstError)+i] = f
		}
		if n == xkbName {
			xgb.NewEventFuncs[int(r.FirstEvent)] = func(b []byte) xgb.Event {
				return XkbEvent{b[1], b[13], xproto.Keycode(b[28]), b[29] == xproto.KeyPress}
			}
		}
	}
	return nil
}

// Connect connects to the X server. Prepare has to have run before.
func Connect() (*xgb.Conn, error) {
	return xgb.NewConn()
}

// Extension makes an extension usable on a connection from Connect.
func Extension(c *xgb.Conn, name string) error {
	r, err := xproto.QueryExtension(c, uint16(len(name)), name).Reply()
	if err != nil {
		return err
	}
	if !r.Present {
		return errors.New("the X server has no extension " + name)
	}
	c.ExtLock.Lock()
	c.Extensions[name] = r.MajorOpcode
	c.ExtLock.Unlock()
	return nil
}
