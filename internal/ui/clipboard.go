package ui

import (
	"slices"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

// Brief is a type that is offered next to a content that must not outlive its program in the clipboard.
const Brief = "_AURA_BRIEF"

// Clipboard gives data to other programs and takes data from them, also in the
// pieces that X wants for large data. The window must select PropertyChange events.
type Clipboard struct {
	x   *X
	win xproto.Window

	data    map[string][]byte // what we offer, by type
	since   xproto.Timestamp
	sending []*transfer

	reading *read
	Lost    func() // another program has taken the clipboard; may be nil
}

const (
	pieceSize   = 128 << 10 // X requests are limited to 256 KB
	maxReceived = 64 << 20
	readTimeout = 3 * time.Second
	stalled     = time.Minute // a transfer that nobody takes is dropped after this
)

type transfer struct {
	to    xproto.Window
	prop  xproto.Atom
	typ   xproto.Atom
	rest  []byte
	done  bool // the empty piece at the end was sent
	moved time.Time
}

// without drops the transfers to one property of a window: it was asked for again.
func without(l []*transfer, to xproto.Window, prop xproto.Atom) []*transfer {
	return slices.DeleteFunc(l, func(t *transfer) bool { return t.to == to && t.prop == prop })
}

// withoutWindow drops all transfers to a window that is gone.
func withoutWindow(l []*transfer, to xproto.Window) []*transfer {
	return slices.DeleteFunc(l, func(t *transfer) bool { return t.to == to })
}

// alive drops the transfers that the receiver has given up.
func alive(l []*transfer, now time.Time) []*transfer {
	return slices.DeleteFunc(l, func(t *transfer) bool { return now.Sub(t.moved) > stalled })
}

type read struct {
	target string
	then   func([]byte)
	parts  []byte
	pieces bool
	began  time.Time
}

func NewClipboard(x *X, w xproto.Window) *Clipboard { return &Clipboard{x: x, win: w} }

// Own offers data, by type. Text goes under UTF8_STRING.
func (c *Clipboard) Own(data map[string][]byte, t xproto.Timestamp) bool {
	if s, ok := data["UTF8_STRING"]; ok {
		for _, k := range []string{"text/plain;charset=utf-8", "text/plain", "STRING", "TEXT"} {
			if data[k] == nil {
				data[k] = s
			}
		}
	}
	c.data, c.since = data, t
	xproto.SetSelectionOwner(c.x.Conn, c.win, c.x.Atom("CLIPBOARD"), t)
	return c.Owned()
}

func (c *Clipboard) Owned() bool { return c.data != nil && c.x.Owner("CLIPBOARD") == c.win }

// Busy reports whether a program is still taking data from us.
func (c *Clipboard) Busy() bool { return len(c.sending) > 0 }

// Read asks the owner of the clipboard for one type. then gets nil if there is none.
func (c *Clipboard) Read(target string, then func([]byte)) {
	if c.data != nil && c.Owned() {
		then(c.data[target])
		return
	}
	if r := c.reading; r != nil {
		c.reading = nil
		if time.Since(r.began) < readTimeout {
			r.then(nil)
		}
	}
	c.reading = &read{target: target, then: then, began: time.Now()}
	xproto.DeleteProperty(c.x.Conn, c.win, c.x.Atom("AURA_CLIP"))
	xproto.ConvertSelection(c.x.Conn, c.win, c.x.Atom("CLIPBOARD"), c.x.Atom(target), c.x.Atom("AURA_CLIP"), 0)
}

// Targets asks which types there are.
func (c *Clipboard) Targets(then func([]string)) {
	if c.data != nil && c.Owned() {
		var l []string
		for k := range c.data {
			l = append(l, k)
		}
		then(l)
		return
	}
	c.Read("TARGETS", func(b []byte) {
		var l []string
		for ; len(b) >= 4 && len(l) < 100; b = b[4:] {
			if r, err := xproto.GetAtomName(c.x.Conn, xproto.Atom(xgb.Get32(b))).Reply(); err == nil {
				l = append(l, r.Name)
			}
		}
		then(l)
	})
}

// Handle reports whether the event was about the clipboard.
func (c *Clipboard) Handle(ev xgb.Event) bool {
	switch e := ev.(type) {
	case xproto.SelectionRequestEvent:
		if e.Owner != c.win {
			return false
		}
		c.answer(e)
	case xproto.SelectionClearEvent:
		if e.Owner != c.win || e.Selection != c.x.Atom("CLIPBOARD") {
			return false
		}
		c.data = nil
		if c.Lost != nil {
			c.Lost()
		}
	case xproto.SelectionNotifyEvent:
		if e.Requestor != c.win || c.reading == nil || e.Target != c.x.Atom(c.reading.target) {
			return false
		}
		c.received(e.Property)
	case xproto.PropertyNotifyEvent:
		return c.property(e)
	case xproto.DestroyNotifyEvent:
		n := len(c.sending)
		c.sending = withoutWindow(c.sending, e.Window)
		return len(c.sending) < n
	default:
		return false
	}
	return true
}

func (c *Clipboard) answer(e xproto.SelectionRequestEvent) {
	prop := e.Property
	if prop == 0 {
		prop = e.Target // very old programs
	}
	c.sending = without(c.sending, e.Requestor, prop) // or it would get the rest of the old data first
	ok := false
	name := ""
	if r, err := xproto.GetAtomName(c.x.Conn, e.Target).Reply(); err == nil {
		name = r.Name
	}
	switch b, have := c.data[name]; {
	case c.data == nil:
	case name == "TARGETS":
		list := []uint32{uint32(c.x.Atom("TARGETS")), uint32(c.x.Atom("TIMESTAMP"))}
		for k := range c.data {
			list = append(list, uint32(c.x.Atom(k)))
		}
		c.set32(e.Requestor, prop, xproto.AtomAtom, list)
		ok = true
	case name == "TIMESTAMP":
		c.set32(e.Requestor, prop, xproto.AtomInteger, []uint32{uint32(c.since)})
		ok = true
	case have && len(b) <= pieceSize:
		xproto.ChangeProperty(c.x.Conn, xproto.PropModeReplace, e.Requestor, prop, e.Target, 8, uint32(len(b)), b)
		ok = true
	case have:
		xproto.ChangeWindowAttributes(c.x.Conn, e.Requestor, xproto.CwEventMask,
			[]uint32{xproto.EventMaskPropertyChange | xproto.EventMaskStructureNotify})
		c.set32(e.Requestor, prop, c.x.Atom("INCR"), []uint32{uint32(len(b))})
		now := time.Now()
		c.sending = append(alive(c.sending, now), &transfer{to: e.Requestor, prop: prop, typ: e.Target, rest: b, moved: now})
		ok = true
	}
	if !ok {
		prop = 0
	}
	n := xproto.SelectionNotifyEvent{Time: e.Time, Requestor: e.Requestor, Selection: e.Selection, Target: e.Target, Property: prop}
	xproto.SendEvent(c.x.Conn, false, e.Requestor, 0, string(n.Bytes()))
}

func (c *Clipboard) set32(w xproto.Window, prop, typ xproto.Atom, vals []uint32) {
	b := make([]byte, 4*len(vals))
	for i, v := range vals {
		xgb.Put32(b[i*4:], v)
	}
	xproto.ChangeProperty(c.x.Conn, xproto.PropModeReplace, w, prop, typ, 32, uint32(len(vals)), b)
}

// property moves the transfers in pieces along: the receiver deletes a piece to get the next one.
func (c *Clipboard) property(e xproto.PropertyNotifyEvent) bool {
	if e.Window == c.win {
		if e.State == xproto.PropertyNewValue && e.Atom == c.x.Atom("AURA_CLIP") && c.reading != nil && c.reading.pieces {
			c.piece()
			return true
		}
		return false
	}
	if e.State != xproto.PropertyDelete {
		return false
	}
	for i, t := range c.sending {
		if t.to != e.Window || t.prop != e.Atom {
			continue
		}
		if t.done {
			c.sending = slices.Delete(c.sending, i, i+1)
			return true
		}
		n := min(len(t.rest), pieceSize)
		if xproto.ChangePropertyChecked(c.x.Conn, xproto.PropModeReplace, t.to, t.prop, t.typ, 8, uint32(n), t.rest[:n]).Check() != nil {
			c.sending = slices.Delete(c.sending, i, i+1) // the window is gone
			return true
		}
		t.rest, t.done, t.moved = t.rest[n:], n == 0, time.Now()
		return true
	}
	return false
}

// take reads and deletes our property.
func (c *Clipboard) take() (b []byte, typ xproto.Atom) {
	for off := uint32(0); ; {
		r, err := xproto.GetProperty(c.x.Conn, false, c.win, c.x.Atom("AURA_CLIP"), xproto.GetPropertyTypeAny, off, 1<<16).Reply()
		if err != nil {
			break
		}
		b, typ = append(b, r.Value...), r.Type
		off += uint32(len(r.Value) / 4)
		if r.BytesAfter == 0 || len(r.Value) == 0 || len(b) > maxReceived {
			break
		}
	}
	xproto.DeleteProperty(c.x.Conn, c.win, c.x.Atom("AURA_CLIP"))
	return b, typ
}

func (c *Clipboard) received(prop xproto.Atom) {
	if prop == 0 {
		c.end(nil)
		return
	}
	b, typ := c.take()
	if typ == c.x.Atom("INCR") {
		c.reading.pieces = true
		return
	}
	c.end(b)
}

func (c *Clipboard) piece() {
	b, _ := c.take()
	r := c.reading
	if len(b) == 0 {
		c.end(r.parts)
		return
	}
	if r.parts = append(r.parts, b...); len(r.parts) > maxReceived {
		c.end(nil)
	}
}

func (c *Clipboard) end(b []byte) {
	r := c.reading
	c.reading = nil
	r.then(b)
}
