package wheel

import (
	"image"
	"image/color"
	"math"
	"strings"
	"time"

	"github.com/jezek/xgb/shape"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/light"
	"github.com/unra73d/x11-aura-go/internal/pix"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"golang.org/x/image/draw"
)

// All sizes are given for a disc of this radius, and Px changes them for the real one.
const (
	Full     = 360
	inner    = 178 // of the middle, which stays free
	orbit    = 274 // where the things are
	IconSize = 72
	reach    = 84 // of the light
	flare    = 500 * time.Millisecond

	FrameTime = 45 * time.Millisecond
)

// Dial is the disc in a window, with the light around it.
type Dial struct {
	Face                 *image.RGBA // everything but the light
	Radius, Inner, Orbit float64
	Mid, Side            int  // of the window
	Lit                  bool // there is a compositor

	theme  conf.Theme
	colors [256]color.NRGBA // of the edge
	out    *image.RGBA
	light  light.Circle
	aim    Aim
	born   time.Time
	drawn  time.Time
}

// Fit makes the disc for a monitor. On a small one it is smaller than radius.
func (d *Dial) Fit(theme conf.Theme, screen image.Rectangle, radius int) {
	radius = min(radius, min(screen.Dx(), screen.Dy())/2-reach-10)
	if d.Face != nil && int(d.Radius) == radius {
		return
	}
	d.theme, d.Radius = theme, float64(radius)
	d.colors = light.Around(light.Of(theme))
	d.Inner, d.Orbit = inner*d.Radius/Full, orbit*d.Radius/Full
	d.Mid = radius + reach
	d.Side = 2 * d.Mid
	d.Face, d.out = image.NewRGBA(image.Rect(0, 0, d.Side, d.Side)), image.NewRGBA(image.Rect(0, 0, d.Side, d.Side))
	d.light = light.Circle{Radius: radius, Out: reach, Colors: light.Of(theme), Rays: light.Rays(theme)}
}

// Px is a size on this monitor.
func (d *Dial) Px(n int) int { return int(math.Round(float64(n) * d.Radius / Full)) }

// Open prepares the window to be shown.
func (d *Dial) Open(x *ui.X, win xproto.Window) {
	d.born, d.aim = time.Now(), Aim{}
	d.Lit = x.Composited()
	if ui.Extension(x.Conn, "SHAPE") != nil {
		return
	}
	if d.Lit {
		shape.Mask(x.Conn, shape.SoSet, shape.SkBounding, win, 0, 0, 0)
		return
	}
	var rows []xproto.Rectangle // nothing can be transparent, so the corners are cut away
	radius := int(d.Radius)
	for y := -radius; y < radius; y++ {
		half := int(math.Sqrt(float64(radius*radius - y*y)))
		rows = append(rows, xproto.Rectangle{X: int16(d.Mid - half), Y: int16(d.Mid + y), Width: uint16(2 * half), Height: 1})
	}
	shape.Rectangles(x.Conn, shape.SoSet, shape.SkBounding, xproto.ClipOrderingUnsorted, win, 0, 0, rows)
}

func (d *Dial) center() image.Point { return image.Pt(d.Mid, d.Mid) }

// Clear begins a new face, with nothing but the disc.
func (d *Dial) Clear() {
	clear(d.Face.Pix)
	solid, edge := .985, .95
	if !d.Lit {
		solid, edge = 1, 1
	}
	ui.Disc(d.Face, d.center(), d.Radius, d.Inner, d.theme.Background, solid, edge)
	ui.Rim(d.Face, d.center(), d.Radius-.75, 1.6, &d.colors)
}

// Mark shows that a sector is chosen, only at the middle, so that all icons are on the same background.
func (d *Dial) Mark(turn, wide float64) {
	ui.Arc(d.Face, d.center(), d.Inner, d.Inner+float64(d.Px(8)), turn-wide/2, turn+wide/2, 8, &d.colors)
}

// Turner draws the sign for another page.
func (d *Dial) Turner(bold *ui.Fonts, sector int, turn float64) {
	c := d.center().Add(Place(turn, d.Orbit))
	bold.Center(d.Face, map[int]string{On: "›", Back: "‹"}[sector], c.X, c.Y-2, d.Px(56), d.Px(80), d.theme.Text)
}

// Thing draws an icon with its name, and returns where the icon is. A big picture has more to see than an icon.
func (d *Dial) Thing(bold *ui.Fonts, turn float64, icon *image.RGBA, picture bool, name string) image.Rectangle {
	c := d.center().Add(Place(turn, d.Orbit))
	size := d.Px(IconSize)
	long := max(icon.Rect.Dx(), icon.Rect.Dy())
	if picture {
		size = size * 3 / 2
		if h := icon.Rect.Dy() * size / long; h > d.Px(IconSize+14) {
			size = size * d.Px(IconSize+14) / h
		}
	}
	w, h := max(1, icon.Rect.Dx()*size/long), max(1, icon.Rect.Dy()*size/long)
	at := image.Rect(0, 0, w, h).Add(c.Sub(image.Pt(w/2, h/2+d.Px(18))))
	pix.Smooth(d.Face, at, icon, icon.Rect, true)
	px := max(12, d.Px(15))
	for i, l := range Label(bold, name, px, d.Px(158)) {
		bold.Center(d.Face, l, c.X, c.Y+d.Px(IconSize)/2+d.Px(4)+(px+4)*i, px, d.Px(166), d.theme.Text)
	}
	return at
}

// Label shortens a long name in its middle, since many differ only at their end.
func Label(fs *ui.Fonts, name string, px, wide int) []string {
	lines := fs.Wrap(name, px, wide, 2)
	text := []rune(name)
	for n := len(text) - 12; n > 3 && len(lines) > 0 && strings.HasSuffix(lines[len(lines)-1], "…"); n-- {
		lines = fs.Wrap(string(text[:n])+"…"+string(text[len(text)-10:]), px, wide, 2)
	}
	return lines
}

// Busy reports whether the last picture is so new that the next one should wait.
func (d *Dial) Busy() bool { return time.Since(d.drawn) <= FrameTime*2/3 }

// Show draws the next moment, with the light towards a direction or none. The light only moves when the disc opens and
// to another choice. Then it stands still and costs nothing, and Show returns false. With fresh the face has changed.
func (d *Dial) Show(x *ui.X, win xproto.Window, gc xproto.Gcontext, turn float64, any, fresh bool) bool {
	age := time.Since(d.born)
	if !fresh && age > flare+2*FrameTime && (!d.Lit || d.aim.Still(turn, any)) {
		return false
	}
	clear(d.out.Pix)
	if d.Lit {
		weight := d.aim.Move(turn, any)
		level := 1.1
		if age < flare {
			left := 1 - age.Seconds()/flare.Seconds()
			level += 1.4 * left * left
		}
		d.light.Set(float64(d.born.UnixMilli()%600000)/1000, level, 1) // another light each time
		d.light.Draw(d.out, d.center(), &weight)
	}
	pix.Draw(d.out, d.out.Rect, d.Face, image.Point{})
	if fresh {
		x.Put(win, gc, d.out)
	} else { // the middle is the same as before
		a, z := d.Mid-int(d.Radius*.7), d.Mid+int(d.Radius*.7)
		for _, r := range []image.Rectangle{image.Rect(0, 0, d.Side, a), image.Rect(0, z, d.Side, d.Side), image.Rect(0, a, a, z), image.Rect(z, a, d.Side, z)} {
			part := image.NewRGBA(image.Rectangle{Max: r.Size()})
			draw.Draw(part, part.Rect, d.out, r.Min, draw.Src)
			x.PutAt(win, gc, part, r.Min)
		}
	}
	x.Sync()
	d.drawn = time.Now()
	return true
}

// Dim is the colour of what matters less.
func (d *Dial) Dim() color.NRGBA { return ui.Fade(d.theme.Text, 0xa8) }
