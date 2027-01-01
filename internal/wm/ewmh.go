package wm

import (
	"image"
	"slices"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// This file is the talk with programs: their properties, and their messages.

var kinds = []string{"NORMAL", "DIALOG", "UTILITY", "TOOLBAR", "DOCK", "DESKTOP", "SPLASH", "NOTIFICATION", "MENU", "DROPDOWN_MENU",
	"POPUP_MENU", "TOOLTIP", "COMBO", "DND"}

func (w *wm) tellSupport() {
	var list []uint32
	for _, n := range []string{"SUPPORTED", "SUPPORTING_WM_CHECK", "CLIENT_LIST", "CLIENT_LIST_STACKING", "NUMBER_OF_DESKTOPS", "DESKTOP_GEOMETRY",
		"DESKTOP_VIEWPORT", "CURRENT_DESKTOP", "ACTIVE_WINDOW", "WORKAREA", "SHOWING_DESKTOP", "CLOSE_WINDOW", "MOVERESIZE_WINDOW",
		"RESTACK_WINDOW", "REQUEST_FRAME_EXTENTS", "FRAME_EXTENTS", "WM_MOVERESIZE", "WM_NAME", "WM_DESKTOP", "WM_WINDOW_TYPE", "WM_STATE",
		"WM_STATE_MODAL", "WM_STATE_STICKY", "WM_STATE_MAXIMIZED_VERT", "WM_STATE_MAXIMIZED_HORZ", "WM_STATE_SKIP_TASKBAR", "WM_STATE_SKIP_PAGER",
		"WM_STATE_HIDDEN", "WM_STATE_FULLSCREEN", "WM_STATE_ABOVE", "WM_STATE_BELOW", "WM_STATE_DEMANDS_ATTENTION", "WM_STATE_FOCUSED",
		"WM_ALLOWED_ACTIONS", "WM_STRUT", "WM_STRUT_PARTIAL", "WM_ICON", "WM_PING", "WM_USER_TIME"} {
		list = append(list, uint32(w.x.Atom("_NET_"+n)))
	}
	for _, k := range kinds {
		list = append(list, uint32(w.x.Atom("_NET_WM_WINDOW_TYPE_"+k)))
	}
	w.x.Set32(w.x.Root, "_NET_SUPPORTED", xproto.AtomAtom, append(list, w.actions...)...)
}

// tellScreen says how many desktops there are, and how large.
func (w *wm) tellScreen() {
	x, root := w.x, w.x.Root
	n := uint32(w.cfg.Desktops)
	set := func(name string, v ...uint32) { x.Set32(root, name, xproto.AtomCardinal, v...) }
	set("_NET_NUMBER_OF_DESKTOPS", n)
	set("_NET_CURRENT_DESKTOP", w.desktop)
	size := w.whole().Max
	set("_NET_DESKTOP_GEOMETRY", uint32(size.X), uint32(size.Y))
	set("_NET_DESKTOP_VIEWPORT", make([]uint32, 2*n)...)
	a := w.area(w.whole())
	set("_NET_WORKAREA", slices.Repeat([]uint32{uint32(a.Min.X), uint32(a.Min.Y), uint32(a.Dx()), uint32(a.Dy())}, int(n))...)
	if !w.showing {
		set("_NET_SHOWING_DESKTOP", 0)
	}
}

// states are the parts of _NET_WM_STATE that this program changes on request.
func (c *client) states() map[string]*bool {
	return map[string]*bool{"MODAL": &c.modal, "SKIP_TASKBAR": &c.skipBar, "SKIP_PAGER": &c.skipPager, "ABOVE": &c.above, "BELOW": &c.below,
		"DEMANDS_ATTENTION": &c.urgent, "STICKY": &c.sticky, "FULLSCREEN": &c.full, "MAXIMIZED_HORZ": &c.wide, "MAXIMIZED_VERT": &c.high}
}

func (w *wm) readState(c *client) {
	for _, v := range w.x.Prop32(c.win, "_NET_WM_STATE") {
		for name, p := range c.states() {
			if xproto.Atom(v) == w.x.Atom("_NET_WM_STATE_"+name) {
				*p = true
			}
		}
	}
	if c.fixedPlace() {
		c.full, c.wide, c.high = false, false, false
	}
}

// writeActions publishes which actions the window allows. A window that cannot change its size by its title
// buttons and menu lacks those actions.
func (w *wm) writeActions(c *client) {
	list := w.actions
	if c.limited() {
		omit := []xproto.Atom{w.x.Atom("_NET_WM_ACTION_MAXIMIZE_HORZ"), w.x.Atom("_NET_WM_ACTION_MAXIMIZE_VERT"), w.x.Atom("_NET_WM_ACTION_FULLSCREEN")}
		list = slices.DeleteFunc(slices.Clone(list), func(a uint32) bool { return slices.Contains(omit, xproto.Atom(a)) })
	}
	w.x.Set32(c.win, "_NET_WM_ALLOWED_ACTIONS", xproto.AtomAtom, list...)
}

func (w *wm) writeState(c *client) {
	var list []uint32
	add := func(name string) { list = append(list, uint32(w.x.Atom("_NET_WM_STATE_"+name))) }
	for name, p := range c.states() {
		if *p {
			add(name)
		}
	}
	if c.minimized {
		add("HIDDEN")
	}
	if c == w.active {
		add("FOCUSED")
	}
	slices.Sort(list)
	w.x.Set32(c.win, "_NET_WM_STATE", xproto.AtomAtom, list...)
	w.x.Set32(c.win, "_NET_WM_DESKTOP", xproto.AtomCardinal, c.desktop)
}

func (w *wm) readKind(c *client) {
	c.kind = "NORMAL"
	if c.parent != 0 {
		c.kind = "DIALOG"
	}
	for _, v := range w.x.Prop32(c.win, "_NET_WM_WINDOW_TYPE") {
		for _, k := range kinds {
			if xproto.Atom(v) == w.x.Atom("_NET_WM_WINDOW_TYPE_"+k) {
				c.kind = k
				return
			}
		}
	}
}

func (w *wm) readHints(c *client, urgent bool) {
	v := w.x.Prop32(c.win, "WM_HINTS")
	c.noInput = len(v) > 1 && v[0]&1 != 0 && v[1] == 0
	if urgent && len(v) > 0 && v[0]&(1<<8) != 0 {
		c.urgent = c != w.active
	}
}

func (w *wm) startsIconic(win xproto.Window) bool {
	v := w.x.Prop32(win, "WM_HINTS")
	return len(v) > 2 && v[0]&2 != 0 && v[2] == iconicState
}

func (w *wm) readProtocols(c *client) {
	c.takesFocus = w.x.HasAtom(c.win, "WM_PROTOCOLS", "WM_TAKE_FOCUS")
	c.deletes = w.x.HasAtom(c.win, "WM_PROTOCOLS", "WM_DELETE_WINDOW")
	c.pings = w.x.HasAtom(c.win, "WM_PROTOCOLS", "_NET_WM_PING")
}

func (w *wm) readStrut(c *client) {
	c.strut, c.hasStrut = readStrut(w.x.Prop32(c.win, "_NET_WM_STRUT_PARTIAL"), w.x.Prop32(c.win, "_NET_WM_STRUT"), w.whole().Max)
}

func (w *wm) parentOf(c *client) xproto.Window {
	v := w.x.Prop32(c.win, "WM_TRANSIENT_FOR")
	if len(v) == 0 || xproto.Window(v[0]) == w.x.Root || xproto.Window(v[0]) == c.win {
		return 0
	}
	return xproto.Window(v[0])
}

// wantsNoFrame reads the hints of Motif, which programs use to draw their own title.
func (w *wm) wantsNoFrame(win xproto.Window) bool {
	v := w.x.Prop32(win, "_MOTIF_WM_HINTS")
	const all, title = 1, 8
	return len(v) > 2 && v[0]&2 != 0 && v[2]&(all|title) == 0
}

func (w *wm) loadIcon(c *client) {
	const size = titleH - 8
	if c.icon = w.x.WindowIcon(c.win, size); c.icon == nil {
		name, class := w.x.Class(c.win)
		if class == "" {
			class = name
		}
		c.icon = ui.LetterIcon(w.fonts, class, size)
	}
}

func (w *wm) property(c *client, a xproto.Atom) {
	x := w.x
	switch a {
	case xproto.AtomWmName, x.Atom("_NET_WM_NAME"):
		if t := x.Title(c.win); t != c.title {
			c.title = t
			w.draw(c)
		}
	case xproto.AtomWmClass:
		w.readProgram(c)
		w.mapStreams()
		if c.shown {
			w.draw(c)
		}
	case xproto.AtomWmHints:
		was := c.urgent
		if w.readHints(c, true); c.urgent != was {
			w.writeState(c)
		}
	case xproto.AtomWmNormalHints:
		wasFixed, wasLimited := c.sizes.fixed(), c.limited()
		c.sizes = readSizes(x.Prop32(c.win, "WM_NORMAL_HINTS"))
		fixed, limited := c.sizes.fixed() != wasFixed, c.limited() != wasLimited
		if fixed {
			w.showGrip(c)
		}
		if limited {
			w.writeActions(c)
		}
		if fixed || limited {
			w.draw(c)
		}
	case xproto.AtomWmTransientFor:
		was := c.limited()
		c.parent = w.parentOf(c)
		if c.limited() != was {
			w.writeActions(c)
			w.draw(c)
		}
		w.stackChanged = true
	case x.Atom("WM_PROTOCOLS"):
		w.readProtocols(c)
	case x.Atom("_NET_WM_ICON"):
		w.loadIcon(c)
		w.draw(c)
	case x.Atom("_NET_WM_USER_TIME"):
		if v := x.Prop32(c.win, "_NET_WM_USER_TIME"); len(v) > 0 {
			c.userTime = v[0]
		}
	case x.Atom("_NET_WM_STRUT"), x.Atom("_NET_WM_STRUT_PARTIAL"):
		was, had := c.strut, c.hasStrut
		if w.readStrut(c); c.strut != was || c.hasStrut != had {
			w.relayout()
		}
	case x.Atom("_MOTIF_WM_HINTS"), x.Atom("_NET_WM_WINDOW_TYPE"):
		was, wasLimited := c.insets(), c.limited()
		c.plain = w.wantsNoFrame(c.win)
		if a == x.Atom("_NET_WM_WINDOW_TYPE") {
			w.readKind(c)
		}
		if in := c.insets(); in != was {
			if !c.large() { // the place of the frame stays
				at := was.outside(c.rect).Min.Add(image.Pt(in.left, in.top))
				c.rect = image.Rectangle{Min: at, Max: at.Add(c.rect.Size())}
			}
			w.layout(c)
			w.reshape(c)
		}
		if c.limited() != wasLimited {
			w.writeActions(c)
			w.draw(c)
		}
		w.stackChanged = true
	}
}

func (w *wm) configureRequest(e xproto.ConfigureRequestEvent) {
	c := w.wins[e.Window]
	if c == nil {
		var v []uint32
		for _, f := range []struct {
			bit uint16
			val uint32
		}{{xproto.ConfigWindowX, uint32(e.X)}, {xproto.ConfigWindowY, uint32(e.Y)}, {xproto.ConfigWindowWidth, uint32(e.Width)},
			{xproto.ConfigWindowHeight, uint32(e.Height)}, {xproto.ConfigWindowBorderWidth, uint32(e.BorderWidth)},
			{xproto.ConfigWindowSibling, uint32(e.Sibling)}, {xproto.ConfigWindowStackMode, uint32(e.StackMode)}} {
			if e.ValueMask&f.bit != 0 {
				v = append(v, f.val)
			}
		}
		xproto.ConfigureWindow(w.x.Conn, e.Window, e.ValueMask, v)
		return
	}
	if e.ValueMask&xproto.ConfigWindowStackMode != 0 {
		switch e.StackMode {
		case xproto.StackModeBelow:
			w.lower(c)
		case xproto.StackModeAbove: // others may not cover what is used now
			if w.active == nil || w.ancestor(w.active) == w.ancestor(c) || c.fixedPlace() {
				w.raise(c)
			}
		}
	}
	r := c.rect
	off := settle(image.Point{}, r.Size(), c.in, c.sizes.gravity).Min
	at, size := r.Min.Sub(off), r.Size()
	if e.ValueMask&xproto.ConfigWindowX != 0 {
		at.X = int(e.X)
	}
	if e.ValueMask&xproto.ConfigWindowY != 0 {
		at.Y = int(e.Y)
	}
	if e.ValueMask&xproto.ConfigWindowWidth != 0 {
		size.X = int(e.Width)
	}
	if e.ValueMask&xproto.ConfigWindowHeight != 0 {
		size.Y = int(e.Height)
	}
	w.wish(c, settle(at, size, c.in, c.sizes.gravity))
}

// wish is a place that a program asks for.
func (w *wm) wish(c *client, r image.Rectangle) {
	if c.large() || r == c.rect || w.drag != nil && w.drag.c == c {
		w.tellPlace(c)
		return
	}
	c.rect = r
	w.layout(c)
}

func (w *wm) message(e xproto.ClientMessageEvent) {
	if e.Format != 32 {
		return
	}
	x, d := w.x, e.Data.Data32
	switch e.Type {
	case x.Atom("_NET_CURRENT_DESKTOP"):
		w.goTo(d[0])
		return
	case x.Atom("_NET_NUMBER_OF_DESKTOPS"):
		if d[0] >= 1 && d[0] <= 16 {
			cfg := *w.cfg
			cfg.Desktops = int(d[0])
			w.apply(&cfg)
		}
		return
	case x.Atom("_NET_SHOWING_DESKTOP"):
		w.show(d[0] != 0)
		return
	case x.Atom("_NET_REQUEST_FRAME_EXTENTS"):
		in := inset{1, 1, titleH + 1, 1}
		if w.wantsNoFrame(e.Window) {
			in = inset{}
		}
		if w.wins[e.Window] == nil {
			x.Set32(e.Window, "_NET_FRAME_EXTENTS", xproto.AtomCardinal, uint32(in.left), uint32(in.right), uint32(in.top), uint32(in.bottom))
		}
		return
	case x.Atom("WM_PROTOCOLS"):
		if c := w.wins[xproto.Window(d[2])]; c != nil && xproto.Atom(d[0]) == x.Atom("_NET_WM_PING") {
			w.answered(c)
		}
		return
	}
	c := w.wins[e.Window]
	if c == nil {
		return
	}
	const fromProgram = 1
	switch e.Type {
	case x.Atom("_NET_ACTIVE_WINDOW"):
		if a := w.active; d[0] == fromProgram && a != nil && a != c && d[1] != 0 && later(a.userTime, d[1]) && w.ancestor(a) != w.ancestor(c) {
			w.demand(c)
			return
		}
		w.activate(c)
	case x.Atom("_NET_CLOSE_WINDOW"):
		w.close(c)
	case x.Atom("WM_CHANGE_STATE"):
		if d[0] == iconicState {
			w.minimize(c)
		}
	case x.Atom("_NET_WM_DESKTOP"):
		w.send(c, d[0])
	case x.Atom("_NET_WM_STATE"):
		w.changeState(c, d[0], xproto.Atom(d[1]), xproto.Atom(d[2]))
	case x.Atom("_NET_MOVERESIZE_WINDOW"):
		r := c.rect
		at, size := r.Min.Sub(image.Pt(c.in.left, c.in.top)), r.Size()
		for i, p := range []*int{&at.X, &at.Y, &size.X, &size.Y} {
			if d[0]&(1<<(8+i)) != 0 {
				*p = int(int32(d[i+1]))
			}
		}
		g := d[0] & 0xff
		if g == 0 {
			g = c.sizes.gravity
		}
		w.wish(c, settle(at, image.Pt(max(1, size.X), max(1, size.Y)), c.in, g))
	case x.Atom("_NET_RESTACK_WINDOW"):
		if d[2] == xproto.StackModeBelow {
			w.lower(c)
		} else if d[2] == xproto.StackModeAbove {
			w.raise(c)
		}
	case x.Atom("_NET_WM_MOVERESIZE"):
		w.dragAsked(c, image.Pt(int(int32(d[0])), int(int32(d[1]))), d[2])
	}
}

func (w *wm) changeState(c *client, action uint32, atoms ...xproto.Atom) {
	const add, toggle = 1, 2
	wide, high, full, sticky := c.wide, c.high, c.full, c.sticky
	next := map[string]bool{}
	allOn := true
	for name, p := range c.states() {
		for _, a := range atoms {
			if a != 0 && a == w.x.Atom("_NET_WM_STATE_"+name) {
				next[name] = action == add
				allOn = allOn && *p
			}
		}
	}
	for name := range next {
		if action == toggle {
			next[name] = !allOn // two at once stay together
		}
		switch name {
		case "MAXIMIZED_HORZ":
			wide = next[name]
		case "MAXIMIZED_VERT":
			high = next[name]
		case "FULLSCREEN":
			full = next[name]
		case "STICKY":
			sticky = next[name]
		default:
			*c.states()[name] = next[name]
		}
	}
	if next["ABOVE"] {
		c.below = false
	} else if next["BELOW"] {
		c.above = false
	}
	if c == w.active {
		c.urgent = false
	}
	if (wide != c.wide || high != c.high || full != c.full) && !c.fixedPlace() {
		w.change(c, func() {
			c.wide, c.high, c.full = wide, high, full
			if wide || high {
				c.tile = free
			}
		})
	}
	if sticky != c.sticky {
		d := w.desktop
		if sticky {
			d = everyone
		}
		w.send(c, d)
	}
	w.stackChanged = true
	w.writeState(c)
}
