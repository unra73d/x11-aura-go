package ui

import (
	"errors"
	"sync"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

const xkbName = "XKEYBOARD"

var (
	extLock sync.Mutex
	extDone bool
)

// Connect connects to the X server. All connections of a process share the tables of xgb that tell
// what the events of extensions look like, and xgb reads them without a lock. So the first call fills
// them, before there is another connection, and nothing may change them later: use Extension and not
// the Init functions of xgb.
func Connect() (*xgb.Conn, error) {
	extLock.Lock()
	defer extLock.Unlock()
	if !extDone {
		c, err := xgb.NewConn()
		if err != nil {
			return nil, err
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
				return nil, err
			}
			if !r.Present {
				continue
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
		extDone = true
	}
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
