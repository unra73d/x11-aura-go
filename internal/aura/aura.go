// Package aura draws the light around a window. The light lives in a window of its own under the lit one,
// or in the picture of a window that draws it itself.
package aura

import (
	"image"
	"image/color"
	"math"
	"time"

	"github.com/jezek/xgb/shape"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/light"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// The light around every window.
const (
	reach   = 60 // how far the light goes
	inset   = 20 // how far it goes inside, when the window is not at the edge of the screen
	bloom   = 900 * time.Millisecond
	frame   = 50 * time.Millisecond
	breathe = 12 * time.Second // a light that stays does not move forever
)

const strength = .8

var urgentColor = color.NRGBA{R: 0xff, G: 0x3b, B: 0x20, A: 0xff}

// Place is the shape of the lit window and the screen it is on.
type Place struct {
	Rect   image.Rectangle // of the lit window
	Round  int             // its corner radius
	Screen image.Rectangle // bounds of the screen it is on
	Below  xproto.Window   // if not zero, the light stays under this window
}

// Light is the light around one window.
type Light struct {
	x    *ui.X // nil when it is drawn into the window's own pictures
	name string
	win  xproto.Window
	gc   xproto.Gcontext

	theme  conf.Theme
	urgent bool

	ring  light.Ring
	img   *image.RGBA
	place Place

	born   time.Time
	power  float64
	want   float64
	wanted bool // the window wants the light
}

// Available reports whether the screen can show a light in a window of its own.
func Available(x *ui.X) bool {
	return x.Composited() && ui.Extension(x.Conn, "SHAPE") == nil
}

// Window prepares a light in a window of its own. It returns nil when there is no
// compositor or the screen cannot make the window let clicks through.
func Window(x *ui.X, theme conf.Theme, name string) *Light {
	if !Available(x) {
		return nil
	}
	l := &Light{x: x, name: name, theme: theme}
	l.look()
	return l
}

// Picture prepares a light that a window draws into its own pictures.
func Picture(theme conf.Theme) *Light {
	l := &Light{theme: theme}
	l.look()
	return l
}

func (l *Light) look() {
	l.ring.Rays = light.Rays(l.theme)
	if l.urgent {
		l.ring.Colors = light.Shades(urgentColor)
	} else {
		l.ring.Colors = light.Of(l.theme)
	}
}

// SetUrgent makes the light red, as around a critical notification.
func (l *Light) SetUrgent(on bool) {
	if l == nil || l.urgent == on {
		return
	}
	l.urgent = on
	l.look()
	l.redraw()
}

// SetTheme changes the colours and the shape of the light, and draws it again if it is open.
func (l *Light) SetTheme(t conf.Theme) {
	if l == nil {
		return
	}
	l.theme = t
	l.look()
	l.redraw()
}

func (l *Light) redraw() {
	if l.wanted && l.win != 0 {
		l.render(time.Since(l.born), l.power)
	}
}

// Show tells the light where the lit window is. It returns false when the screen cannot show it.
func (l *Light) Show(p Place) bool {
	if l == nil {
		return false
	}
	l.geom(p)
	if l.x == nil {
		if !l.wanted {
			l.start()
		}
		return true
	}
	if !l.x.Composited() {
		l.destroy()
		return false
	}
	if l.win == 0 && !l.create() {
		return false
	}
	if !l.wanted {
		l.start()
	}
	l.mapWindow()
	return true
}

// Hide removes the light. Show can bring it back.
func (l *Light) Hide() {
	if l == nil {
		return
	}
	l.wanted = false
	l.destroy()
}

func (l *Light) start() {
	l.wanted = true
	l.born = time.Now()
	l.power = 0
}

func (l *Light) geom(p Place) {
	l.place = p
	l.ring.Size = p.Rect.Size()
	l.ring.Round = p.Round
	l.ring.Out = reach
	l.ring.In = inner(p.Rect, p.Screen)
	if l.x != nil {
		size := p.Rect.Size().Add(image.Pt(2*reach, 2*reach))
		if l.img == nil || l.img.Rect.Size() != size {
			l.img = image.NewRGBA(image.Rectangle{Max: size})
		}
	}
}

// inner is how far the light may go inside the window on each side. Where the window touches the
// edge of the screen, the light goes inside instead of being cut off.
func inner(r, screen image.Rectangle) (in [4]int) {
	in = [4]int{inset, inset, inset, inset}
	if r.Min.Y <= screen.Min.Y {
		in[0] = reach
	}
	if r.Max.X >= screen.Max.X {
		in[1] = reach
	}
	if r.Max.Y >= screen.Max.Y {
		in[2] = reach
	}
	if r.Min.X <= screen.Min.X {
		in[3] = reach
	}
	return in
}

func (l *Light) create() bool {
	if l.x == nil || !Available(l.x) {
		return false
	}
	l.win, l.gc = l.x.Window(l.name, true, 0)
	l.x.SetType(l.win, "NOTIFICATION")
	// Clicks go through.
	shape.Rectangles(l.x.Conn, shape.SoSet, shape.SkInput, xproto.ClipOrderingUnsorted, l.win, 0, 0, nil)
	return true
}

func (l *Light) destroy() {
	if l.win != 0 {
		xproto.FreeGC(l.x.Conn, l.gc)
		xproto.DestroyWindow(l.x.Conn, l.win)
		l.win, l.gc = 0, 0
	}
}

func (l *Light) mapWindow() {
	l.x.Move(l.win, l.place.Rect.Inset(-reach))
	if l.place.Below != 0 {
		xproto.ConfigureWindow(l.x.Conn, l.win, xproto.ConfigWindowSibling|xproto.ConfigWindowStackMode,
			[]uint32{uint32(l.place.Below), xproto.StackModeBelow})
		xproto.MapWindow(l.x.Conn, l.win)
		return
	}
	l.x.Raise(l.win)
}

// Draw moves the light to now, with the wanted strength between 0 and 1. Keep tells that the window
// still wants it to move when nothing else changes. It returns how long until the next frame and
// whether the light still moves.
func (l *Light) Draw(now time.Time, want float64, keep bool) (time.Duration, bool) {
	if l == nil || !l.wanted {
		return 0, false
	}
	if l.x != nil {
		if !l.x.Composited() {
			l.destroy()
			return 0, false
		}
		if l.win == 0 {
			if !l.create() {
				return 0, false
			}
			l.mapWindow()
		}
	}
	age := now.Sub(l.born)
	moves := keep
	if age < bloom { // like a sound: it is there at once, and swings out
		t := 1 - float64(age)/float64(bloom)
		l.power = want * (1 + 1.2*t*t)
		moves = true
	} else {
		l.power += (want - l.power) * .3 // the light follows without jumps
		if math.Abs(want-l.power) > .02 {
			moves = true
		}
		if !keep && age < breathe {
			moves = true
		}
	}
	l.render(age, l.power)
	return frame, moves
}

func (l *Light) render(age time.Duration, power float64) {
	l.ring.Set(age.Seconds(), power, strength)
	if l.x == nil || l.win == 0 || l.img == nil {
		return
	}
	clear(l.img.Pix)
	l.ring.Draw(l.img, image.Pt(reach, reach))
	l.x.Put(l.win, l.gc, l.img)
}

// Paint draws the light into a picture of the screen, aligned with its window.
func (l *Light) Paint(img *image.RGBA) {
	if l == nil || img == nil {
		return
	}
	l.ring.Draw(img, l.place.Rect.Min)
}

// Rect is the rectangle of the lit window.
func (l *Light) Rect() image.Rectangle { return l.place.Rect }

// Extent is the rectangle that the light can reach, outside the window and inside it.
func (l *Light) Extent() image.Rectangle { return l.place.Rect.Inset(-reach) }

// Strips are the parts of the screen that the light reaches, for a window that draws it itself. The
// first one has room for the label.
func (l *Light) Strips() (list [4]image.Rectangle) {
	r, o, in := l.place.Rect, l.Extent(), l.ring.In
	i := image.Rectangle{Min: r.Min.Add(image.Pt(in[3], in[0])), Max: r.Max.Sub(image.Pt(in[1], in[2]))}
	if i.Dx() < 0 {
		i.Min.X = (r.Min.X + r.Max.X) / 2
		i.Max.X = i.Min.X
	}
	if i.Dy() < 0 {
		i.Min.Y = (r.Min.Y + r.Max.Y) / 2
		i.Max.Y = i.Min.Y
	}
	return [4]image.Rectangle{
		image.Rect(o.Min.X, o.Min.Y, o.Max.X, i.Min.Y),
		image.Rect(o.Min.X, i.Max.Y, o.Max.X, o.Max.Y),
		image.Rect(o.Min.X, i.Min.Y, i.Min.X, i.Max.Y),
		image.Rect(i.Max.X, i.Min.Y, o.Max.X, i.Max.Y),
	}
}
