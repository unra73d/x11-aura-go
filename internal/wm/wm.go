package wm

import (
	"cmp"
	"image"
	"slices"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const (
	withdrawnState = 0
	normalState    = 1
	iconicState    = 3
)

type wm struct {
	x        *ui.X
	cfg      *Config
	hasShape bool
	own      xproto.Window // has the focus when no other window has it, and marks the top of the stack
	hint     xproto.Window // shows where a dragged window would go
	hintGC   xproto.Gcontext
	back     xproto.Window // is below a window whose size changes, see cover
	backed   *client
	calm     *time.Timer // hides it
	fonts    *ui.Fonts
	cursors  map[string]xproto.Cursor
	actions  []uint32
	codes    map[code]string
	time     xproto.Timestamp // of the last event

	monitors []image.Rectangle
	wins     map[xproto.Window]*client
	frames   map[xproto.Window]*client // also by the grips
	clients  []*client                 // the oldest first
	stack    []*client                 // the lowest first, without the layers
	recent   []*client                 // the last used first
	active   *client
	desktop  uint32
	showing  bool // the desktop, without windows

	listsChanged, stackChanged bool
	sent                       []xproto.Window // the order as the X server knows it
	taking                     *client         // waits for the time, to be told to take the focus
	closing                    []*client
	drag                       *drag
	lastClick                  xproto.ButtonPressEvent

	streams       streamList
	programs      map[programID]programStreams
	audio         *audioWorker
	mutes         []muteRequest
	programLookup *programWorker
	lookups       []programRequest
	programSeq    int
}

func (w *wm) start() error {
	x, c := w.x, w.x.Conn
	xproto.MapWindow(c, w.own)
	x.SetStr(w.own, "_NET_WM_NAME", "UTF8_STRING", "Aura")
	x.Set32(w.own, "_NET_SUPPORTING_WM_CHECK", xproto.AtomWindow, uint32(w.own))
	w.hint, w.hintGC = x.Window("aura-wm", true, xproto.EventMaskExposure)
	x.SetType(w.hint, "DND")
	w.back, _ = xproto.NewWindowId(c)
	xproto.CreateWindow(c, 0, w.back, x.Root, 0, 0, 1, 1, 0, xproto.WindowClassInputOutput, 0, xproto.CwOverrideRedirect, []uint32{1})
	for _, a := range []string{"MOVE", "RESIZE", "MINIMIZE", "STICK", "MAXIMIZE_HORZ", "MAXIMIZE_VERT", "FULLSCREEN", "CHANGE_DESKTOP", "CLOSE", "ABOVE", "BELOW"} {
		w.actions = append(w.actions, uint32(x.Atom("_NET_WM_ACTION_"+a)))
	}
	w.monitors = x.Screens()
	old, active, desktop := x.Prop32(x.Root, "_NET_CLIENT_LIST_STACKING"), x.Prop32(x.Root, "_NET_ACTIVE_WINDOW"), x.Prop32(x.Root, "_NET_CURRENT_DESKTOP")
	cfg := conf.Logged(loadConfig())
	if len(desktop) > 0 && int(desktop[0]) < cfg.Desktops {
		w.desktop = desktop[0]
	}
	xproto.ChangeWindowAttributes(c, x.Root, xproto.CwCursor, []uint32{uint32(w.cursor("left_ptr"))})
	w.apply(cfg)

	tree, err := xproto.QueryTree(c, x.Root).Reply()
	if err != nil {
		return err
	}
	list := slices.DeleteFunc(tree.Children, func(o xproto.Window) bool { return o == w.own || o == w.hint || o == w.back })
	for _, o := range list { // menus and lights that are there already stay above the windows
		if a, err := xproto.GetWindowAttributes(c, o).Reply(); err == nil && a.OverrideRedirect && a.MapState == xproto.MapStateViewable &&
			!x.HasAtom(o, "_NET_WM_WINDOW_TYPE", "_NET_WM_WINDOW_TYPE_DESKTOP") {
			xproto.ConfigureWindow(c, w.own, xproto.ConfigWindowSibling|xproto.ConfigWindowStackMode, []uint32{uint32(o), xproto.StackModeBelow})
			break
		}
	}
	slices.SortStableFunc(list, func(a, b xproto.Window) int {
		return cmp.Compare(slices.Index(old, uint32(a)), slices.Index(old, uint32(b)))
	})
	for _, o := range list {
		w.manage(o, true)
	}
	slices.Reverse(w.recent)
	if len(active) > 0 && w.wins[xproto.Window(active[0])] != nil && w.visible(w.wins[xproto.Window(active[0])]) {
		w.focus(w.wins[xproto.Window(active[0])])
	} else {
		w.focusLast()
	}
	w.flush()
	// Last, since others wait for it.
	w.tellSupport()
	x.Set32(x.Root, "_NET_SUPPORTING_WM_CHECK", xproto.AtomWindow, uint32(w.own))
	x.Sync()
	return nil
}

func (w *wm) apply(cfg *Config) {
	w.cfg = cfg
	w.fonts = ui.OpenFonts(cfg.Font, true)
	w.desktop = min(w.desktop, uint32(cfg.Desktops-1))
	w.grabKeys()
	for _, c := range w.clients {
		if c.desktop != everyone && int(c.desktop) >= cfg.Desktops {
			c.desktop = uint32(cfg.Desktops - 1)
			w.writeState(c)
		}
		w.grabMouse(c)
		w.layout(c)
		w.draw(c)
	}
	w.tellScreen()
	w.refresh()
}

// flush tells what has changed after a few events.
func (w *wm) flush() {
	if w.listsChanged || w.stackChanged {
		w.restack()
	}
	if w.listsChanged {
		var list []uint32
		for _, c := range w.clients {
			list = append(list, uint32(c.win))
		}
		w.x.Set32(w.x.Root, "_NET_CLIENT_LIST", xproto.AtomWindow, list...)
	}
	w.listsChanged, w.stackChanged = false, false
}

// --- screens ---

func (w *wm) pointerMonitor() image.Rectangle {
	if p, err := xproto.QueryPointer(w.x.Conn, w.x.Root).Reply(); err == nil {
		return w.monitorAt(image.Pt(int(p.RootX), int(p.RootY)))
	}
	return w.monitors[0]
}

func (w *wm) monitorAt(p image.Point) image.Rectangle {
	return w.monitorOf(image.Rectangle{Min: p, Max: p.Add(image.Pt(1, 1))})
}

// monitorOf is the monitor with most of the window.
func (w *wm) monitorOf(r image.Rectangle) image.Rectangle {
	best := w.monitors[0]
	for _, m := range w.monitors[1:] {
		if area(m.Intersect(r)) > area(best.Intersect(r)) {
			best = m
		}
	}
	return best
}

func (w *wm) whole() (r image.Rectangle) {
	for _, m := range w.monitors {
		r = r.Union(m)
	}
	return r
}

// area is what the docks leave of a monitor.
func (w *wm) area(m image.Rectangle) image.Rectangle {
	var struts []strut
	for _, c := range w.clients {
		if c.hasStrut && !c.minimized {
			struts = append(struts, c.strut)
		}
	}
	return without(m, struts, w.whole().Max)
}

func (w *wm) screensChanged() {
	list := w.x.Screens()
	if slices.Equal(list, w.monitors) {
		return
	}
	w.monitors = list
	for _, c := range w.clients {
		w.readStrut(c) // the old way to say it depends on the size of the screen
	}
	var areas []image.Rectangle
	for _, m := range list {
		areas = append(areas, w.area(m))
	}
	for _, c := range w.clients {
		if !c.fixedPlace() && !c.full {
			in := c.insets()
			c.rect, c.back = in.inside(reachable(in.outside(c.rect), areas)), in.inside(reachable(in.outside(c.back), areas))
			w.layout(c)
		} else if c.full {
			w.layout(c)
		}
	}
	w.tellScreen()
}

// relayout is for a change of the docks.
func (w *wm) relayout() {
	for _, c := range w.clients {
		if c.large() {
			w.layout(c)
		}
	}
	w.tellScreen()
}

// --- what is visible ---

func (w *wm) visible(c *client) bool {
	return !c.minimized && (c.desktop == everyone || c.desktop == w.desktop) && (!w.showing || c.fixedPlace())
}

// refresh shows and hides the windows as their states want it. The new ones come first, so that the desktop does not flash.
func (w *wm) refresh() {
	c := w.x.Conn
	for _, o := range w.clients {
		if !o.shown && w.visible(o) {
			if w.listsChanged || w.stackChanged {
				w.restack() // or it would be on top for a moment
			}
			o.shown = true
			xproto.MapWindow(c, o.win)
			xproto.MapWindow(c, o.frame)
			w.draw(o)
			w.showGrip(o)
			w.x.Set32(o.win, "WM_STATE", w.x.Atom("WM_STATE"), normalState, 0)
		}
	}
	for _, o := range w.clients {
		if w.visible(o) || !o.shown && !o.minimized {
			continue
		}
		if o.shown {
			o.shown = false
			w.uncover(o)
			o.hideSeq = xproto.UnmapWindow(c, o.win).Sequence
			xproto.UnmapWindow(c, o.frame)
			w.showGrip(o)
		}
		if o.minimized {
			w.x.Set32(o.win, "WM_STATE", w.x.Atom("WM_STATE"), iconicState, 0)
		}
	}
	if w.drag != nil && !w.visible(w.drag.c) {
		w.endDrag(false)
	}
	if w.active != nil && !w.visible(w.active) {
		w.focusLast()
	}
}

// ancestor is the window that a dialog belongs to in the end.
func (w *wm) ancestor(c *client) *client {
	for range 10 { // programs can make circles
		p := w.wins[c.parent]
		if p == nil {
			break
		}
		c = p
	}
	return c
}

func (w *wm) belongs(c, to *client) bool {
	for range 10 {
		if c == to {
			return true
		}
		if c = w.wins[c.parent]; c == nil {
			return false
		}
	}
	return false
}

func (w *wm) minimize(c *client) {
	if c.fixedPlace() {
		return
	}
	for _, o := range w.clients {
		if w.belongs(o, c) && !o.minimized {
			o.minimized = true
			w.writeState(o)
		}
	}
	w.refresh()
}

// activate brings a window to the person.
func (w *wm) activate(c *client) {
	for o, i := c, 0; o != nil && i < 10; o, i = w.wins[o.parent], i+1 {
		if o.minimized {
			o.minimized = false
			w.writeState(o)
		}
	}
	w.show(false)
	if c.desktop != everyone && c.desktop != w.desktop {
		w.goTo(c.desktop)
	}
	w.raise(c)
	w.refresh()
	w.focus(c)
}

func (w *wm) show(desktop bool) {
	if w.showing == desktop {
		return
	}
	w.showing = desktop
	v := uint32(0)
	if desktop {
		v = 1
	}
	w.x.Set32(w.x.Root, "_NET_SHOWING_DESKTOP", xproto.AtomCardinal, v)
	w.refresh()
	if !desktop && w.active == nil {
		w.focusLast()
	}
}

func (w *wm) goTo(d uint32) {
	if int(d) >= w.cfg.Desktops || d == w.desktop {
		return
	}
	w.desktop = d
	w.x.Set32(w.x.Root, "_NET_CURRENT_DESKTOP", xproto.AtomCardinal, d)
	w.refresh()
	if w.active == nil {
		w.focusLast()
	}
}

func (w *wm) send(c *client, d uint32) {
	if c.fixedPlace() || d != everyone && int(d) >= w.cfg.Desktops {
		return
	}
	for _, o := range w.clients {
		if w.belongs(o, c) {
			o.desktop, o.sticky = d, d == everyone
			w.writeState(o)
		}
	}
	w.refresh()
}

// change alters the state that decides about the size. The size from before comes back in the end.
func (w *wm) change(c *client, f func()) {
	was := c.large()
	if !was {
		c.back = c.rect
	}
	f()
	if was && !c.large() {
		c.rect = c.back
		var areas []image.Rectangle
		for _, m := range w.monitors {
			areas = append(areas, w.area(m))
		}
		in := c.insets()
		c.rect = in.inside(reachable(in.outside(c.rect), areas))
	}
	c.over, c.pressed = noButton, noButton
	w.stackChanged = true
	w.layout(c)
	w.reshape(c)
	w.draw(c)
	w.writeState(c)
}

func (w *wm) maximize(c *client, wide, high bool) {
	if c.fixedPlace() || c.sizes.fixed() {
		return
	}
	w.change(c, func() { c.wide, c.high, c.tile = wide, high, free })
}

func (w *wm) fill(c *client, t tile) {
	if c.fixedPlace() || c.sizes.fixed() || c.full {
		return
	}
	w.change(c, func() { c.wide, c.high, c.tile = false, false, t })
}

// --- focus ---

func (w *wm) focus(c *client) {
	for range 10 { // a question of the window comes first
		i := slices.IndexFunc(w.recent, func(o *client) bool { return o.modal && o.parent == c.win && w.visible(o) && o.focusable() })
		if i < 0 {
			break
		}
		c = w.recent[i]
	}
	if !c.focusable() || !w.visible(c) {
		return
	}
	if !c.noInput {
		xproto.SetInputFocus(w.x.Conn, xproto.InputFocusPointerRoot, c.win, xproto.TimeCurrentTime)
	}
	if c.takesFocus {
		// The program needs the exact time. A change of a property tells it.
		w.taking = c
		w.x.Set32(w.own, "_AURA_TIME", xproto.AtomCardinal)
	}
	w.setActive(c)
}

func (w *wm) focusLast() {
	for _, c := range w.recent {
		if w.visible(c) && c.focusable() {
			w.focus(c)
			return
		}
	}
	xproto.SetInputFocus(w.x.Conn, xproto.InputFocusPointerRoot, w.own, xproto.TimeCurrentTime)
	w.setActive(nil)
}

func (w *wm) setActive(c *client) {
	old := w.active
	w.active = c
	id := uint32(0)
	if c != nil {
		id = uint32(c.win)
	}
	if old == c {
		if c == nil {
			w.x.Set32(w.x.Root, "_NET_ACTIVE_WINDOW", xproto.AtomWindow, 0)
		}
		return
	}
	w.x.Set32(w.x.Root, "_NET_ACTIVE_WINDOW", xproto.AtomWindow, id)
	w.stackChanged = true // a full screen is above the docks only while it is used
	if old != nil && w.wins[old.win] == old {
		w.grabClick(old, true)
		w.paint(old)
		w.writeState(old)
	}
	if c != nil {
		w.recent = append([]*client{c}, slices.DeleteFunc(w.recent, func(o *client) bool { return o == c })...)
		c.urgent = false
		w.grabClick(c, false)
		w.paint(c)
		w.writeState(c)
	}
}

func (w *wm) paint(c *client) {
	if c.framed() {
		xproto.ChangeWindowAttributes(w.x.Conn, c.frame, xproto.CwBackPixel, []uint32{pixel(w.titleColor(c))})
		xproto.ClearArea(w.x.Conn, false, c.frame, 0, int16(c.in.top), 0, 0) // the border
		w.draw(c)
	}
}

// focusMoved looks who has the focus now, since programs can take it by themselves.
func (w *wm) focusMoved() {
	r, err := xproto.GetInputFocus(w.x.Conn).Reply()
	if err != nil {
		return
	}
	if r.Focus == xproto.InputFocusNone || r.Focus == xproto.InputFocusPointerRoot || r.Focus == w.x.Root {
		if w.active != nil && !w.active.noInput {
			w.focus(w.active)
		} else if w.active == nil {
			w.focusLast()
		}
		return
	}
	for win, i := r.Focus, 0; win != 0 && i < 10; i++ {
		if c := w.wins[win]; c != nil {
			if c != w.active && w.visible(c) {
				w.setActive(c)
			}
			return
		}
		t, err := xproto.QueryTree(w.x.Conn, win).Reply()
		if err != nil {
			return
		}
		win = t.Parent
	}
}

func (w *wm) demand(c *client) {
	if c != w.active && !c.urgent {
		c.urgent = true
		w.writeState(c)
	}
}

// --- the stack ---

func (w *wm) raise(c *client) {
	top := w.ancestor(c)
	var rest, family, own []*client
	for _, o := range w.stack {
		switch {
		case w.belongs(o, c):
			own = append(own, o)
		case w.belongs(o, top):
			family = append(family, o)
		default:
			rest = append(rest, o)
		}
	}
	w.stack = slices.Concat(rest, family, own)
	w.stackChanged = true
}

func (w *wm) lower(c *client) {
	top := w.ancestor(c)
	slices.SortStableFunc(w.stack, func(a, b *client) int {
		place := func(o *client) int {
			if w.belongs(o, top) {
				return 0
			}
			return 1
		}
		return cmp.Compare(place(a), place(b))
	})
	w.stackChanged = true
}

func (w *wm) layer(c *client) int { return w.layerAt(c, map[xproto.Window]bool{}) }

func (w *wm) layerAt(c *client, seen map[xproto.Window]bool) int {
	l := 2
	switch {
	case c.kind == "DESKTOP":
		return 0
	case c.below:
		l = 1
	case c.full && (w.active == nil || w.belongs(w.active, c) || w.monitorOf(w.active.rect) != w.monitorOf(c.rect)):
		l = 4
	case c.above || c.kind == "DOCK":
		l = 3
	}
	if seen[c.win] {
		return l
	}
	seen[c.win] = true
	if p := w.wins[c.parent]; p != nil && w.wins[p.parent] != c {
		l = max(l, w.layerAt(p, seen))
	}
	return l
}

func (w *wm) restack() {
	list := slices.Clone(w.stack)
	slices.SortStableFunc(list, func(a, b *client) int { return cmp.Compare(w.layer(a), w.layer(b)) })
	var order []xproto.Window
	var names []uint32
	for _, c := range slices.Backward(list) {
		order = append(order, c.frame, c.grip)
	}
	for _, c := range list {
		names = append(names, uint32(c.win))
	}
	w.stackChanged = false
	if slices.Equal(order, w.sent) {
		return
	}
	w.sent = order
	over := w.own
	for _, o := range order {
		xproto.ConfigureWindow(w.x.Conn, o, xproto.ConfigWindowSibling|xproto.ConfigWindowStackMode, []uint32{uint32(over), xproto.StackModeBelow})
		over = o
	}
	w.x.Set32(w.x.Root, "_NET_CLIENT_LIST_STACKING", xproto.AtomWindow, names...)
	if w.backed != nil {
		w.cover(w.backed)
	}
}

// --- closing ---

func (w *wm) tell(c *client, protocol string, t xproto.Timestamp) {
	ev := xproto.ClientMessageEvent{Format: 32, Window: c.win, Type: w.x.Atom("WM_PROTOCOLS"),
		Data: xproto.ClientMessageDataUnionData32New([]uint32{uint32(w.x.Atom(protocol)), uint32(t), uint32(c.win), 0, 0})}
	xproto.SendEvent(w.x.Conn, false, c.win, 0, string(ev.Bytes()))
}

func (w *wm) close(c *client) {
	if c.fixedPlace() {
		return
	}
	if !c.deletes {
		xproto.KillClient(w.x.Conn, uint32(c.win))
		return
	}
	if c.hung {
		w.x.Kill(c.win) // the title has said why
		return
	}
	w.tell(c, "WM_DELETE_WINDOW", w.time)
	if c.pings && c.closeAt.IsZero() {
		w.tell(c, "_NET_WM_PING", w.time)
		c.closeAt = time.Now()
		w.closing = append(w.closing, c)
	}
}

const patience = 5 * time.Second

// checkHung marks programs that do not answer. A second click on their close button ends them. It returns when to look again.
func (w *wm) checkHung() time.Duration {
	next := time.Hour
	for _, c := range w.closing {
		switch left := patience - time.Since(c.closeAt); {
		case c.hung:
		case left <= 0:
			c.hung = true
			w.draw(c)
		default:
			next = min(next, left)
		}
	}
	return next
}

func (w *wm) answered(c *client) {
	w.closing = slices.DeleteFunc(w.closing, func(o *client) bool { return o == c })
	c.closeAt = time.Time{}
	if c.hung {
		c.hung = false
		w.draw(c)
	}
}
