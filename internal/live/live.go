// Package live moves the light of the northern lights in the wallpaper. The X server has the sky twice, with weak and
// with strong light. Two soft patterns drift over it against each other, and let the strong one through. So a
// frame is only a few commands, and the graphics card does the work.
package live

import (
	"errors"
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jezek/xgb/dpms"
	"github.com/jezek/xgb/render"
	"github.com/jezek/xgb/shape"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/part"
	"github.com/unra73d/x11-aura-go/internal/sky"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const power = "/sys/class/power_supply"

// Property of the root window has the weak and the strong picture, and their width and height.
const Property = "_AURA_SKY"

const (
	perSecond = 15
	look      = 2 * time.Second // how often it checks if anybody can see it
	speed     = .65
	wide      = 512 // of a pattern
	high      = 128
)

type scene struct {
	x        *ui.X
	rgb, a8  render.Pictformat
	hasDpms  bool
	patterns [2]render.Picture
	sky      []uint32

	win                     xproto.Window
	dim, bright, out, front render.Picture
	w, h                    uint16
}

// Run moves the sky while it can be seen.
func Run(p *part.Part, locked func() bool) error {
	x, err := p.Open()
	if err != nil {
		return err
	}
	for _, n := range []string{"RENDER", "SHAPE"} {
		if err := ui.Extension(x.Conn, n); err != nil {
			return err
		}
	}
	s := &scene{x: x, hasDpms: ui.Extension(x.Conn, "DPMS") == nil}
	if err := s.formats(); err != nil {
		return err
	}
	s.makePatterns(sky.Own())
	xproto.ChangeWindowAttributes(x.Conn, x.Root, xproto.CwEventMask, []uint32{xproto.EventMaskPropertyChange})
	events := p.Events(x)
	property := x.Atom(Property)
	s.load()

	tick := time.NewTicker(time.Second / perSecond)
	defer tick.Stop()
	check := time.NewTicker(look)
	defer check.Stop()
	seconds, moving := 0., true
	update := func() {
		seen := s.win != 0 && s.seen() && !onBattery(power) && !locked()
		if seen && !moving {
			tick.Reset(time.Second / perSecond)
		} else if !seen && moving {
			tick.Stop()
		}
		moving = seen
		if s.win != 0 { // below a window that has gone to the bottom meanwhile
			xproto.ConfigureWindow(x.Conn, s.win, xproto.ConfigWindowStackMode, []uint32{xproto.StackModeBelow})
		}
	}
	// These change when windows go away or come back.
	places := []xproto.Atom{x.Atom("_NET_SHOWING_DESKTOP"), x.Atom("_NET_ACTIVE_WINDOW"), x.Atom("_NET_CURRENT_DESKTOP")}
	var soon <-chan time.Time
	for {
		select {
		case <-p.Done():
			return p.Err()
		case <-p.Reload: // the wallpaper is drawn again, and the property tells when
		case <-check.C:
			update()
		case <-soon:
			soon = nil
			update()
		case <-tick.C:
			if s.win != 0 {
				seconds += speed / perSecond
				s.draw(seconds)
			}
		case ev, ok := <-events:
			if !ok {
				return errors.New("lost the X connection")
			}
			e, ok := ev.(xproto.PropertyNotifyEvent)
			switch {
			case !ok:
			case e.Atom == property:
				s.load()
				s.draw(seconds)
			case soon == nil && slices.Contains(places, e.Atom):
				soon = time.After(200 * time.Millisecond) // the window manager is still at it
			}
		}
	}
}

func (s *scene) formats() error {
	f, err := render.QueryPictFormats(s.x.Conn).Reply()
	if err != nil {
		return err
	}
	for _, p := range f.Formats {
		switch d := p.Direct; {
		case p.Depth == 24 && d.RedShift == 16 && d.AlphaMask == 0:
			s.rgb = p.Id
		case p.Depth == 8 && d.AlphaMask == 0xff:
			s.a8 = p.Id
		}
	}
	if s.rgb == 0 || s.a8 == 0 || xproto.Setup(s.x.Conn).DefaultScreen(s.x.Conn).RootDepth != 24 {
		return errors.New("the moving sky needs a screen with 24 bits")
	}
	return nil
}

// load takes new pictures, or none.
func (s *scene) load() {
	c := s.x.Conn
	v := s.x.Prop32(s.x.Root, Property)
	if s.win != 0 {
		for _, q := range []render.Picture{s.dim, s.bright, s.out, s.front} {
			render.FreePicture(c, q)
		}
		xproto.DestroyWindow(c, s.win)
		s.win = 0
	}
	if len(v) != 4 {
		return
	}
	s.w, s.h = uint16(v[2]), uint16(v[3])
	s.win, _ = xproto.NewWindowId(c)
	// Without a background, the still picture stays until the first frame. The window manager does not see the
	// window, and clicks go through it to the desktop.
	xproto.CreateWindow(c, 0, s.win, s.x.Root, 0, 0, s.w, s.h, 0, xproto.WindowClassInputOutput, 0, xproto.CwOverrideRedirect, []uint32{1})
	s.x.SetStr(s.win, "WM_CLASS", "STRING", "aura-sky\x00Aura-sky\x00")
	s.x.SetType(s.win, "DESKTOP")
	shape.Rectangles(c, shape.SoSet, shape.SkInput, xproto.ClipOrderingUnsorted, s.win, 0, 0, nil)
	xproto.ConfigureWindow(c, s.win, xproto.ConfigWindowStackMode, []uint32{xproto.StackModeBelow})
	xproto.MapWindow(c, s.win)
	s.dim, s.bright = s.picture(xproto.Drawable(v[0])), s.picture(xproto.Drawable(v[1]))
	s.front = s.picture(xproto.Drawable(s.win))
	pix, _ := xproto.NewPixmapId(c)
	xproto.CreatePixmap(c, 24, pix, xproto.Drawable(s.x.Root), s.w, s.h)
	s.out = s.picture(xproto.Drawable(pix))
	xproto.FreePixmap(c, pix) // the picture keeps it
}

func (s *scene) picture(d xproto.Drawable) render.Picture {
	q, _ := render.NewPictureId(s.x.Conn)
	render.CreatePicture(s.x.Conn, q, d, s.rgb, 0, nil)
	return q
}

func (s *scene) draw(t float64) {
	if s.win == 0 {
		return
	}
	c, k := s.x.Conn, float64(s.h)/1080
	s.place(s.patterns[0], 2900*k, 2100*k, -26*t*k, 4*t*k)
	s.place(s.patterns[1], 2300*k, 2600*k, 15*t*k, 5*t*k)
	put := func(op byte, from, mask, to render.Picture) {
		render.Composite(c, op, from, mask, to, 0, 0, 0, 0, 0, 0, s.w, s.h)
	}
	put(render.PictOpSrc, s.dim, 0, s.out)
	put(render.PictOpOver, s.bright, s.patterns[0], s.out)
	put(render.PictOpOver, s.bright, s.patterns[1], s.out)
	put(render.PictOpSrc, s.out, 0, s.front)
	s.x.Sync() // never faster than the server
}

// place stretches a pattern to a size on the screen, and moves it.
func (s *scene) place(q render.Picture, w, h, dx, dy float64) {
	fixed := func(v float64) render.Fixed { return render.Fixed(math.Round(v * 65536)) }
	turn := func(d, size float64) float64 { return math.Mod(math.Mod(d, size)+size, size) / size }
	render.SetPictureTransform(s.x.Conn, q, render.Transform{Matrix11: fixed(wide / w), Matrix13: fixed(turn(dx, w) * wide),
		Matrix22: fixed(high / h), Matrix23: fixed(turn(dy, h) * high), Matrix33: fixed(1)})
}

// --- the patterns ---

func (s *scene) makePatterns(seed sky.Seed) {
	r := rand.New(rand.NewChaCha8(seed))
	both := func(cols, finer int, part, from, to, strong float64) render.Picture {
		a, b := pattern(r, cols, 2), pattern(r, finer, 2+cols%2)
		bytes := make([]byte, wide*high)
		for i := range bytes {
			t := max(0, min(1, (a[i]*(1-part)+b[i]*part-from)/(to-from)))
			bytes[i] = byte(255 * strong * t * t * (3 - 2*t))
		}
		return s.upload(bytes)
	}
	s.patterns[0] = both(7, 13, .35, .38, .72, .85) // wide waves
	s.patterns[1] = both(61, 23, .5, .48, .85, .6)  // rays
}

// pattern is smooth noise from 0 to 1. Its edges meet, so it can go on for ever.
func pattern(r *rand.Rand, cols, rows int) []float64 {
	grid := make([]float64, cols*rows)
	for i := range grid {
		grid[i] = r.Float64()
	}
	at := func(i, j int) float64 { return grid[j%rows*cols+i%cols] }
	ease := func(t float64) float64 { return t * t * (3 - 2*t) }
	out := make([]float64, wide*high)
	for y := range high {
		fy := float64(y*rows) / high
		j := int(fy)
		v := ease(fy - float64(j))
		for x := range wide {
			fx := float64(x*cols) / wide
			i := int(fx)
			u := ease(fx - float64(i))
			out[y*wide+x] = (at(i, j)*(1-u)+at(i+1, j)*u)*(1-v) + (at(i, j+1)*(1-u)+at(i+1, j+1)*u)*v
		}
	}
	return out
}

func (s *scene) upload(b []byte) render.Picture {
	c := s.x.Conn
	pix, _ := xproto.NewPixmapId(c)
	xproto.CreatePixmap(c, 8, pix, xproto.Drawable(s.x.Root), wide, high)
	gc, _ := xproto.NewGcontextId(c)
	xproto.CreateGC(c, gc, xproto.Drawable(pix), 0, nil)
	xproto.PutImage(c, xproto.ImageFormatZPixmap, xproto.Drawable(pix), gc, wide, high, 0, 0, 0, 8, b)
	q, _ := render.NewPictureId(c)
	render.CreatePicture(c, q, xproto.Drawable(pix), s.a8, render.CpRepeat, []uint32{render.RepeatNormal})
	render.SetPictureFilter(c, q, uint16(len("bilinear")), "bilinear", nil)
	xproto.FreeGC(c, gc)
	xproto.FreePixmap(c, pix)
	return q
}

// --- when to rest ---

// seen reports whether the screen is on, and some monitor is not covered by a large window.
func (s *scene) seen() bool {
	x := s.x
	if s.hasDpms {
		if i, err := dpms.Info(x.Conn).Reply(); err == nil && i.State && i.PowerLevel != dpms.DPMSModeOn {
			return false
		}
	}
	screens := x.Screens()
	for _, id := range x.Prop32(x.Root, "_NET_CLIENT_LIST") {
		w := xproto.Window(id)
		full := x.HasAtom(w, "_NET_WM_STATE", "_NET_WM_STATE_FULLSCREEN") ||
			x.HasAtom(w, "_NET_WM_STATE", "_NET_WM_STATE_MAXIMIZED_VERT") && x.HasAtom(w, "_NET_WM_STATE", "_NET_WM_STATE_MAXIMIZED_HORZ")
		if !full {
			continue
		}
		// Not so when it is minimized, on another desktop, or while the desktop is shown.
		if a, err := xproto.GetWindowAttributes(x.Conn, w).Reply(); err != nil || a.MapState != xproto.MapStateViewable {
			continue
		}
		g, err := xproto.GetGeometry(x.Conn, xproto.Drawable(w)).Reply()
		if err != nil {
			continue
		}
		at, err := xproto.TranslateCoordinates(x.Conn, w, x.Root, int16(g.Width/2), int16(g.Height/2)).Reply()
		if err != nil {
			continue
		}
		for i, m := range screens {
			if int(at.DstX) >= m.Min.X && int(at.DstX) < m.Max.X && int(at.DstY) >= m.Min.Y && int(at.DstY) < m.Max.Y {
				screens = append(screens[:i:i], screens[i+1:]...)
				break
			}
		}
	}
	return len(screens) > 0
}

// onBattery reports whether there is a power supply and none is plugged in.
func onBattery(dir string) bool {
	list, _ := filepath.Glob(filepath.Join(dir, "*", "online"))
	for _, p := range list {
		if b, err := os.ReadFile(p); err == nil && strings.TrimSpace(string(b)) != "0" {
			return false
		}
	}
	return len(list) > 0
}
