package wm

import (
	"fmt"
	"image"
	"os"
	"os/exec"
	"slices"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

func theme() conf.Theme { return conf.DefaultTheme() }

// screen is an X server only for this test. AURA_WM names the program, and AURA_TEST_DISPLAY the server.
type screen struct {
	*testing.T
	x    *ui.X
	proc *exec.Cmd
}

func (s *screen) run() {
	s.proc = exec.Command(os.Getenv("AURA_WM"))
	s.proc.Env = append(os.Environ(), "DISPLAY="+os.Getenv("AURA_TEST_DISPLAY"))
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

func TestScreen(t *testing.T) {
	d := os.Getenv("AURA_TEST_DISPLAY")
	if d == "" || os.Getenv("AURA_WM") == "" {
		t.Skip("AURA_TEST_DISPLAY and AURA_WM are not set")
	}
	t.Setenv("DISPLAY", d)
	x, err := ui.Open()
	if err != nil {
		t.Fatal(err)
	}
	s := &screen{T: t, x: x}
	if err := ui.Extension(x.Conn, "XTEST"); err != nil {
		t.Fatal(err)
	}
	early := s.openEarly()
	s.run()
	defer func() { s.proc.Process.Kill(); s.proc.Wait() }()
	whole := x.Whole()

	step := func(name string, f func(s *screen)) {
		t.Run(name, func(t *testing.T) {
			sub := &screen{T: t, x: x, proc: s.proc}
			f(sub)
			s.proc = sub.proc // it may have been started again
		})
	}
	framed := func(w xproto.Window) bool {
		e := x.Prop32(w, "_NET_FRAME_EXTENTS")
		return len(e) == 4 && e[2] == titleH+1
	}

	step("a window from before", func(s *screen) {
		s.until("it has a frame", func() bool { return framed(early) })
		s.until("it is active", s.isActive(early))
		if r := s.rect(early); r.Min != image.Pt(200, 150) {
			s.Error("it has moved: ", r)
		}
		xproto.DestroyWindow(x.Conn, early)
		s.until("nothing is active", func() bool { return s.active() == 0 })
	})

	a := s.open("one", image.Pt(400, 300), nil)
	step("a new window", func(s *screen) {
		s.until("it is active", s.isActive(a))
		o := inset{1, 1, titleH + 1, 1}.outside(s.rect(a))
		if c := o.Min.Add(o.Max).Div(2).Sub(whole.Max.Div(2)); abs(c.X) > 1 || abs(c.Y) > 1 {
			s.Error("not in the middle: ", o)
		}
	})
	b := s.open("two", image.Pt(300, 200), nil)
	step("a second one", func(s *screen) {
		s.until("it is active", s.isActive(b))
		if s.rect(a).Overlaps(s.rect(b)) {
			s.Error("it covers the first one: ", s.rect(a), s.rect(b))
		}
	})
	step("a click", func(s *screen) {
		s.button(1, s.rect(a).Min.Add(image.Pt(20, 20)))
		s.until("the first one is active", s.isActive(a))
		if !s.above(a, b) {
			s.Error("it is not on top")
		}
	})
	step("moving by the title", func(s *screen) {
		was := s.rect(a)
		from := was.Min.Add(image.Pt(100, -15))
		s.dragging(1, from, from.Add(image.Pt(-60, 45)))
		if got := s.rect(a); got != was.Add(image.Pt(-60, 45)) {
			s.Error(was, got)
		}
	})
	step("moving with alt", func(s *screen) {
		was := s.rect(a)
		from := was.Min.Add(image.Pt(100, 100))
		s.input(xproto.KeyPress, byte(x.Code(alt)), image.Point{})
		s.dragging(1, from, from.Add(image.Pt(30, -40)))
		end := s.rect(a).Max
		s.dragging(3, end.Sub(image.Pt(20, 20)), end.Add(image.Pt(5, 10)))
		s.input(xproto.KeyRelease, byte(x.Code(alt)), image.Point{})
		if got := s.rect(a); got.Min != was.Min.Add(image.Pt(30, -40)) || got.Size() != was.Size().Add(image.Pt(25, 30)) {
			s.Error(was, got)
		}
	})
	step("escape while moving", func(s *screen) {
		was := s.rect(a)
		from := was.Min.Add(image.Pt(100, -15))
		s.move(from)
		s.input(xproto.ButtonPress, 1, from)
		time.Sleep(60 * time.Millisecond)
		s.move(from.Add(image.Pt(50, 50)))
		s.keys(ui.KeyEscape)
		s.input(xproto.ButtonRelease, 1, from)
		if got := s.rect(a); got != was {
			s.Error(was, got)
		}
	})
	step("the size by the edge", func(s *screen) {
		was := s.rect(a)
		from := image.Pt(was.Min.X-4, was.Min.Y+100) // outside of the frame
		s.dragging(1, from, from.Add(image.Pt(-40, 0)))
		if got := s.rect(a); got != image.Rect(was.Min.X-40, was.Min.Y, was.Max.X, was.Max.Y) {
			s.Error(was, got)
		}
	})
	step("two clicks on the title", func(s *screen) {
		was := s.rect(a)
		p := was.Min.Add(image.Pt(100, -15))
		s.button(1, p)
		s.button(1, p)
		s.until("it is large", func() bool { return s.rect(a) == image.Rect(0, titleH, whole.Max.X, whole.Max.Y) })
		if !s.has(a, "MAXIMIZED_VERT") || !s.has(a, "MAXIMIZED_HORZ") {
			s.Error("the state is missing")
		}
		time.Sleep(ui.DoubleClick * time.Millisecond)
		s.button(1, image.Pt(whole.Max.X-buttonW*3/2, 10)) // the button for it
		s.until("it is as before", func() bool { return s.rect(a) == was })
	})
	step("moving to the edge", func(s *screen) {
		was := s.rect(a)
		from := was.Min.Add(image.Pt(100, -15))
		s.dragging(1, from, image.Pt(0, whole.Max.Y/2))
		s.until("it has the left half", func() bool {
			return inset{1, 1, titleH + 1, 1}.outside(s.rect(a)) == image.Rect(0, 0, whole.Max.X/2, whole.Max.Y)
		})
		from = s.rect(a).Min.Add(image.Pt(100, -15))
		s.dragging(1, from, from.Add(image.Pt(200, 200)))
		s.until("it has its own size again", func() bool { return s.rect(a).Size() == was.Size() })
	})
	step("the keys", func(s *screen) {
		was := s.rect(a)
		s.keys(super, ui.KeyRight)
		s.until("the right half", func() bool { return s.rect(a).Max.X == whole.Max.X-1 && s.rect(a).Dx() == whole.Max.X/2-2 })
		s.keys(super, ui.KeyUp)
		s.until("maximized", func() bool { return s.has(a, "MAXIMIZED_VERT") })
		s.keys(super, ui.KeyDown)
		s.until("as before", func() bool { return s.rect(a) == was })
		s.keys(super, 'f')
		s.until("the whole screen", func() bool { return s.rect(a) == whole })
		s.keys(super, 'f')
		s.until("as before", func() bool { return s.rect(a) == was })
		s.keys(super, ui.KeyDown)
		s.until("minimized", func() bool { return s.has(a, "HIDDEN") && x.Prop32(a, "WM_STATE")[0] == iconicState })
		s.until("the other one is active", s.isActive(b))
		x.Ask(a, "_NET_ACTIVE_WINDOW", 2, 0, 0)
		s.until("it is back", s.isActive(a))
	})
	step("two taps", func(s *screen) {
		was := s.rect(a)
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
			if s.until("maximized", func() bool { return s.has(a, "MAXIMIZED_VERT") }); s.rect(a) == was {
				s.Error("it has the old size")
			}
			s.keys(super, ui.KeyDown)
			s.until("as before", func() bool { return s.rect(a) == was })
			time.Sleep(ui.DoubleClick * time.Millisecond)
		}
	})
	step("the desktop", func(s *screen) {
		s.keys(super, 'd')
		s.until("no window has the focus", func() bool { return s.active() == 0 })
		s.keys(super, 'd')
		s.until("they are back", s.isActive(a))
		s.keys(super, 'd')
		s.until("they are hidden again", func() bool { return s.active() == 0 })
		n := s.open("new", image.Pt(200, 150), nil)
		s.until("a new window is active", s.isActive(n))
		if !s.above(n, a) {
			s.Error("it is not in front")
		}
		xproto.DestroyWindow(x.Conn, n)
		s.until("the last one is active", s.isActive(a))
	})
	step("a question", func(s *screen) {
		q := s.open("sure?", image.Pt(200, 100), func(w xproto.Window) {
			x.Set32(w, "WM_TRANSIENT_FOR", xproto.AtomWindow, uint32(a))
			x.SetType(w, "DIALOG")
			x.Set32(w, "_NET_WM_STATE", xproto.AtomAtom, uint32(x.Atom("_NET_WM_STATE_MODAL")))
		})
		s.until("it is active", s.isActive(q))
		if d := s.rect(q).Min.Add(s.rect(q).Max).Sub(s.rect(a).Min.Add(s.rect(a).Max)); abs(d.X) > 40 || abs(d.Y) > 40 {
			s.Error("it is not over its window: ", s.rect(q), s.rect(a))
		}
		x.Ask(b, "_NET_ACTIVE_WINDOW", 2, 0, 0)
		s.until("the other one is active", s.isActive(b))
		x.Ask(a, "_NET_ACTIVE_WINDOW", 2, 0, 0)
		s.until("the question comes first", s.isActive(q))
		if !s.above(q, a) || !s.above(a, b) {
			s.Error("wrong order")
		}
		xproto.UnmapWindow(x.Conn, q)
		s.until("its window is active", s.isActive(a))
	})
	step("a dock", func(s *screen) {
		dock := s.open("dock", image.Pt(whole.Max.X, 40), func(w xproto.Window) {
			x.SetType(w, "DOCK")
			n := make([]uint32, 18)
			n[0], n[2] = 4, uint32(whole.Max.Y-40)
			x.Set32(w, "WM_NORMAL_HINTS", xproto.AtomWmSizeHints, n...)
			x.Move(w, image.Rect(0, whole.Max.Y-40, whole.Max.X, whole.Max.Y))
			x.Set32(w, "_NET_WM_STRUT_PARTIAL", xproto.AtomCardinal, 0, 0, 0, 40, 0, 0, 0, 0, 0, 0, 0, uint32(whole.Max.X))
		})
		if r := s.rect(dock); r != image.Rect(0, whole.Max.Y-40, whole.Max.X, whole.Max.Y) {
			s.Error(r)
		}
		s.until("it does not take the focus", s.isActive(a))
		s.keys(super, ui.KeyUp)
		s.until("a large window leaves room", func() bool { return s.rect(a) == image.Rect(0, titleH, whole.Max.X, whole.Max.Y-40) })
		if !s.above(dock, a) {
			s.Error("the dock is covered")
		}
		s.keys(super, 'f')
		s.until("a full screen covers it", func() bool { return s.above(a, dock) && s.rect(a) == whole })
		s.keys(super, 'f')
		s.until("the dock is back", func() bool { return s.above(dock, a) })
		xproto.DestroyWindow(x.Conn, dock)
		s.until("the room is used", func() bool { return s.rect(a).Max.Y == whole.Max.Y })
		s.keys(super, ui.KeyDown)
	})
	step("a program moves itself", func(s *screen) {
		xproto.ConfigureWindow(x.Conn, b, xproto.ConfigWindowX|xproto.ConfigWindowY|xproto.ConfigWindowWidth, []uint32{40, 50, 350})
		s.until("it is there", func() bool { return s.rect(b) == image.Rect(41, 50+titleH+1, 391, 50+titleH+1+200) })
	})
	step("a program without a frame", func(s *screen) {
		p := s.open("plain", image.Pt(300, 200), func(w xproto.Window) { x.Set32(w, "_MOTIF_WM_HINTS", x.Atom("_MOTIF_WM_HINTS"), 2, 0, 0, 0, 0) })
		if framed(p) {
			s.Error("it has one")
		}
		was := s.rect(p)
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
		s.until("it has moved", func() bool { return s.rect(p) == was.Add(image.Pt(-40, 40)) })
		xproto.DestroyWindow(x.Conn, p)
	})
	step("a fall", func(s *screen) {
		x.Ask(a, "_NET_ACTIVE_WINDOW", 2, 0, 0)
		s.until("it is active", s.isActive(a))
		was, other := s.rect(a), s.rect(b)
		s.keys(super, ui.KeyLeft)
		x.Ask(b, "WM_CHANGE_STATE", iconicState)
		s.until("one is minimized", func() bool { return s.has(b, "HIDDEN") })
		half := s.rect(a)
		s.proc.Process.Kill()
		s.proc.Wait()
		s.until("it is gone", func() bool { return !x.WindowManager() })
		s.run()
		s.until("the frame is back", func() bool { return s.rect(a) == half && framed(a) })
		s.until("the other one is minimized", func() bool {
			w, err := xproto.GetWindowAttributes(x.Conn, b).Reply()
			return err == nil && w.MapState != xproto.MapStateViewable && s.has(b, "HIDDEN")
		})
		s.until("it is active", s.isActive(a))
		s.keys(super, ui.KeyDown)
		s.until("the size from before", func() bool { return s.rect(a) == was })
		x.Ask(b, "_NET_ACTIVE_WINDOW", 2, 0, 0)
		s.until("the other one is where it was", func() bool { return s.rect(b) == other })
	})
	step("closing", func(s *screen) {
		got := make(chan bool, 1)
		events := x.Events()
		go func() {
			for ev := range events {
				if x.Asked(ev) {
					got <- true
					return
				}
			}
		}()
		s.keys(alt, f4)
		select {
		case <-got:
		case <-time.After(2 * time.Second):
			s.Error("the program was not asked")
		}
	})
	if v := x.Prop32(x.Root, "_NET_CLIENT_LIST"); len(v) != 2 {
		t.Error("wrong list: ", fmt.Sprint(v))
	}
}

// openEarly makes a window before there is a window manager.
func (s *screen) openEarly() xproto.Window {
	w, _, _ := s.x.Normal("test", "early", image.Pt(300, 200), image.Pt(50, 50), nil, 0)
	s.x.Move(w, r(200, 150, 300, 200))
	xproto.MapWindow(s.x.Conn, w)
	s.x.Sync()
	return w
}
