package wm

import (
	"image"
	"log"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// --- keys ---

type code struct {
	mods uint16
	key  xproto.Keycode
}

const usedMods = xproto.ModMaskShift | xproto.ModMaskControl | xproto.ModMask1 | xproto.ModMask4

// The locks do not change what a key or a button does.
var locks = []uint16{0, xproto.ModMaskLock, xproto.ModMask2, xproto.ModMaskLock | xproto.ModMask2}

func (w *wm) grabKeys() {
	codes := map[code]string{}
	for _, name := range slices.Sorted(maps.Keys(w.cfg.Keys)) {
		do := w.cfg.Keys[name]
		if n, ok := strings.CutPrefix(do, ":desktop-"); ok {
			if i, _ := strconv.Atoi(n); i > w.cfg.Desktops {
				continue // the key stays free for programs
			}
		}
		if mods, sym, err := ui.ParseHotkey(name); err == nil && do != "none" {
			if k := w.x.Code(sym); k != 0 {
				codes[code{mods, k}] = do
			}
		}
	}
	if maps.Equal(codes, w.codes) {
		return
	}
	w.x.UngrabAll()
	w.codes = codes
	for k, do := range codes {
		if err := w.x.Grab(k.mods, k.key); err != nil {
			log.Printf("key for %s: %v", do, err)
		}
	}
}

func known(action string) bool {
	if n, ok := strings.CutPrefix(action, ":desktop-"); ok {
		i, err := strconv.Atoi(n)
		return err == nil && i > 0 && i <= 16
	}
	return slices.Contains([]string{":close", ":lower", ":minimize", ":show-desktop", ":left", ":right", ":maximize", ":restore", ":fullscreen",
		":focus-left", ":focus-right", ":focus-up", ":focus-down", ":previous-desktop", ":next-desktop", ":send-previous", ":send-next", ":menu"}, action)
}

func (w *wm) key(e xproto.KeyPressEvent) {
	if w.drag != nil {
		switch w.x.PlainSym(e.Detail) {
		case ui.KeyEscape:
			w.endDrag(false)
		case ui.KeyReturn:
			w.endDrag(true)
		}
		return
	}
	do := w.codes[code{e.State & usedMods, e.Detail}]
	if do == "" {
		return
	}
	if !strings.HasPrefix(do, ":") {
		args := []string{"/bin/sh", "-c", do}
		if do == apps.Terminal {
			args = args[2:]
		}
		if err := apps.Start("", args...); err != nil {
			log.Print(err)
		}
		return
	}
	n := uint32(w.cfg.Desktops)
	before, after := (w.desktop+n-1)%n, (w.desktop+1)%n
	switch do {
	case ":show-desktop":
		w.show(!w.showing)
		return
	case ":previous-desktop":
		w.goTo(before)
		return
	case ":next-desktop":
		w.goTo(after)
		return
	}
	if d, ok := strings.CutPrefix(do, ":desktop-"); ok {
		i, _ := strconv.Atoi(d)
		w.goTo(uint32(i - 1))
		return
	}
	if d, ok := strings.CutPrefix(do, ":focus-"); ok {
		w.focusBeside(d)
		return
	}
	c := w.active
	if c == nil {
		return
	}
	switch do {
	case ":close":
		w.close(c)
	case ":lower":
		w.lower(c)
	case ":minimize":
		w.minimize(c)
	case ":left":
		w.fill(c, toggled(c.tile, left))
	case ":right":
		w.fill(c, toggled(c.tile, right))
	case ":maximize":
		w.maximize(c, true, true)
	case ":restore": // the opposite of the arrow up
		if c.full || c.large() {
			w.change(c, func() { c.wide, c.high, c.full, c.tile = false, false, false, free })
		} else {
			w.minimize(c)
		}
	case ":fullscreen":
		w.change(c, func() { c.full = !c.full })
	case ":send-previous", ":send-next":
		d := before
		if do == ":send-next" {
			d = after
		}
		if d != w.desktop {
			w.send(c, d)
			w.activate(c)
		}
	case ":menu":
		w.menu("window", 0)
	}
}

func toggled(have, want tile) tile {
	if have == want {
		return free
	}
	return want
}

// focusBeside goes to the nearest window in a direction.
func (w *wm) focusBeside(where string) {
	if w.active == nil {
		w.focusLast()
		return
	}
	middle := func(c *client) image.Point { o := c.outer(); return o.Min.Add(o.Max).Div(2) }
	from := middle(w.active)
	var best *client
	least := 0
	for _, c := range w.clients {
		if c == w.active || !w.visible(c) || !c.focusable() {
			continue
		}
		d := middle(c).Sub(from)
		ahead, aside := 0, 0
		switch where {
		case "left":
			ahead, aside = -d.X, d.Y
		case "right":
			ahead, aside = d.X, d.Y
		case "up":
			ahead, aside = -d.Y, d.X
		case "down":
			ahead, aside = d.Y, d.X
		}
		if cost := ahead + 2*abs(aside); ahead > 0 && (best == nil || cost < least) {
			best, least = c, cost
		}
	}
	if best != nil {
		w.activate(best)
	}
}

func (w *wm) menu(which string, win xproto.Window) {
	w.x.Sync() // it asks which window is active
	args := []string{"aura-menu", which}
	if win != 0 {
		args = append(args, strconv.FormatUint(uint64(win), 10))
	}
	if err := apps.Start("", args...); err != nil {
		log.Print(err)
	}
}

// --- the mouse ---

const (
	leftButton   = 1
	middleButton = 2
	rightButton  = 3

	gripWidth  = 6  // around the frame, where the mouse changes the size
	corner     = 18 // how far the corners reach
	dragAfter  = 4  // pixels, or it is only a click
	dragEvents = xproto.EventMaskButtonPress | xproto.EventMaskButtonRelease | xproto.EventMaskPointerMotion
)

// grabMouse takes the buttons that move and resize a window while a key is held.
func (w *wm) grabMouse(c *client) {
	xproto.UngrabButton(w.x.Conn, xproto.ButtonIndexAny, c.frame, xproto.ModMaskAny)
	if w.cfg.Mouse == 0 || c.fixedPlace() {
		return
	}
	for _, b := range []byte{leftButton, rightButton} {
		for _, l := range locks {
			xproto.GrabButton(w.x.Conn, false, c.frame, dragEvents, xproto.GrabModeAsync, xproto.GrabModeAsync, 0, 0, b, w.cfg.Mouse|l)
		}
	}
}

// grabClick gets the clicks into a window that is not active, to activate it. The program gets them after that.
func (w *wm) grabClick(c *client, on bool) {
	if c.kind == "DOCK" || c.kind == "DESKTOP" {
		return
	}
	if !on {
		xproto.UngrabButton(w.x.Conn, xproto.ButtonIndexAny, c.win, xproto.ModMaskAny)
		return
	}
	for _, b := range []byte{leftButton, middleButton, rightButton} {
		xproto.GrabButton(w.x.Conn, false, c.win, xproto.EventMaskButtonPress, xproto.GrabModeSync, xproto.GrabModeAsync, 0, 0, b, xproto.ModMaskAny)
	}
}

type drag struct {
	c       *client
	size    bool        // change the size, and not the place
	edge    image.Point // which edges move: -1, 0 or 1
	button  xproto.Button
	pointer image.Point // where it began
	from    image.Rectangle
	began   bool
	tile    tile
}

func (w *wm) press(e xproto.ButtonPressEvent) {
	at := image.Pt(int(e.RootX), int(e.RootY))
	if w.drag != nil { // one that was started from a menu has no button to let go
		if w.drag.button == 0 {
			w.endDrag(true)
		}
		return
	}
	if e.Event == w.x.Root {
		if e.Child == 0 || w.frames[e.Child] == nil {
			w.pressDesktop(e)
			return
		}
		// A touchpad lets go and presses again at once, while the grab of the first tap still sends all to the root.
		e.Event = e.Child
	}
	if c := w.wins[e.Event]; c != nil { // from grabClick
		w.raise(c)
		w.focus(c)
		w.flush()
		xproto.AllowEvents(w.x.Conn, xproto.AllowReplayPointer, e.Time)
		return
	}
	c := w.frames[e.Event]
	if c == nil {
		return
	}
	if e.Event == c.grip {
		if e.Detail == leftButton {
			w.raise(c)
			w.focus(c)
			w.beginDrag(c, at, zoneOf(at, c.outer()), true, e.Detail)
		}
		return
	}
	if w.cfg.Mouse != 0 && e.State&usedMods == w.cfg.Mouse && (e.Detail == leftButton || e.Detail == rightButton) {
		w.raise(c)
		w.focus(c)
		if e.Detail == leftButton {
			w.beginDrag(c, at, image.Point{}, false, e.Detail)
		} else {
			mid := c.outer().Min.Add(c.outer().Max).Div(2)
			edge := image.Pt(1, 1)
			if at.X < mid.X {
				edge.X = -1
			}
			if at.Y < mid.Y {
				edge.Y = -1
			}
			w.beginDrag(c, at, edge, true, e.Detail)
		}
		return
	}
	if !c.framed() || at.In(c.rect) {
		return // a click that the program has not used
	}
	p := at.Sub(c.outer().Min)
	b := w.buttonAt(c, p)
	switch e.Detail {
	case leftButton, rightButton:
		w.raise(c)
		w.focus(c)
	case middleButton:
		if b != maximizeButton {
			w.lower(c)
			return
		}
	default:
		return
	}
	if b != noButton && (e.Detail == leftButton || b == maximizeButton) {
		c.over, c.pressed = b, b
		w.draw(c)
		return
	}
	if e.Detail == rightButton {
		w.menu("window", c.win)
		return
	}
	if p.Y >= c.in.top || !c.maximized() && (p.X == 0 || p.Y == 0 || p.X == c.outer().Dx()-1) {
		if !c.sizes.fixed() {
			w.beginDrag(c, at, zoneOf(at, c.outer()), true, e.Detail)
		}
		return
	}
	last := w.lastClick
	w.lastClick = e
	if last.Event == e.Event && e.Time-last.Time < ui.DoubleClick && abs(int(e.RootX-last.RootX)) < dragAfter && abs(int(e.RootY-last.RootY)) < dragAfter {
		w.lastClick = xproto.ButtonPressEvent{}
		w.maximize(c, !c.maximized(), !c.maximized())
		return
	}
	w.beginDrag(c, at, image.Point{}, false, e.Detail)
}

func (w *wm) pressDesktop(e xproto.ButtonPressEvent) {
	switch e.Detail {
	case middleButton:
		w.menu("windows", 0)
	case rightButton:
		w.menu("desktop", 0)
	}
}

func (w *wm) release(e xproto.ButtonReleaseEvent) {
	if w.drag != nil {
		if e.Detail == w.drag.button {
			w.endDrag(true)
		}
		return
	}
	c := w.frames[e.Event]
	if c == nil || c.pressed == noButton {
		return
	}
	b := c.pressed
	c.pressed = noButton
	c.over = w.buttonAt(c, image.Pt(int(e.RootX), int(e.RootY)).Sub(c.outer().Min))
	w.draw(c)
	if c.over != b {
		return
	}
	switch b {
	case soundButton, microphoneButton:
		w.toggleMute(c, b)
	case menuButton:
		w.menu("window", c.win)
	case minimizeButton:
		c.over = noButton
		w.minimize(c)
	case maximizeButton:
		switch e.Detail {
		case leftButton:
			w.maximize(c, !c.maximized(), !c.maximized())
		case middleButton:
			w.maximize(c, c.wide, !c.high)
		case rightButton:
			w.maximize(c, !c.wide, c.high)
		}
	case closeButton:
		w.close(c)
	}
}

func (w *wm) motion(e xproto.MotionNotifyEvent) {
	at := image.Pt(int(e.RootX), int(e.RootY))
	if w.drag != nil {
		w.dragTo(at)
		w.x.Sync() // never faster than the server
		return
	}
	c := w.frames[e.Event]
	if c == nil {
		return
	}
	if e.Event == c.grip {
		w.showCursor(c.grip, cursorOf(zoneOf(at, c.outer())))
		return
	}
	w.hover(c, w.buttonAt(c, at.Sub(c.outer().Min)))
}

// zoneOf tells which edges a place near the edge of a window means.
func zoneOf(p image.Point, r image.Rectangle) (edge image.Point) {
	in := func(v, from, to int) int {
		switch {
		case v < from:
			return -1
		case v >= to:
			return 1
		}
		return 0
	}
	edge = image.Pt(in(p.X, r.Min.X+1, r.Max.X-1), in(p.Y, r.Min.Y+1, r.Max.Y-1))
	if edge.X != 0 {
		edge.Y = in(p.Y, r.Min.Y+corner, r.Max.Y-corner)
	} else if edge.Y != 0 {
		edge.X = in(p.X, r.Min.X+corner, r.Max.X-corner)
	}
	return edge
}

func cursorOf(edge image.Point) string {
	names := [3][3]string{{"top_left_corner", "top_side", "top_right_corner"}, {"left_side", "fleur", "right_side"},
		{"bottom_left_corner", "bottom_side", "bottom_right_corner"}}
	return names[edge.Y+1][edge.X+1]
}

var plainCursors = map[string]uint16{"left_ptr": 68, "fleur": 52, "top_left_corner": 134, "top_side": 138, "top_right_corner": 136,
	"left_side": 70, "right_side": 96, "bottom_left_corner": 12, "bottom_side": 16, "bottom_right_corner": 14}

func (w *wm) cursor(name string) xproto.Cursor {
	c, ok := w.cursors[name]
	if !ok {
		names := []string{name}
		if name == "left_ptr" {
			names = append(names, "default")
		}
		c = w.x.Cursor(plainCursors[name], names...)
		w.cursors[name] = c
	}
	return c
}

func (w *wm) showCursor(win xproto.Window, name string) {
	xproto.ChangeWindowAttributes(w.x.Conn, win, xproto.CwCursor, []uint32{uint32(w.cursor(name))})
}

// --- moving and changing the size ---

func (w *wm) beginDrag(c *client, at, edge image.Point, size bool, b xproto.Button) {
	if c.fixedPlace() || c.full || size && (c.sizes.fixed() || c.maximized()) {
		return
	}
	name := "fleur"
	if size {
		name = cursorOf(edge)
	} else if b != 0 {
		name = "left_ptr" // until it moves
	}
	x := w.x
	for i := 0; ; i++ { // a program that asks for this may still hold the pointer
		g, err := xproto.GrabPointer(x.Conn, false, x.Root, dragEvents, xproto.GrabModeAsync, xproto.GrabModeAsync, 0, w.cursor(name), 0).Reply()
		if err == nil && g.Status == xproto.GrabStatusSuccess {
			break
		}
		if i == 10 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	xproto.GrabKeyboard(x.Conn, false, x.Root, 0, xproto.GrabModeAsync, xproto.GrabModeAsync)
	if b != 0 { // it may be let go already
		p, err := xproto.QueryPointer(x.Conn, x.Root).Reply()
		if err != nil || p.Mask&(xproto.KeyButMaskButton1<<(b-1)) == 0 {
			w.letGo()
			return
		}
	}
	w.drag = &drag{c: c, size: size, edge: edge, button: b, pointer: at, from: c.rect}
}

func (w *wm) letGo() {
	xproto.UngrabPointer(w.x.Conn, 0)
	xproto.UngrabKeyboard(w.x.Conn, 0)
	xproto.UnmapWindow(w.x.Conn, w.hint)
}

func (w *wm) dragTo(p image.Point) {
	d := w.drag
	c := d.c
	by := p.Sub(d.pointer)
	if !d.began {
		if abs(by.X) < dragAfter && abs(by.Y) < dragAfter {
			return
		}
		d.began = true
		xproto.ChangeActivePointerGrab(w.x.Conn, w.cursor(map[bool]string{true: cursorOf(d.edge), false: "fleur"}[d.size]), 0, dragEvents)
		if d.size {
			c.wide, c.high, c.tile = false, false, free
			w.writeState(c)
		} else if c.large() {
			// It gets its own size back, with the pointer at the same part of the title.
			o, size := c.outer(), c.back.Size()
			w.change(c, func() { c.wide, c.high, c.tile = false, false, free })
			at := image.Pt(d.pointer.X-(d.pointer.X-o.Min.X)*size.X/max(1, o.Dx()), max(o.Min.Y, d.pointer.Y-titleH/2)+titleH+1)
			d.from = image.Rectangle{Min: at, Max: at.Add(size)}
		}
	}
	if d.size {
		w.shape(c, stretch(d.from, by, d.edge, c.sizes))
		return
	}
	m := w.monitorAt(p)
	a := w.area(m)
	r := c.in.outside(d.from.Add(by))
	if w.cfg.Snap {
		others := []image.Rectangle{a}
		for _, o := range w.clients {
			if o != c && w.visible(o) && !o.fixedPlace() && !o.large() {
				others = append(others, o.outer())
			}
		}
		r = magnet(r, others)
	}
	if r.Min.Y < a.Min.Y && p.Y < a.Min.Y+titleH { // the title can always be reached
		r = r.Add(image.Pt(0, a.Min.Y-r.Min.Y))
	}
	w.shape(c, c.in.inside(r))
	d.tile = free
	if w.cfg.Tile && !c.sizes.fixed() && w.outside(p, m) {
		d.tile = zone(p, m)
	}
	w.showHint(d.tile, a)
}

// outside reports whether the pointer is at an edge without another monitor behind it.
func (w *wm) outside(p image.Point, m image.Rectangle) bool {
	next := p
	switch {
	case p.X <= m.Min.X:
		next.X--
	case p.X >= m.Max.X-1:
		next.X++
	default:
		next.Y--
	}
	return !slices.ContainsFunc(w.monitors, func(o image.Rectangle) bool { return o != m && next.In(o) })
}

func (w *wm) shape(c *client, r image.Rectangle) {
	if r != c.rect {
		c.rect = r
		w.layout(c)
	}
}

func (w *wm) endDrag(keep bool) {
	d := w.drag
	w.drag = nil
	w.letGo()
	if !d.began {
		return
	}
	switch {
	case !keep:
		w.shape(d.c, d.from)
	case d.tile == whole:
		d.c.rect = d.from // the place from before is better than the one at the edge
		w.maximize(d.c, true, true)
	case d.tile != free:
		d.c.rect = d.from
		w.fill(d.c, d.tile)
	}
}

// dragAsked is for programs that draw their own title.
func (w *wm) dragAsked(c *client, at image.Point, how uint32) {
	const move, sizeByKeys, moveByKeys, cancel = 8, 9, 10, 11
	edges := []image.Point{{X: -1, Y: -1}, {Y: -1}, {X: 1, Y: -1}, {X: 1}, {X: 1, Y: 1}, {Y: 1}, {X: -1, Y: 1}, {X: -1}}
	switch {
	case how == cancel:
		if w.drag != nil && w.drag.c == c {
			w.endDrag(false)
		}
	case w.drag != nil:
	case how == move:
		w.beginDrag(c, at, image.Point{}, false, leftButton)
	case how < move:
		w.beginDrag(c, at, edges[how], true, leftButton)
	case how == sizeByKeys, how == moveByKeys:
		if p, err := xproto.QueryPointer(w.x.Conn, w.x.Root).Reply(); err == nil {
			at = image.Pt(int(p.RootX), int(p.RootY))
			w.beginDrag(c, at, image.Pt(1, 1), how == sizeByKeys, 0)
		}
	}
}

// showHint shows where the window would go. Without a compositor it would hide everything, so there is none.
func (w *wm) showHint(t tile, a image.Rectangle) {
	if t == free || !w.x.Composited() {
		xproto.UnmapWindow(w.x.Conn, w.hint)
		return
	}
	w.x.Move(w.hint, t.in(a).Inset(6))
	w.x.Raise(w.hint)
	w.drawHint()
}

func (w *wm) drawHint() {
	g, err := xproto.GetGeometry(w.x.Conn, xproto.Drawable(w.hint)).Reply()
	if err != nil || g.Width < 2 {
		return
	}
	img := image.NewRGBA(image.Rect(0, 0, int(g.Width), int(g.Height)))
	ui.RoundRect(img, img.Rect, 10, ui.Fade(w.cfg.Accent, 60))
	w.x.Put(w.hint, w.hintGC, img)
}
