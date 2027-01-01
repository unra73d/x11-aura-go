package scenario

import (
	"fmt"
	"image"
	"image/color"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// screen is an X server on which only the window manager runs.
type screen struct {
	*testing.T
	x    *ui.X
	proc *exec.Cmd
}

func (s *screen) run() {
	s.proc = exec.Command("aura-wm")
	s.proc.Stderr = os.Stderr
	if err := s.proc.Start(); err != nil {
		s.Fatal(err)
	}
	s.until("the window manager runs", s.x.WindowManager)
}

func (s *screen) until(what string, ok func() bool) {
	s.Helper()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); time.Sleep(15 * time.Millisecond) {
		if ok() {
			return
		}
	}
	s.Error("not true: ", what)
}

func (s *screen) open(title string, size image.Point, more func(w xproto.Window)) xproto.Window {
	s.Helper()
	w, _, _ := s.x.Normal("test", title, size, image.Pt(50, 50), nil, 0)
	if more != nil {
		more(w)
	}
	xproto.MapWindow(s.x.Conn, w)
	s.until(title+" is visible", func() bool {
		a, err := xproto.GetWindowAttributes(s.x.Conn, w).Reply()
		return err == nil && a.MapState == xproto.MapStateViewable
	})
	return w
}

func (s *screen) rect(w xproto.Window) image.Rectangle {
	g, err := xproto.GetGeometry(s.x.Conn, xproto.Drawable(w)).Reply()
	if err != nil {
		return image.Rectangle{}
	}
	t, err := xproto.TranslateCoordinates(s.x.Conn, w, s.x.Root, 0, 0).Reply()
	if err != nil {
		return image.Rectangle{}
	}
	at := image.Pt(int(t.DstX), int(t.DstY))
	return image.Rectangle{Min: at, Max: at.Add(image.Pt(int(g.Width), int(g.Height)))}
}

func (s *screen) active() xproto.Window {
	if v := s.x.Prop32(s.x.Root, "_NET_ACTIVE_WINDOW"); len(v) > 0 {
		return xproto.Window(v[0])
	}
	return 0
}

func (s *screen) focused() xproto.Window {
	f, err := xproto.GetInputFocus(s.x.Conn).Reply()
	if err != nil {
		return 0
	}
	return f.Focus
}

func (s *screen) isActive(w xproto.Window) func() bool {
	return func() bool { return s.active() == w && s.focused() == w }
}

func (s *screen) has(w xproto.Window, state string) bool {
	return s.x.HasAtom(w, "_NET_WM_STATE", "_NET_WM_STATE_"+state)
}

// above reports whether a is over b.
func (s *screen) above(a, b xproto.Window) bool {
	v := s.x.Prop32(s.x.Root, "_NET_CLIENT_LIST_STACKING")
	return slices.Index(v, uint32(a)) > slices.Index(v, uint32(b)) && slices.Contains(v, uint32(b))
}

func (s *screen) input(kind, detail byte, p image.Point) {
	xtest.FakeInput(s.x.Conn, kind, detail, 0, s.x.Root, int16(p.X), int16(p.Y), 0)
	s.x.Sync()
	time.Sleep(12 * time.Millisecond)
}

func (s *screen) move(p image.Point) { s.input(xproto.MotionNotify, 0, p) }

func (s *screen) button(b byte, p image.Point) {
	s.move(p)
	s.input(xproto.ButtonPress, b, p)
	s.input(xproto.ButtonRelease, b, p)
}

func (s *screen) dragging(b byte, from, to image.Point) {
	s.move(from)
	s.input(xproto.ButtonPress, b, from)
	time.Sleep(60 * time.Millisecond)
	for i := 1; i <= 8; i++ {
		s.move(from.Add(to.Sub(from).Mul(i).Div(8)))
	}
	time.Sleep(60 * time.Millisecond)
	s.input(xproto.ButtonRelease, b, to)
	time.Sleep(60 * time.Millisecond)
}

func (s *screen) keys(syms ...uint32) {
	var codes []byte
	for _, y := range syms {
		codes = append(codes, byte(s.x.Code(y)))
	}
	for _, c := range codes {
		s.input(xproto.KeyPress, c, image.Point{})
	}
	for _, c := range slices.Backward(codes) {
		s.input(xproto.KeyRelease, c, image.Point{})
	}
	time.Sleep(50 * time.Millisecond)
}

const (
	alt, super = 0xffe9, 0xffeb
	f4         = 0xffc1
)

// These are the sizes of a frame.
const (
	titleH  = 28
	buttonW = 30
)

const iconicState = 3 // of WM_STATE

// outside is the place of a window with its frame.
func outside(r image.Rectangle) image.Rectangle {
	return image.Rect(r.Min.X-1, r.Min.Y-titleH-1, r.Max.X+1, r.Max.Y+1)
}

func abs(n int) int { return max(n, -n) }

// framed tells whether the window manager has put a frame around the window.
func framed(x *ui.X, w xproto.Window) bool {
	e := x.Prop32(w, "_NET_FRAME_EXTENTS")
	return len(e) == 4 && e[2] == titleH+1
}

// placed waits until the window is where want says, and fails with where it is.
func placed(d *desktop, s *screen, w xproto.Window, want image.Rectangle) {
	waitFor(d, fmt.Sprint(want), func() (image.Rectangle, string, bool) {
		r := s.rect(w)
		return r, fmt.Sprint(r), r == want
	})
}

// openDock opens a dock at the bottom of the screen, with room for it.
func openDock(s *screen, whole image.Rectangle) xproto.Window {
	return s.open("dock", image.Pt(whole.Max.X, 40), func(w xproto.Window) {
		s.x.SetType(w, "DOCK")
		n := make([]uint32, 18)
		n[0], n[2] = 4, uint32(whole.Max.Y-40)
		s.x.Set32(w, "WM_NORMAL_HINTS", xproto.AtomWmSizeHints, n...)
		s.x.Move(w, image.Rect(0, whole.Max.Y-40, whole.Max.X, whole.Max.Y))
		s.x.Set32(w, "_NET_WM_STRUT_PARTIAL", xproto.AtomCardinal, 0, 0, 0, 40, 0, 0, 0, 0, 0, 0, 0, uint32(whole.Max.X))
	})
}

// spec: windows/placing
func TestWindowsPlacing(t *testing.T) {
	d := newDesktop(t)
	s := &screen{T: t, x: d.X}
	early := s.openEarly()
	d.start()
	x := d.X
	whole := x.Whole()

	d.step("Windows that were open before the window manager keep their place and get a frame.")
	d.until("it has a frame", func() bool { return framed(x, early) })
	d.until("it is active", s.isActive(early))
	if r := s.rect(early); r.Min != image.Pt(200, 150) {
		d.fail("it at 200,150", fmt.Sprint(r))
	}
	xproto.DestroyWindow(x.Conn, early)
	d.until("nothing is active", func() bool { return s.active() == 0 })

	d.step("It is active and in the middle, or beside the other windows if there is room.")
	a := s.open("one", image.Pt(400, 300), nil)
	d.until("it is active", s.isActive(a))
	if o := outside(s.rect(a)); abs(o.Min.Add(o.Max).X/2-whole.Max.X/2) > 1 || abs(o.Min.Add(o.Max).Y/2-whole.Max.Y/2) > 1 {
		d.fail("the window in the middle of the screen", fmt.Sprint(o))
	}
	b := s.open("two", image.Pt(300, 200), nil)
	d.until("the second one is active", s.isActive(b))
	if s.rect(a).Overlaps(s.rect(b)) {
		d.fail("the second one beside the first", fmt.Sprint(s.rect(a), s.rect(b)))
	}

	d.step("A question stays with its window: over it, in front of it, and active instead of it.")
	q := s.open("sure?", image.Pt(200, 100), func(w xproto.Window) {
		x.Set32(w, "WM_TRANSIENT_FOR", xproto.AtomWindow, uint32(a))
		x.SetType(w, "DIALOG")
		x.Set32(w, "_NET_WM_STATE", xproto.AtomAtom, uint32(x.Atom("_NET_WM_STATE_MODAL")))
	})
	d.until("the question is active", s.isActive(q))
	if c := s.rect(q).Min.Add(s.rect(q).Max).Sub(s.rect(a).Min.Add(s.rect(a).Max)); abs(c.X) > 40 || abs(c.Y) > 40 {
		d.fail("the question over its window", fmt.Sprint(s.rect(q), s.rect(a)))
	}
	x.Ask(b, "_NET_ACTIVE_WINDOW", 2, 0, 0)
	d.until("the other one is active", s.isActive(b))
	x.Ask(a, "_NET_ACTIVE_WINDOW", 2, 0, 0)
	d.until("the question comes first", s.isActive(q))
	if !s.above(q, a) || !s.above(a, b) {
		d.fail("the question in front of its window", "it is behind")
	}
	xproto.UnmapWindow(x.Conn, q)
	d.until("its window is active", s.isActive(a))

	d.step("A program that draws its own frame gets none, and one that places itself is left there.")
	p := s.open("plain", image.Pt(300, 200), func(w xproto.Window) { x.Set32(w, "_MOTIF_WM_HINTS", x.Atom("_MOTIF_WM_HINTS"), 2, 0, 0, 0, 0) })
	d.until("the plain window is active", s.isActive(p))
	if framed(x, p) {
		d.fail("no frame around the program that draws its own", "a frame")
	}
	xproto.DestroyWindow(x.Conn, p)
	xproto.ConfigureWindow(x.Conn, b, xproto.ConfigWindowX|xproto.ConfigWindowY|xproto.ConfigWindowWidth, []uint32{40, 50, 350})
	placed(d, s, b, image.Rect(41, 50+titleH+1, 391, 50+titleH+1+200))
}

// spec: windows/arranging
func TestWindowsArranging(t *testing.T) {
	d := newDesktop(t)
	s := &screen{T: t, x: d.X}
	d.start()
	x := d.X
	whole := x.Whole()
	a := s.open("one", image.Pt(400, 300), nil)
	d.until("it is active", s.isActive(a))

	d.step("The title or a modifier key moves a window, the edges change its size, and Escape takes it back.")
	was := s.rect(a)
	from := was.Min.Add(image.Pt(100, -15))
	s.dragging(1, from, from.Add(image.Pt(-60, 45)))
	placed(d, s, a, was.Add(image.Pt(-60, 45)))

	was = s.rect(a)
	from = was.Min.Add(image.Pt(100, 100))
	s.input(xproto.KeyPress, byte(x.Code(alt)), image.Point{})
	s.dragging(1, from, from.Add(image.Pt(30, -40)))
	end := s.rect(a).Max
	s.dragging(3, end.Sub(image.Pt(20, 20)), end.Add(image.Pt(5, 10)))
	s.input(xproto.KeyRelease, byte(x.Code(alt)), image.Point{})
	moved := was.Min.Add(image.Pt(30, -40))
	placed(d, s, a, image.Rectangle{Min: moved, Max: moved.Add(was.Size().Add(image.Pt(25, 30)))})

	was = s.rect(a)
	from = was.Min.Add(image.Pt(100, -15))
	s.move(from)
	s.input(xproto.ButtonPress, 1, from)
	time.Sleep(60 * time.Millisecond)
	s.move(from.Add(image.Pt(50, 50)))
	s.keys(ui.KeyEscape)
	s.input(xproto.ButtonRelease, 1, from)
	placed(d, s, a, was)

	was = s.rect(a)
	from = image.Pt(was.Min.X-4, was.Min.Y+100) // outside of the frame
	s.dragging(1, from, from.Add(image.Pt(-40, 0)))
	placed(d, s, a, image.Rect(was.Min.X-40, was.Min.Y, was.Max.X, was.Max.Y))

	p := s.open("plain", image.Pt(300, 200), func(w xproto.Window) { x.Set32(w, "_MOTIF_WM_HINTS", x.Atom("_MOTIF_WM_HINTS"), 2, 0, 0, 0, 0) })
	was = s.rect(p)
	at := was.Min.Add(image.Pt(50, 50))
	s.move(at)
	s.input(xproto.ButtonPress, 1, at)
	xproto.UngrabPointer(x.Conn, 0)
	x.Ask(p, "_NET_WM_MOVERESIZE", uint32(at.X), uint32(at.Y), 8, 1, 1)
	x.Sync()
	time.Sleep(100 * time.Millisecond)
	for i := range 6 {
		s.move(at.Add(image.Pt(-i*8, i*8)))
	}
	time.Sleep(50 * time.Millisecond)
	s.input(xproto.ButtonRelease, 1, at)
	placed(d, s, p, was.Add(image.Pt(-40, 40)))
	xproto.DestroyWindow(x.Conn, p)

	d.step("Halves of the screen, maximized, minimized and full screen work by mouse or by hotkey.")
	x.Ask(a, "_NET_ACTIVE_WINDOW", 2, 0, 0)
	d.until("it is active", s.isActive(a))
	was = s.rect(a)
	from = was.Min.Add(image.Pt(100, -15))
	s.dragging(1, from, image.Pt(0, whole.Max.Y/2))
	d.until("the left half", func() bool { return outside(s.rect(a)) == image.Rect(0, 0, whole.Max.X/2, whole.Max.Y) })
	from = s.rect(a).Min.Add(image.Pt(100, -15)) // back to its own size, checked in the next step
	s.dragging(1, from, from.Add(image.Pt(200, 200)))
	was = s.rect(a) // it has moved with the drag, its size is what it was
	s.keys(super, ui.KeyRight)
	d.until("the right half", func() bool { return s.rect(a).Max.X == whole.Max.X-1 && s.rect(a).Dx() == whole.Max.X/2-2 })
	s.keys(super, ui.KeyDown)
	placed(d, s, a, was)
	title := was.Min.Add(image.Pt(100, -15))
	s.button(1, title)
	s.button(1, title)
	d.until("it is large", func() bool { return s.rect(a) == image.Rect(0, titleH, whole.Max.X, whole.Max.Y) })
	time.Sleep(ui.DoubleClick * time.Millisecond)
	s.button(1, image.Pt(whole.Max.X-buttonW*3/2, 10)) // the button for it
	placed(d, s, a, was)
	// two taps on the title of a touchpad maximize it, and Super+Down brings it back
	s.move(image.Pt(was.Min.X+was.Dx()/2, was.Min.Y-titleH/2))
	tap := func(kind byte) { xtest.FakeInput(x.Conn, kind, 1, 0, x.Root, 0, 0, 0) }
	for range 2 {
		tap(xproto.ButtonPress)
		x.Sync()
		time.Sleep(150 * time.Millisecond)
		tap(xproto.ButtonRelease) // a touchpad waits with it, and sends it together with the next tap
		tap(xproto.ButtonPress)
		x.Sync()
		time.Sleep(150 * time.Millisecond)
		tap(xproto.ButtonRelease)
		x.Sync()
		d.until("maximized by the taps", func() bool { return s.has(a, "MAXIMIZED_VERT") })
		s.keys(super, ui.KeyDown)
		placed(d, s, a, was)
		time.Sleep(ui.DoubleClick * time.Millisecond)
	}
	s.keys(super, ui.KeyUp)
	d.until("maximized", func() bool { return s.has(a, "MAXIMIZED_VERT") })
	s.keys(super, ui.KeyDown)
	placed(d, s, a, was)
	s.keys(super, 'f')
	d.until("the whole screen", func() bool { return s.rect(a) == whole })
	s.keys(super, 'f')
	placed(d, s, a, was)
	s.keys(super, ui.KeyDown)
	d.until("minimized", func() bool {
		v := x.Prop32(a, "WM_STATE")
		return s.has(a, "HIDDEN") && len(v) > 0 && v[0] == iconicState
	})
	x.Ask(a, "_NET_ACTIVE_WINDOW", 2, 0, 0)
	d.until("it is back", s.isActive(a))
	placed(d, s, a, was)

	d.step("After any of these the window can get its own place and size back.")
	from = was.Min.Add(image.Pt(100, -15))
	s.dragging(1, from, image.Pt(0, whole.Max.Y/2))
	d.until("the left half", func() bool { return outside(s.rect(a)) == image.Rect(0, 0, whole.Max.X/2, whole.Max.Y) })
	from = s.rect(a).Min.Add(image.Pt(100, -15))
	s.dragging(1, from, from.Add(image.Pt(200, 200)))
	d.until("it has its own size again", func() bool { return s.rect(a).Size() == was.Size() })
	was = s.rect(a)
	for _, c := range []struct {
		there, back uint32
	}{{ui.KeyRight, ui.KeyDown}, {ui.KeyUp, ui.KeyDown}, {'f', 'f'}} {
		s.keys(super, c.there)
		d.until("it has another place", func() bool { return s.rect(a) != was })
		s.keys(super, c.back)
		placed(d, s, a, was)
	}
	s.keys(super, ui.KeyDown)
	d.until("minimized", func() bool { return s.has(a, "HIDDEN") })
	x.Ask(a, "_NET_ACTIVE_WINDOW", 2, 0, 0)
	d.until("it is back", s.isActive(a))
	placed(d, s, a, was)

	d.step("A maximized window leaves room for docks, a full screen one covers them.")
	dock := openDock(s, whole)
	if r := s.rect(dock); r != image.Rect(0, whole.Max.Y-40, whole.Max.X, whole.Max.Y) {
		d.fail("the dock at the bottom", fmt.Sprint(r))
	}
	s.keys(super, ui.KeyUp)
	d.until("a large window leaves room", func() bool { return s.rect(a) == image.Rect(0, titleH, whole.Max.X, whole.Max.Y-40) })
	if !s.above(dock, a) {
		d.fail("the dock over the maximized window", "it is covered")
	}
	s.keys(super, 'f')
	d.until("a full screen covers it", func() bool { return s.above(a, dock) && s.rect(a) == whole })
	s.keys(super, 'f')
	d.until("the dock is back", func() bool { return s.above(dock, a) })
	xproto.DestroyWindow(x.Conn, dock)
	d.until("the room is used", func() bool { return s.rect(a).Max.Y == whole.Max.Y })
	s.keys(super, ui.KeyDown)
}

// titleButtons finds the buttons at the right of the title, from left to right.
func (s *screen) titleButtons(d *desktop, w xproto.Window) []image.Point {
	s.Helper()
	r := s.rect(w)
	band := image.Rect(r.Min.X+2, r.Min.Y-titleH+2, r.Max.X-2, r.Min.Y-2)
	img := d.Grab(band)
	counts := map[color.RGBA]int{}
	for y := band.Min.Y; y < band.Max.Y; y++ {
		for x := band.Min.X; x < band.Max.X; x++ {
			c := img.RGBAAt(x, y)
			c.A = 255
			counts[c]++
		}
	}
	var bg color.RGBA
	best := -1
	for c, n := range counts {
		if n > best {
			bg, best = c, n
		}
	}
	ink := func(x, y int) bool {
		c := img.RGBAAt(x, y)
		return abs(int(c.R)-int(bg.R))+abs(int(c.G)-int(bg.G))+abs(int(c.B)-int(bg.B)) > 45
	}
	type span struct{ a, b int }
	var runs []span
	for x := band.Min.X; x < band.Max.X; x++ {
		on := false
		for y := band.Min.Y; y < band.Max.Y && !on; y++ {
			on = ink(x, y)
		}
		if on {
			if len(runs) > 0 && x == runs[len(runs)-1].b {
				runs[len(runs)-1].b = x + 1
			} else {
				runs = append(runs, span{x, x + 1})
			}
		}
	}
	var groups []span
	for _, rn := range runs {
		if len(groups) > 0 && rn.a-groups[len(groups)-1].b <= 6 {
			groups[len(groups)-1].b = rn.b
		} else {
			groups = append(groups, rn)
		}
	}
	var glyphs []span
	for _, g := range groups {
		if g.b-g.a >= 2 {
			glyphs = append(glyphs, g)
		}
	}
	if len(glyphs) == 0 {
		return nil
	}
	// The buttons are the evenly spaced cluster on the right, apart from the title.
	center := func(g span) int { return (g.a + g.b) / 2 }
	i := len(glyphs) - 1
	if i > 0 {
		step := center(glyphs[i]) - center(glyphs[i-1])
		if step > 0 {
			for i > 0 {
				gap := center(glyphs[i]) - center(glyphs[i-1])
				if gap < step-step/4 || gap > step+step/4 {
					break
				}
				i--
			}
		}
	}
	var out []image.Point
	for _, g := range glyphs[i:] {
		minY, maxY := band.Max.Y, band.Min.Y
		for y := band.Min.Y; y < band.Max.Y; y++ {
			for x := g.a; x < g.b; x++ {
				if ink(x, y) {
					if y < minY {
						minY = y
					}
					if y+1 > maxY {
						maxY = y + 1
					}
				}
			}
		}
		out = append(out, image.Pt((g.a+g.b)/2, (minY+maxY)/2))
	}
	return out
}

// menuWords reads the lines of the window menu.
func menuWords(d *desktop) []string {
	var words []string
	for _, w := range d.Windows("aura-menu") {
		img := d.Grab(d.Rect(w))
		for _, psm := range []string{"6", "11"} {
			lines, err := ocrLines(img, psm)
			if err != nil {
				continue
			}
			for _, l := range lines {
				words = append(words, strings.ReplaceAll(norm(l.Text), " ", ""))
			}
		}
	}
	return words
}

func menuHas(word string, words []string) bool {
	q := strings.ReplaceAll(norm(word), " ", "")
	for _, w := range words {
		if strings.Contains(w, q) {
			return true
		}
	}
	return false
}

// expectMenu waits until the window menu offers all of present and none of absent.
func expectMenu(d *desktop, present, absent []string) {
	d.Helper()
	waitFor(d, fmt.Sprintf("the window menu offers %v and not %v", present, absent), func() (bool, string, bool) {
		if len(d.Windows("aura-menu")) == 0 {
			return true, "no menu", false
		}
		words := menuWords(d)
		var missing, extra []string
		for _, p := range present {
			if !menuHas(p, words) {
				missing = append(missing, p)
			}
		}
		for _, a := range absent {
			if menuHas(a, words) {
				extra = append(extra, a)
			}
		}
		return true, fmt.Sprintf("missing %v, unwanted %v, lines %q", missing, extra, words), len(missing) == 0 && len(extra) == 0
	})
}

// expectTitleButtons waits until the title has want buttons at the right, and returns them.
func (s *screen) expectTitleButtons(d *desktop, w xproto.Window, want int) []image.Point {
	d.Helper()
	var buttons []image.Point
	waitFor(d, fmt.Sprintf("%d title buttons", want), func() (bool, string, bool) {
		buttons = s.titleButtons(d, w)
		return true, fmt.Sprint(buttons), len(buttons) == want
	})
	return buttons
}

// checkTitleMenuButton expects want buttons in the title, and clicks the first one to open the window menu.
func (s *screen) checkTitleMenuButton(d *desktop, w xproto.Window, want int) {
	s.Helper()
	buttons := s.expectTitleButtons(d, w, want)
	s.button(1, buttons[0])
	d.until("the menu button opens the window menu", func() bool { return len(d.Windows("aura-menu")) > 0 })
	s.keys(ui.KeyEscape)
	d.until("the window menu closes", func() bool { return len(d.Windows("aura-menu")) == 0 })
}

func (s *screen) openFixed(title string, size image.Point) xproto.Window {
	return s.open(title, size, func(w xproto.Window) {
		n := make([]uint32, 18)
		n[0] = 16 | 32 // PMinSize | PMaxSize
		n[5], n[6], n[7], n[8] = uint32(size.X), uint32(size.Y), uint32(size.X), uint32(size.Y)
		s.x.Set32(w, "WM_NORMAL_HINTS", xproto.AtomWmSizeHints, n...)
	})
}

func (s *screen) openDialog(title string, size image.Point, parent xproto.Window) xproto.Window {
	return s.open(title, size, func(w xproto.Window) {
		if parent != 0 {
			s.x.Set32(w, "WM_TRANSIENT_FOR", xproto.AtomWindow, uint32(parent))
			s.x.Set32(w, "_NET_WM_STATE", xproto.AtomAtom, uint32(s.x.Atom("_NET_WM_STATE_MODAL")))
		}
		s.x.SetType(w, "DIALOG")
	})
}

func closeMenu(d *desktop, s *screen) {
	d.Helper()
	s.keys(ui.KeyEscape)
	d.until("the window menu closes", func() bool { return len(d.Windows("aura-menu")) == 0 })
}

// spec: windows/menu
func TestWindowsMenu(t *testing.T) {
	d := newDesktop(t)
	s := &screen{T: t, x: d.X}
	d.cfg("session").set("panel = true\ndock = false")
	d.cfg("panel").set("position = top\nheight = 40\nmenu = false\ntitle = true\nautohide = false")
	d.cfg("wm").set("key.super+m = :menu")
	d.start()
	x := d.X

	a := s.open("one", image.Pt(400, 300), nil)
	d.until("the normal window is active", s.isActive(a))

	d.step("Every window with a frame, also a fixed-size one or a dialog, has a menu button in the title.")
	s.checkTitleMenuButton(d, a, 4)
	fixed := s.openFixed("fixed", image.Pt(400, 200))
	d.until("the fixed-size window is active", s.isActive(fixed))
	s.checkTitleMenuButton(d, fixed, 2)
	xproto.DestroyWindow(x.Conn, fixed)
	alone := s.openDialog("alone", image.Pt(400, 160), 0)
	d.until("the standalone dialog is active", s.isActive(alone))
	s.checkTitleMenuButton(d, alone, 4)
	xproto.DestroyWindow(x.Conn, alone)
	ask := s.openDialog("ask", image.Pt(400, 160), a)
	d.until("the dialog is active", s.isActive(ask))
	s.checkTitleMenuButton(d, ask, 2)
	xproto.DestroyWindow(x.Conn, ask)

	d.step("The menu button is in the group on the right of the title, left of minimize, maximize and close.")
	x.Ask(a, "_NET_ACTIVE_WINDOW", 2, 0, 0)
	d.until("the window is active", s.isActive(a))
	buttons := s.expectTitleButtons(d, a, 4)
	s.button(1, buttons[0])
	d.until("the first button opens the window menu", func() bool { return len(d.Windows("aura-menu")) > 0 })
	closeMenu(d, s)
	ar := s.rect(a)
	foundMinimize := false
	for _, b := range buttons[1:] {
		if b.X <= buttons[0].X {
			continue
		}
		spare := s.open("spare", image.Pt(400, 200), nil)
		d.until("the spare window is active", s.isActive(spare))
		sr := s.rect(spare)
		at := image.Pt(sr.Min.X+b.X-ar.Min.X, sr.Min.Y+b.Y-ar.Min.Y)
		s.button(1, at)
		minimized := false
		for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(15 * time.Millisecond) {
			if s.has(spare, "HIDDEN") {
				minimized = true
				break
			}
		}
		xproto.DestroyWindow(x.Conn, spare)
		if minimized {
			foundMinimize = true
			break
		}
	}
	if !foundMinimize {
		d.fail("a minimize button to the right of the menu button", fmt.Sprint(buttons))
	}

	d.step("The menu button opens the window menu, as a right click on the title and the :menu key do.")
	x.Ask(a, "_NET_ACTIVE_WINDOW", 2, 0, 0)
	d.until("the window is active", s.isActive(a))
	s.button(1, s.titleButtons(d, a)[0])
	d.text("minim").isThere()
	closeMenu(d, s)
	ar = s.rect(a)
	s.button(3, ar.Min.Add(image.Pt(80, -titleH/2)))
	d.text("minim").isThere()
	closeMenu(d, s)
	s.keys(super, 'm')
	d.text("minim").isThere()
	closeMenu(d, s)

	d.step("The window menu offers minimize, maximized, full screen, always on top, close and force quit.")
	x.Ask(a, "_NET_ACTIVE_WINDOW", 2, 0, 0)
	d.until("the window is active", s.isActive(a))
	all := []string{"minim", "maxim", "full", "top", "close", "quit"}
	s.button(1, s.titleButtons(d, a)[0])
	expectMenu(d, all, nil)
	closeMenu(d, s)

	d.step("An item in the window menu that is on has a mark.")
	s.button(1, s.titleButtons(d, a)[0])
	d.text("Maximized").isThere()
	d.text("Maximized").colour("accent").isGone()
	closeMenu(d, s)
	s.keys(super, ui.KeyUp)
	d.until("the window is maximized", func() bool { return s.has(a, "MAXIMIZED_VERT") })
	s.button(1, s.titleButtons(d, a)[0])
	d.text("Maximized").isThere()
	d.text("Maximized").colour("accent").isThere()
	closeMenu(d, s)
	s.keys(super, ui.KeyDown)
	d.until("the window is restored", func() bool { return !s.has(a, "MAXIMIZED_VERT") })

	d.step("In a dialog that belongs to a window or a fixed-size window the window menu has no maximized and no full screen, and keeps always on top.")
	kept := []string{"minim", "top", "close", "quit"}
	gone := []string{"maxim", "full"}
	fixed = s.openFixed("fixed", image.Pt(400, 200))
	d.until("the fixed-size window is active", s.isActive(fixed))
	s.button(1, s.titleButtons(d, fixed)[0])
	expectMenu(d, kept, gone)
	closeMenu(d, s)
	xproto.DestroyWindow(x.Conn, fixed)
	dyn := s.open("dyn", image.Pt(400, 200), nil)
	d.until("the changing window is active", s.isActive(dyn))
	s.expectTitleButtons(d, dyn, 4)
	r := s.rect(dyn)
	n := make([]uint32, 18)
	n[0] = 16 | 32 // PMinSize | PMaxSize
	n[5], n[6], n[7], n[8] = uint32(r.Dx()), uint32(r.Dy()), uint32(r.Dx()), uint32(r.Dy())
	x.Set32(dyn, "WM_NORMAL_HINTS", xproto.AtomWmSizeHints, n...)
	x.Sync()
	s.expectTitleButtons(d, dyn, 2)
	s.button(1, s.titleButtons(d, dyn)[0])
	expectMenu(d, kept, gone)
	closeMenu(d, s)
	xproto.DestroyWindow(x.Conn, dyn)
	alone = s.openDialog("alone", image.Pt(400, 160), 0)
	d.until("the standalone dialog is active", s.isActive(alone))
	s.button(1, s.titleButtons(d, alone)[0])
	expectMenu(d, all, nil)
	closeMenu(d, s)
	xproto.DestroyWindow(x.Conn, alone)
	ask = s.openDialog("ask", image.Pt(400, 160), a)
	d.until("the dialog is active", s.isActive(ask))
	s.button(1, s.titleButtons(d, ask)[0])
	expectMenu(d, kept, gone)
	closeMenu(d, s)

	d.step("The window menu acts on the window whose menu button or title was clicked, even if its dialog has focus; from the panel or :menu it acts on the active one.")
	x.Ask(ask, "_NET_ACTIVE_WINDOW", 2, 0, 0)
	d.until("the dialog has the focus", s.isActive(ask))
	ar = s.rect(a)
	s.button(3, ar.Min.Add(image.Pt(80, -titleH/2)))
	d.text("Always on top").isThere()
	d.text("Always on top").click()
	d.until("the window menu closes", func() bool { return len(d.Windows("aura-menu")) == 0 })
	d.until("the clicked window is always on top", func() bool { return s.has(a, "ABOVE") })
	x.Ask(ask, "_NET_ACTIVE_WINDOW", 2, 0, 0)
	d.until("the dialog has the focus again", s.isActive(ask))
	s.button(1, s.titleButtons(d, a)[0])
	d.text("Always on top").isThere()
	d.text("Always on top").click()
	d.until("the window menu closes", func() bool { return len(d.Windows("aura-menu")) == 0 })
	d.until("the clicked window is not always on top", func() bool { return !s.has(a, "ABOVE") })
	x.Ask(ask, "_NET_ACTIVE_WINDOW", 2, 0, 0)
	d.until("the dialog has the focus for the panel", s.isActive(ask))
	panelWas := s.has(ask, "ABOVE")
	d.word("ask").click(right)
	d.text("Always on top").isThere()
	d.text("Always on top").click()
	d.until("the window menu closes", func() bool { return len(d.Windows("aura-menu")) == 0 })
	d.until("the panel menu acts on the active window", func() bool { return s.has(ask, "ABOVE") != panelWas })
	x.Ask(ask, "_NET_ACTIVE_WINDOW", 2, 0, 0)
	d.until("the dialog has the focus once more", s.isActive(ask))
	was := s.has(ask, "ABOVE")
	s.keys(super, 'm')
	d.text("Always on top").isThere()
	d.text("Always on top").click()
	d.until("the window menu closes", func() bool { return len(d.Windows("aura-menu")) == 0 })
	d.until("the active window gets the action", func() bool { return s.has(ask, "ABOVE") != was })
}

// spec: windows/focus
func TestWindowsFocus(t *testing.T) {
	d := newDesktop(t)
	s := &screen{T: t, x: d.X}
	d.start()
	x := d.X
	a := s.open("one", image.Pt(400, 300), nil)
	b := s.open("two", image.Pt(300, 200), nil)
	d.until("the second one is active", s.isActive(b))

	d.step("A click makes a window active and brings it to the front.")
	s.button(1, s.rect(a).Min.Add(image.Pt(20, 20)))
	d.until("the first one is active and in front", func() bool { return s.isActive(a)() && s.above(a, b) })

	d.step("When a window closes or is minimized, the last one used before is active.")
	s.keys(super, ui.KeyDown)
	d.until("the other one is active", s.isActive(b))
	x.Ask(a, "_NET_ACTIVE_WINDOW", 2, 0, 0)
	d.until("it is back", s.isActive(a))
	n := s.open("new", image.Pt(200, 150), nil)
	d.until("a new window is active", s.isActive(n))
	xproto.DestroyWindow(x.Conn, n)
	d.until("the last one is active", s.isActive(a))

	d.step("A dock never takes the focus.")
	dock := openDock(s, x.Whole())
	time.Sleep(200 * time.Millisecond) // it would take the focus now
	if !s.isActive(a)() {
		d.fail("the window still active", "it is not")
	}
	s.button(1, s.rect(dock).Min.Add(image.Pt(20, 20)))
	time.Sleep(200 * time.Millisecond)
	if !s.isActive(a)() {
		d.fail("the window still active after a click on the dock", "it is not")
	}
	xproto.DestroyWindow(x.Conn, dock)

	d.step("Showing the desktop hides all windows, and brings them back in the same order.")
	visible := func(w xproto.Window) bool {
		at, err := xproto.GetWindowAttributes(x.Conn, w).Reply()
		return err == nil && at.MapState == xproto.MapStateViewable
	}
	hidden := func() bool { return s.active() == 0 && !visible(a) && !visible(b) }
	s.keys(super, 'd')
	d.until("all are hidden", hidden)
	s.keys(super, 'd')
	d.until("they are back in the same order", func() bool {
		return s.isActive(a)() && s.above(a, b) && visible(a) && visible(b)
	})
	s.keys(super, 'd')
	d.until("all are hidden again", hidden)
	n = s.open("new", image.Pt(200, 150), nil)
	d.until("a new window is active and in front", func() bool { return s.isActive(n)() && s.above(n, a) })
	xproto.DestroyWindow(x.Conn, n)
	d.until("the last one is active", s.isActive(a))

	d.step("Closing a window asks its program, which may have unsaved files.")
	events := x.Events()
	s.keys(alt, f4)
	for late := time.After(3 * time.Second); ; {
		select {
		case ev := <-events:
			if x.Asked(ev) {
				return
			}
		case <-late:
			d.fail("the program is asked", "it is not")
		}
	}
}

// spec: windows/recovery
func TestWindowsRecovery(t *testing.T) {
	d := newDesktop(t)
	x := d.X
	s := &screen{T: t, x: x}
	s.run() // alone, as the session would start it again too soon
	defer func() { s.proc.Process.Kill(); s.proc.Wait() }()
	a := s.open("one", image.Pt(400, 300), nil)
	d.until("the first one is active", s.isActive(a))
	b := s.open("two", image.Pt(300, 200), nil)
	d.until("the second one is active", s.isActive(b))
	was, other := s.rect(a), s.rect(b)
	x.Ask(b, "WM_CHANGE_STATE", iconicState)
	d.until("one is minimized, the other active", func() bool { return s.has(b, "HIDDEN") && s.isActive(a)() })
	s.keys(super, ui.KeyLeft)
	d.until("the left half", func() bool { return s.rect(a) != was })
	half := s.rect(a)
	s.proc.Process.Kill()
	s.proc.Wait()
	d.until("it is gone", func() bool { return !x.WindowManager() })
	s.run()

	d.step("Windows are where they were, also the minimized ones.")
	d.until("the frame is back", func() bool { return s.rect(a) == half && framed(x, a) })
	d.until("the other one is minimized", func() bool {
		w, err := xproto.GetWindowAttributes(x.Conn, b).Reply()
		return err == nil && w.MapState != xproto.MapStateViewable && s.has(b, "HIDDEN")
	})
	if v := x.Prop32(x.Root, "_NET_CLIENT_LIST"); len(v) != 2 {
		d.fail("two windows in the list", fmt.Sprint(v))
	}

	d.step("The same window is active.")
	d.until("it is active", s.isActive(a))

	d.step("A window in half of the screen can still get its own size back.")
	s.keys(super, ui.KeyDown)
	placed(d, s, a, was)
	x.Ask(b, "_NET_ACTIVE_WINDOW", 2, 0, 0)
	placed(d, s, b, other)
}

// openEarly makes a window before there is a window manager.
func (s *screen) openEarly() xproto.Window {
	w, _, _ := s.x.Normal("test", "early", image.Pt(300, 200), image.Pt(50, 50), nil, 0)
	s.x.Move(w, image.Rect(200, 150, 500, 350))
	xproto.MapWindow(s.x.Conn, w)
	s.x.Sync()
	return w
}
