package ui

import (
	"image"
	"image/color"
	"slices"
	"strings"
	"unicode"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

// Red is for errors and dangerous buttons.
var Red = color.NRGBA{R: 0xff, G: 0x7b, B: 0x72, A: 0xff}

// Printable makes a name from outside, such as of a file or from the air, safe to draw.
func Printable(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return '?'
		}
		return r
	}, strings.ToValidUTF8(s, "?"))
}

func Fade(c color.NRGBA, a uint8) color.NRGBA { c.A = a; return c }

// Bright keeps the hue and makes the colour shine.
func Bright(c color.NRGBA) color.NRGBA {
	f := 255 / float64(max(c.R, c.G, c.B, 1))
	return color.NRGBA{R: uint8(float64(c.R)*f + .5), G: uint8(float64(c.G)*f + .5), B: uint8(float64(c.B)*f + .5), A: 255}
}

// Paint draws the controls of a window and knows where they are. All spots are
// made again with every picture.
type Paint struct {
	conf.Theme
	Bold, Thin *Fonts

	spots []spot
	hover int
}

type spot struct {
	image.Rectangle
	do func()
}

func NewPaint(t conf.Theme) *Paint {
	p := &Paint{Theme: t, Bold: OpenFonts(t.Font, true), Thin: OpenFonts(t.Font, false), hover: -1}
	p.Bold.Cache, p.Thin.Cache = true, true
	return p
}

// Begin starts a new picture.
func (p *Paint) Begin(size image.Point) *image.RGBA {
	p.spots = p.spots[:0]
	return image.NewRGBA(image.Rectangle{Max: size})
}

// Spot makes a place that reacts to a click, and reports whether the pointer is there.
func (p *Paint) Spot(r image.Rectangle, do func()) bool {
	p.spots = append(p.spots, spot{r, do})
	return len(p.spots)-1 == p.hover
}

// Count and ClipSpots keep spots that have scrolled out of sight from reacting.
func (p *Paint) Count() int { return len(p.spots) }

func (p *Paint) ClipSpots(from int, to image.Rectangle) {
	for i := from; i < len(p.spots); i++ {
		p.spots[i].Rectangle = p.spots[i].Intersect(to)
	}
}

func (p *Paint) Button(img *image.RGBA, r image.Rectangle, label string, do func()) {
	p.ButtonIn(img, r, label, p.Text, do)
}

func (p *Paint) ButtonIn(img *image.RGBA, r image.Rectangle, label string, text color.NRGBA, do func()) {
	c := Fade(p.Highlight, p.Highlight.A/2)
	if p.Spot(r, do) {
		c = p.Highlight
	}
	RoundRect(img, r, 6, c)
	p.Bold.Center(img, label, (r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2, 15, r.Dx()-6, text)
}

func (p *Paint) at(x, y int16) int {
	for i, s := range slices.Backward(p.spots) { // what was drawn last is on top
		if (image.Point{X: int(x), Y: int(y)}).In(s.Rectangle) {
			return i
		}
	}
	return -1
}

// Point tells where the pointer is. It reports whether the picture has changed.
func (p *Paint) Point(x, y int16) bool {
	i := p.at(x, y)
	changed := i != p.hover
	p.hover = i
	return changed
}

func (p *Paint) Leave() bool { changed := p.hover >= 0; p.hover = -1; return changed }

// Click runs what is at a place, and reports whether there was something.
func (p *Paint) Click(x, y int16) bool {
	i := p.at(x, y)
	if i < 0 {
		return false
	}
	p.spots[i].do()
	return true
}
