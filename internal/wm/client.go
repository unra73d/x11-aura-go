package wm

import (
	"image"
	"math"
	"slices"
	"time"

	"github.com/jezek/xgb/shape"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/frame"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const (
	titleH   = 28
	coverFor = 500 * time.Millisecond // enough for a slow program to draw itself
	everyone = math.MaxUint32         // the desktop of windows that are on all
	backProp = "_AURA_WM_BACK"        // keeps the size before maximizing for the next copy of this program
)

// client is a window of a program.
type client struct {
	win, frame, grip xproto.Window // the grip is invisible, below the frame and a little larger
	gc               xproto.Gcontext
	depth            byte

	rect image.Rectangle // of the program's window, on the screen
	back image.Rectangle // the same, before it was maximized
	sent image.Rectangle // the frame as the X server knows it
	in   inset

	title      string
	icon       *image.RGBA
	kind       string // the EWMH type
	desktop    uint32
	sizes      sizes
	parent     xproto.Window // the window that this one belongs to
	pid        int           // the process that owns the window, from the X server
	program    programID     // the program that its WM_CLASS belongs to
	programSeq int           // the last lookup for its WM_CLASS

	wide, high, full             bool // maximized, or over the whole screen
	above, below, sticky, modal  bool
	skipBar, skipPager, urgent   bool
	minimized, shown             bool
	tile                         tile
	plain                        bool // the program wants no frame
	shaped                       bool
	noInput, takesFocus, deletes bool
	pings                        bool
	strut                        strut
	hasStrut                     bool
	userTime                     uint32
	hideSeq                      uint16 // the number of our last request to unmap it
	reparentSeq                  uint16 // the number of the request that put it into the frame
	wasMapped                    bool   // then, so that request has unmapped it for a moment

	over    button
	pressed button
	closeAt time.Time // when it was asked to close, until it answers
	hung    bool
}

func (c *client) fixedPlace() bool { return c.kind == "DOCK" || c.kind == "DESKTOP" }

// limited reports whether the window does not change its size by its title buttons and menu.
func (c *client) limited() bool { return c.sizes.fixed() || c.kind == "DIALOG" && c.parent != 0 }

func (c *client) framed() bool {
	switch c.kind {
	case "NORMAL", "DIALOG", "UTILITY", "TOOLBAR":
		return !c.plain && !c.full
	}
	return false
}

func (c *client) focusable() bool {
	return (!c.noInput || c.takesFocus) && c.kind != "DOCK" && c.kind != "SPLASH" && c.kind != "NOTIFICATION" && c.kind != "DESKTOP"
}

func (c *client) maximized() bool { return c.wide && c.high }

// large means that the program does not choose the size.
func (c *client) large() bool { return c.wide || c.high || c.full || c.tile != free }

func (c *client) insets() inset {
	switch {
	case !c.framed():
		return inset{}
	case c.maximized():
		return inset{top: titleH}
	}
	return inset{1, 1, titleH + 1, 1}
}

func (c *client) outer() image.Rectangle { return c.in.outside(c.rect) }

// manage takes a window over. An existing one was there before this program.
func (w *wm) manage(win xproto.Window, existing bool) {
	x := w.x
	attrs, err := xproto.GetWindowAttributes(x.Conn, win).Reply()
	if err != nil || attrs.OverrideRedirect || attrs.Class == xproto.WindowClassInputOnly {
		return
	}
	state := x.Prop32(win, "WM_STATE")
	iconic := len(state) > 0 && state[0] == iconicState
	if existing && attrs.MapState == xproto.MapStateUnmapped && !iconic {
		return
	}
	g, err := xproto.GetGeometry(x.Conn, xproto.Drawable(win)).Reply()
	if err != nil {
		return
	}
	c := &client{win: win, depth: g.Depth, rect: image.Rect(0, 0, int(g.Width), int(g.Height)).Add(image.Pt(int(g.X), int(g.Y)))}
	xproto.ChangeWindowAttributes(x.Conn, win, xproto.CwEventMask, []uint32{xproto.EventMaskPropertyChange | xproto.EventMaskFocusChange})
	xproto.ChangeSaveSet(x.Conn, xproto.SetModeInsert, win)
	w.wins[win] = c
	c.title = x.Title(win)
	c.parent = w.parentOf(c)
	c.pid = x.PID(win)
	w.readProgram(c)
	w.readKind(c)
	w.readHints(c, !existing)
	w.readProtocols(c)
	c.plain = w.wantsNoFrame(win)
	c.sizes = readSizes(x.Prop32(win, "WM_NORMAL_HINTS"))
	w.readStrut(c)
	if v := x.Prop32(win, "_NET_WM_USER_TIME"); len(v) > 0 {
		c.userTime = v[0]
	}
	if w.hasShape {
		shape.SelectInput(x.Conn, win, true)
		if r, err := shape.QueryExtents(x.Conn, win).Reply(); err == nil {
			c.shaped = r.BoundingShaped
		}
	}
	w.readState(c)
	if !existing && !iconic {
		c.minimized = len(x.Prop32(win, "WM_HINTS")) > 2 && w.startsIconic(win)
	} else {
		c.minimized = iconic
	}

	c.desktop = w.desktop
	if v := x.Prop32(win, "_NET_WM_DESKTOP"); len(v) > 0 && (v[0] == everyone || int(v[0]) < w.cfg.Desktops) {
		c.desktop = v[0]
	} else if p := w.wins[c.parent]; p != nil {
		c.desktop = p.desktop
	}
	if c.sticky || c.fixedPlace() {
		c.desktop = everyone
	}
	if v := x.Prop32(win, backProp); existing && len(v) == 5 {
		at := image.Pt(int(int32(v[0])), int(int32(v[1])))
		c.back, c.tile = image.Rectangle{Min: at, Max: at.Add(image.Pt(int(v[2]), int(v[3])))}, tile(min(v[4], uint32(bottomRight)))
	}

	if !existing && !c.minimized && c.focusable() && !c.fixedPlace() {
		w.show(false) // or a program started from the bare desktop would stay hidden
	}
	w.makeFrame(c, attrs)
	w.clients = append(w.clients, c)
	w.stack = append(w.stack, c)
	w.recent = append(w.recent, c)
	w.place(c, existing)
	w.loadIcon(c)
	w.layout(c)
	w.reshape(c)
	w.writeState(c)
	w.writeActions(c)
	if c.hasStrut {
		w.relayout()
	}
	w.listsChanged = true
	w.mapStreams()
	w.refresh()
	if existing || !c.focusable() || c.minimized || !w.visible(c) {
		return
	}
	a := w.active
	if a != nil && c.parent != a.win && (c.userTime == 0 && len(x.Prop32(win, "_NET_WM_USER_TIME")) > 0 || c.userTime != 0 && later(a.userTime, c.userTime)) {
		w.demand(c) // the person has done something else since this program was started
		return
	}
	w.focus(c)
}

// later compares times of the X server, which start again after 49 days.
func later(a, b uint32) bool { return int32(a-b) > 0 }

func (w *wm) makeFrame(c *client, attrs *xproto.GetWindowAttributesReply) {
	x := w.x
	s := xproto.Setup(x.Conn).DefaultScreen(x.Conn)
	visual, depth := s.RootVisual, s.RootDepth
	cmap := s.DefaultColormap
	if c.depth == 32 { // or what is behind the window could not shine through
		visual, depth = attrs.Visual, 32
		cmap, _ = xproto.NewColormapId(x.Conn)
		xproto.CreateColormap(x.Conn, xproto.ColormapAllocNone, cmap, x.Root, visual)
	}
	c.depth = depth
	c.frame, _ = xproto.NewWindowId(x.Conn)
	const mask = xproto.EventMaskSubstructureRedirect | xproto.EventMaskSubstructureNotify | xproto.EventMaskButtonPress |
		xproto.EventMaskButtonRelease | xproto.EventMaskPointerMotion | xproto.EventMaskLeaveWindow | xproto.EventMaskExposure
	xproto.CreateWindow(x.Conn, depth, c.frame, x.Root, 0, 0, 1, 1, 0, xproto.WindowClassInputOutput, visual,
		xproto.CwBackPixel|xproto.CwBorderPixel|xproto.CwBitGravity|xproto.CwOverrideRedirect|xproto.CwEventMask|xproto.CwColormap,
		[]uint32{0, 0, xproto.GravityNorthWest, 1, mask, uint32(cmap)}) // with the gravity the title does not blink
	if c.depth == 32 {
		xproto.FreeColormap(x.Conn, cmap)
	}
	c.gc, _ = xproto.NewGcontextId(x.Conn)
	xproto.CreateGC(x.Conn, c.gc, xproto.Drawable(c.frame), 0, nil)
	c.grip, _ = xproto.NewWindowId(x.Conn)
	xproto.CreateWindow(x.Conn, 0, c.grip, x.Root, 0, 0, 1, 1, 0, xproto.WindowClassInputOnly, 0,
		xproto.CwOverrideRedirect|xproto.CwEventMask, []uint32{1, xproto.EventMaskButtonPress | xproto.EventMaskPointerMotion})
	w.frames[c.frame], w.frames[c.grip] = c, c
	xproto.ConfigureWindow(x.Conn, c.win, xproto.ConfigWindowBorderWidth, []uint32{0})
	c.wasMapped = attrs.MapState != xproto.MapStateUnmapped
	c.reparentSeq = xproto.ReparentWindow(x.Conn, c.win, c.frame, 0, 0).Sequence
	w.grabMouse(c)
	w.grabClick(c, true)
}

// withdrawn reports whether an UnmapNotify means that the program has taken its window back. at is the window
// that the event was told to.
func (c *client) withdrawn(at, root xproto.Window, seq uint16) bool {
	// A window that we have hidden is unmapped already, so its program can only tell the root (ICCCM 4.1.4).
	// The first change of the parent is told there too, and must not count.
	if at == root {
		return !c.shown && !(c.wasMapped && seq == c.reparentSeq)
	}
	return at == c.frame && seq != c.hideSeq // our own requests are known by their number
}

// unmanage lets a window go. A gone one does not exist any more, or has a new parent.
func (w *wm) unmanage(c *client, gone bool) {
	x := w.x
	if w.drag != nil && w.drag.c == c {
		w.endDrag(false)
	}
	w.uncover(c)
	delete(w.wins, c.win)
	delete(w.frames, c.frame)
	delete(w.frames, c.grip)
	if !gone {
		xproto.ChangeWindowAttributes(x.Conn, c.win, xproto.CwEventMask, []uint32{0})
		if w.hasShape {
			shape.SelectInput(x.Conn, c.win, false)
		}
		for _, p := range []string{"WM_STATE", "_NET_WM_STATE", "_NET_WM_DESKTOP", "_NET_FRAME_EXTENTS", backProp} {
			xproto.DeleteProperty(x.Conn, c.win, x.Atom(p))
		}
		at := c.outer().Min
		xproto.ReparentWindow(x.Conn, c.win, x.Root, int16(at.X), int16(at.Y))
		xproto.ChangeSaveSet(x.Conn, xproto.SetModeDelete, c.win)
	}
	xproto.FreeGC(x.Conn, c.gc)
	xproto.DestroyWindow(x.Conn, c.frame)
	xproto.DestroyWindow(x.Conn, c.grip)
	is := func(o *client) bool { return o == c }
	w.clients, w.stack = slices.DeleteFunc(w.clients, is), slices.DeleteFunc(w.stack, is)
	w.recent, w.closing = slices.DeleteFunc(w.recent, is), slices.DeleteFunc(w.closing, is)
	w.listsChanged = true
	w.mapStreams()
	if w.taking == c {
		w.taking = nil
	}
	if c.hasStrut {
		w.relayout()
	}
	if w.active == c {
		w.active = nil
		if p := w.wins[c.parent]; p != nil && w.visible(p) && p.focusable() {
			w.focus(p)
		} else {
			w.focusLast()
		}
	}
}

// place chooses where a new window is.
func (w *wm) place(c *client, existing bool) {
	c.in = c.insets()
	s := c.sizes
	switch {
	case existing: // it stays where it is
	case c.fixedPlace() || s.flags&hasUserPlace != 0 || s.flags&hasPlace != 0 && c.rect.Min != (image.Point{}):
		c.rect = settle(c.rect.Min, c.rect.Size(), c.in, s.gravity)
	default:
		m := w.area(w.pointerMonitor())
		around := c.in.left + c.in.right
		tall := c.in.top + c.in.bottom
		size := s.fit(image.Pt(min(c.rect.Dx(), m.Dx()-around), min(c.rect.Dy(), m.Dy()-tall)))
		outer := size.Add(image.Pt(around, tall))
		var at image.Point
		if p := w.wins[c.parent]; p != nil && w.visible(p) {
			o := p.outer()
			at = o.Min.Add(image.Pt((o.Dx()-outer.X)/2, (o.Dy()-outer.Y)/2))
		} else if c.kind == "SPLASH" || c.kind == "DIALOG" {
			at = m.Min.Add(image.Pt((m.Dx()-outer.X)/2, (m.Dy()-outer.Y)/2))
		} else {
			var others []image.Rectangle
			for _, o := range w.clients {
				if o != c && w.visible(o) && !o.fixedPlace() && !o.maximized() && !o.full {
					others = append(others, o.outer())
				}
			}
			at = roomFor(outer, m, others)
		}
		c.rect = c.in.inside(image.Rectangle{Min: at, Max: at.Add(outer)})
	}
	if !c.fixedPlace() && c.kind != "SPLASH" {
		var areas []image.Rectangle
		for _, m := range w.monitors {
			areas = append(areas, w.area(m))
		}
		c.rect = c.in.inside(reachable(c.outer(), areas))
	}
	if c.back.Empty() {
		c.back = c.rect
	}
}

// layout puts the window where its state wants it.
func (w *wm) layout(c *client) {
	x := w.x
	c.in = c.insets()
	if c.large() {
		m := w.monitorOf(c.rect)
		switch {
		case c.full:
			c.rect = m
		default:
			a := w.area(m)
			r := c.in.outside(c.back)
			if c.tile != free {
				r = c.tile.in(a)
			}
			if c.wide {
				r.Min.X, r.Max.X = a.Min.X, a.Max.X
			}
			if c.high {
				r.Min.Y, r.Max.Y = a.Min.Y, a.Max.Y
			}
			c.rect = c.in.inside(r)
		}
	}
	c.rect = bounded(c.rect)
	o := c.outer()
	if c.framed() { // new parts show the colour of the title until they are drawn
		xproto.ChangeWindowAttributes(x.Conn, c.frame, xproto.CwBackPixel, []uint32{pixel(w.titleColor(c))})
	} else {
		xproto.ChangeWindowAttributes(x.Conn, c.frame, xproto.CwBackPixel, []uint32{0})
	}
	if o.Size() != c.sent.Size() && !c.sent.Empty() || w.backed == c {
		w.cover(c)
	}
	x.Move(c.frame, o)
	x.Move(c.win, image.Rectangle{Min: image.Pt(c.in.left, c.in.top), Max: image.Pt(c.in.left, c.in.top).Add(c.rect.Size())})
	x.Move(c.grip, o.Inset(-gripWidth))
	x.Set32(c.win, "_NET_FRAME_EXTENTS", xproto.AtomCardinal, uint32(c.in.left), uint32(c.in.right), uint32(c.in.top), uint32(c.in.bottom))
	w.tellPlace(c)
	if o.Size() != c.sent.Size() {
		if c.shaped {
			w.reshape(c)
		}
		w.draw(c)
	}
	c.sent = o
	w.showGrip(c)
	if c.large() {
		b := c.back
		x.Set32(c.win, backProp, xproto.AtomCardinal, uint32(b.Min.X), uint32(b.Min.Y), uint32(b.Dx()), uint32(b.Dy()), uint32(c.tile))
	} else {
		xproto.DeleteProperty(x.Conn, c.win, x.Atom(backProp))
	}
}

// cover puts a plain window right below one whose size changes. Many programs have windows with transparency, and
// new parts of them are clear until the program has drawn there: other windows would be seen through them.
func (w *wm) cover(c *client) {
	if !c.shown || !c.framed() || c.shaped || c.depth != 32 {
		w.uncover(c)
		return
	}
	o, conn := c.outer(), w.x.Conn
	xproto.ChangeWindowAttributes(conn, w.back, xproto.CwBackPixel, []uint32{pixel(solid(w.cfg.Theme))})
	xproto.ConfigureWindow(conn, w.back, xproto.ConfigWindowX|xproto.ConfigWindowY|xproto.ConfigWindowWidth|xproto.ConfigWindowHeight|
		xproto.ConfigWindowSibling|xproto.ConfigWindowStackMode,
		[]uint32{uint32(o.Min.X), uint32(o.Min.Y), uint32(o.Dx()), uint32(o.Dy()), uint32(c.frame), xproto.StackModeBelow})
	if w.backed == nil {
		xproto.MapWindow(conn, w.back)
	}
	w.backed = c
	w.calm.Reset(coverFor)
}

// uncover ends that, if it is for this window.
func (w *wm) uncover(c *client) {
	if c != nil && w.backed == c {
		w.backed = nil
		xproto.UnmapWindow(w.x.Conn, w.back)
	}
}

// tellPlace says where the window is on the screen, since the program only sees its place in the frame.
func (w *wm) tellPlace(c *client) {
	ev := xproto.ConfigureNotifyEvent{Event: c.win, Window: c.win, X: int16(c.rect.Min.X), Y: int16(c.rect.Min.Y),
		Width: uint16(c.rect.Dx()), Height: uint16(c.rect.Dy())}
	xproto.SendEvent(w.x.Conn, false, c.win, xproto.EventMaskStructureNotify, string(ev.Bytes()))
}

func (w *wm) showGrip(c *client) {
	if c.shown && c.framed() && !c.maximized() && !c.sizes.fixed() {
		xproto.MapWindow(w.x.Conn, c.grip)
	} else {
		xproto.UnmapWindow(w.x.Conn, c.grip)
	}
}

// reshape gives the frame the outline of a window that is not a rectangle.
func (w *wm) reshape(c *client) {
	if !w.hasShape {
		return
	}
	if !c.shaped {
		shape.Mask(w.x.Conn, shape.SoSet, shape.SkBounding, c.frame, 0, 0, 0)
		return
	}
	var title []xproto.Rectangle
	if c.framed() {
		title = append(title, xproto.Rectangle{Width: uint16(c.outer().Dx()), Height: uint16(c.in.top)})
	}
	shape.Rectangles(w.x.Conn, shape.SoSet, shape.SkBounding, xproto.ClipOrderingUnsorted, c.frame, 0, 0, title)
	shape.Combine(w.x.Conn, shape.SoUnion, shape.SkBounding, shape.SkBounding, c.frame, int16(c.in.left), int16(c.in.top), c.win)
}

// --- drawing ---

type button int

const (
	noButton button = iota
	soundButton
	microphoneButton
	menuButton
	minimizeButton
	maximizeButton
	closeButton
)

const (
	buttonW = 30
	namePx  = 13
)

func pixel(c interface{ RGBA() (r, g, b, a uint32) }) uint32 {
	r, g, b, _ := c.RGBA()
	return 0xff000000 | r>>8<<16 | g>>8<<8 | b>>8
}

func (w *wm) buttons(c *client) []button {
	list := w.audioButtons(c)
	if c.limited() {
		return append(list, menuButton, closeButton)
	}
	return append(list, menuButton, minimizeButton, maximizeButton, closeButton)
}

// buttonAt finds the button at a place in the frame.
func (w *wm) buttonAt(c *client, p image.Point) button {
	if !c.framed() || p.Y < 0 || p.Y >= c.in.top || p.X >= c.outer().Dx() {
		return noButton
	}
	list := w.buttons(c)
	if i := len(list) - 1 - (c.outer().Dx()-p.X-1)/buttonW; i >= 0 {
		return list[i]
	}
	return noButton
}

func (w *wm) draw(c *client) {
	if !c.framed() {
		return
	}
	t, active := w.cfg.Theme, c == w.active
	size := image.Pt(c.outer().Dx(), c.in.top)
	back, text := w.titleColor(c), t.Text
	if !active {
		text = frame.Mix(t.Background, t.Text, .45)
	}
	var img *image.RGBA
	if active {
		img = frame.Accent(size, t)
	} else {
		img = image.NewRGBA(image.Rectangle{Max: size})
		ui.RoundRect(img, img.Rect, 0, back)
	}
	side := titleH - 8
	mid := size.Y - titleH/2
	from := 8
	if c.icon != nil {
		at := image.Pt(from, mid-side/2)
		ui.DrawIcon(img, c.icon, image.Rectangle{Min: at, Max: at.Add(image.Pt(side, side))})
		from += side + 8
	}
	list := w.buttons(c)
	to := size.X - buttonW*len(list)
	name := c.title
	if c.hung {
		name += " (does not answer)"
	}
	if room := to - from - 8; room > 20 {
		name = w.fonts.Clip(name, namePx, room)
		width := w.fonts.Width(name, namePx)
		w.fonts.Left(img, name, max(from, min((size.X-width)/2, to-8-width)), mid, namePx, text)
	}
	for i, b := range list {
		r := image.Rect(to+i*buttonW, size.Y-titleH, to+(i+1)*buttonW, size.Y)
		sign := text
		if c.over == b {
			ui.RoundRect(img, r, 0, frame.Mix(t.Background, t.Text, map[bool]float64{true: .25, false: .16}[c.pressed == b]))
			sign = t.Accent
		}
		drawSign(img, b, r, sign, c.maximized(), w.buttonMuted(c, b))
	}
	w.x.PutDepth(c.frame, c.gc, img, c.depth)
}

func (w *wm) hover(c *client, b button) {
	if c.over != b {
		c.over = b
		w.draw(c)
	}
}
