package ui

import (
	"image"
	"net/url"
	"os"
	"strings"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

// URIList writes paths like programs exchange them.
func URIList(paths []string) []byte {
	var b strings.Builder
	for _, p := range paths {
		b.WriteString((&url.URL{Scheme: "file", Path: p}).String() + "\r\n")
	}
	return []byte(b.String())
}

// Paths reads the files of this computer from a list of addresses, one per line.
func Paths(b []byte) (list []string) {
	host, _ := os.Hostname()
	for _, l := range strings.FieldsFunc(string(b), func(r rune) bool { return r == '\r' || r == '\n' || r == 0 }) {
		if strings.HasPrefix(l, "#") {
			continue
		}
		u, err := url.Parse(l)
		if err == nil && u.Scheme == "file" && (u.Host == "" || u.Host == "localhost" || u.Host == host) && strings.HasPrefix(u.Path, "/") {
			list = append(list, u.Path)
		}
	}
	return list
}

// Drag moves files between windows, ours and those of others, with the XDND protocol.
type Drag struct {
	x   *X
	win xproto.Window

	// Over tells where a drop would go: at a point of the window it reports whether
	// files can be dropped, and with copied=true that they would not be moved.
	Over func(at image.Point, offered string) (ok, copied bool)
	// Drop gets the files. at is where they were dropped.
	Drop func(paths []string, at image.Point, offered string)
	Gone func() // the pointer has left; may be nil

	// what comes to us
	from    xproto.Window
	at      image.Point
	action  string
	hasURIs bool

	// what we give away
	paths    []string
	target   xproto.Window
	accepted bool
	asked    bool // an answer to the last position is missing
	pending  *image.Point
	dropped  bool
	released bool // the button is up, but the target has not answered yet
	shift    uint16
}

const dndVersion = 5

func NewDrag(x *X, w xproto.Window) *Drag {
	x.Set32(w, "XdndAware", xproto.AtomAtom, dndVersion)
	return &Drag{x: x, win: w}
}

func (d *Drag) send(to xproto.Window, name string, data ...uint32) {
	data = append(data, make([]uint32, 5-len(data))...)
	ev := xproto.ClientMessageEvent{Format: 32, Window: to, Type: d.x.Atom(name), Data: xproto.ClientMessageDataUnionData32New(data)}
	xproto.SendEvent(d.x.Conn, false, to, 0, string(ev.Bytes()))
}

// Start begins to drag files. The button must be down.
func (d *Drag) Start(paths []string, t xproto.Timestamp) bool {
	xproto.SetSelectionOwner(d.x.Conn, d.win, d.x.Atom("XdndSelection"), t)
	g, err := xproto.GrabPointer(d.x.Conn, false, d.win, xproto.EventMaskButtonRelease|xproto.EventMaskPointerMotion,
		xproto.GrabModeAsync, xproto.GrabModeAsync, 0, 0, t).Reply()
	if err != nil || g.Status != xproto.GrabStatusSuccess {
		return false
	}
	xproto.GrabKeyboard(d.x.Conn, false, d.win, t, xproto.GrabModeAsync, xproto.GrabModeAsync).Reply()
	d.paths, d.target, d.accepted, d.asked, d.pending, d.dropped, d.released = paths, 0, false, false, nil, false, false
	return true
}

// Active reports whether our files are being dragged.
func (d *Drag) Active() bool { return d.paths != nil && !d.dropped && !d.released }

func (d *Drag) offer() uint32 {
	if d.shift&xproto.ModMaskControl != 0 {
		return uint32(d.x.Atom("XdndActionCopy"))
	}
	return uint32(d.x.Atom("XdndActionMove"))
}

// under finds the window below the pointer that understands drags.
func (d *Drag) under(p image.Point) xproto.Window {
	w := d.x.Root
	for range 12 {
		r, err := xproto.TranslateCoordinates(d.x.Conn, d.x.Root, w, int16(p.X), int16(p.Y)).Reply()
		if err != nil || r.Child == 0 {
			return 0
		}
		w = r.Child
		if v := d.x.Prop32(w, "XdndAware"); len(v) > 0 && v[0] >= 3 {
			return w
		}
	}
	return 0
}

// Motion follows the pointer. p is on the screen.
func (d *Drag) Motion(p image.Point, state uint16, t xproto.Timestamp) {
	d.shift = state
	w := d.under(p)
	if w != d.target {
		if d.target != 0 {
			d.send(d.target, "XdndLeave", uint32(d.win))
		}
		d.target, d.accepted, d.asked, d.pending = w, false, false, nil
		if w != 0 {
			d.send(w, "XdndEnter", uint32(d.win), dndVersion<<24, uint32(d.x.Atom("text/uri-list")), uint32(d.x.Atom("UTF8_STRING")))
		}
	}
	if w == 0 {
		return
	}
	if d.asked { // one question at a time
		d.pending = &p
		return
	}
	d.position(p, t)
}

func (d *Drag) position(p image.Point, t xproto.Timestamp) {
	d.asked, d.pending = true, nil
	d.send(d.target, "XdndPosition", uint32(d.win), 0, uint32(p.X)<<16|uint32(p.Y)&0xffff, uint32(t), d.offer())
}

// Release drops the files, or gives up if nobody wants them.
func (d *Drag) Release(t xproto.Timestamp) {
	d.ungrab()
	if d.target != 0 && d.asked {
		d.released = true
		return
	}
	d.finish(t)
}

func (d *Drag) finish(t xproto.Timestamp) {
	d.released = false
	if d.target != 0 && d.accepted {
		d.dropped = true
		d.send(d.target, "XdndDrop", uint32(d.win), 0, uint32(t))
		return
	}
	d.Cancel()
}

func (d *Drag) Cancel() {
	if d.paths == nil {
		return
	}
	d.ungrab()
	if d.target != 0 && !d.dropped {
		d.send(d.target, "XdndLeave", uint32(d.win))
	}
	d.paths, d.target = nil, 0
}

func (d *Drag) ungrab() {
	xproto.UngrabPointer(d.x.Conn, 0)
	xproto.UngrabKeyboard(d.x.Conn, 0)
}

func (d *Drag) local(root uint32) image.Point {
	r, err := xproto.TranslateCoordinates(d.x.Conn, d.x.Root, d.win, int16(root>>16), int16(root)).Reply()
	if err != nil {
		return image.Pt(-1, -1)
	}
	return image.Pt(int(r.DstX), int(r.DstY))
}

// Handle reports whether the event was about a drag.
func (d *Drag) Handle(ev xgb.Event) bool {
	switch e := ev.(type) {
	case xproto.SelectionRequestEvent:
		if e.Selection != d.x.Atom("XdndSelection") {
			return false
		}
		prop := e.Property
		switch e.Target {
		case d.x.Atom("text/uri-list"), d.x.Atom("UTF8_STRING"), d.x.Atom("text/plain"):
			b := URIList(d.paths)
			if e.Target != d.x.Atom("text/uri-list") {
				b = []byte(strings.Join(d.paths, "\n"))
			}
			if len(b) > 200<<10 {
				prop = 0
				break
			}
			xproto.ChangeProperty(d.x.Conn, xproto.PropModeReplace, e.Requestor, prop, e.Target, 8, uint32(len(b)), b)
		default:
			prop = 0
		}
		n := xproto.SelectionNotifyEvent{Time: e.Time, Requestor: e.Requestor, Selection: e.Selection, Target: e.Target, Property: prop}
		xproto.SendEvent(d.x.Conn, false, e.Requestor, 0, string(n.Bytes()))
		return true
	case xproto.SelectionNotifyEvent:
		if e.Selection != d.x.Atom("XdndSelection") {
			return false
		}
		var paths []string
		if e.Property != 0 {
			paths = Paths(d.x.Prop(d.win, "AURA_DROP", 1<<20))
			xproto.DeleteProperty(d.x.Conn, d.win, d.x.Atom("AURA_DROP"))
		}
		ok := uint32(0)
		if len(paths) > 0 {
			ok = 1
		}
		_, copied := d.Over(d.at, d.action)
		d.send(d.from, "XdndFinished", uint32(d.win), ok, d.actionAtom(copied))
		d.from = 0
		if ok == 1 {
			d.Drop(paths, d.at, d.action)
		}
		return true
	case xproto.ClientMessageEvent:
		return d.message(e)
	}
	return false
}

// actionAtom says what we do with the files. We move them ourselves, so the source must never delete them.
func (d *Drag) actionAtom(copied bool) uint32 {
	if copied {
		return uint32(d.x.Atom("XdndActionCopy"))
	}
	return uint32(d.x.Atom("XdndActionPrivate"))
}

func (d *Drag) message(e xproto.ClientMessageEvent) bool {
	if e.Format != 32 {
		return false
	}
	v := e.Data.Data32
	src := xproto.Window(v[0])
	switch e.Type {
	case d.x.Atom("XdndEnter"):
		d.from, d.hasURIs = src, false
		types := v[2:5]
		if v[1]&1 != 0 {
			types = d.x.Prop32(src, "XdndTypeList")
		}
		for _, t := range types {
			d.hasURIs = d.hasURIs || xproto.Atom(t) == d.x.Atom("text/uri-list")
		}
	case d.x.Atom("XdndPosition"):
		if src != d.from {
			return true
		}
		d.at = d.local(v[2])
		d.action = "copy"
		if xproto.Atom(v[4]) == d.x.Atom("XdndActionMove") {
			d.action = "move"
		}
		ok, copied := false, false
		if d.hasURIs {
			ok, copied = d.Over(d.at, d.action)
		}
		if ok {
			d.send(src, "XdndStatus", uint32(d.win), 3, 0, 0, d.actionAtom(copied))
		} else {
			d.send(src, "XdndStatus", uint32(d.win), 2)
		}
	case d.x.Atom("XdndLeave"):
		if src == d.from {
			d.from = 0
			if d.Gone != nil {
				d.Gone()
			}
		}
	case d.x.Atom("XdndDrop"):
		if src != d.from {
			return true
		}
		if ok, _ := d.Over(d.at, d.action); !ok || !d.hasURIs {
			d.send(src, "XdndFinished", uint32(d.win), 0)
			d.from = 0
			return true
		}
		xproto.ConvertSelection(d.x.Conn, d.win, d.x.Atom("XdndSelection"), d.x.Atom("text/uri-list"), d.x.Atom("AURA_DROP"), xproto.Timestamp(v[2]))
	case d.x.Atom("XdndStatus"):
		if src == d.target && d.paths != nil && !d.dropped {
			d.accepted, d.asked = v[1]&1 != 0, false
			if d.pending != nil {
				d.position(*d.pending, 0)
			} else if d.released {
				d.finish(0)
			}
		}
	case d.x.Atom("XdndFinished"):
		if src == d.target {
			d.paths, d.target, d.dropped = nil, 0, false
		}
	default:
		return false
	}
	return true
}
