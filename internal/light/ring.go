// Package light is the look of Aura: spots of seven colours along an edge that drift, flare up and fade, each
// for itself. The glow moves them with the sound. A Ring puts them around a card or a window, where they move
// by themselves.
package light

import (
	"image"
	"image/color"
	"math"

	"github.com/unra73d/x11-aura-go/internal/pix"
)

const Bands = 7

type Palette [Bands][3]float64

// Spectrum goes from the lowest sounds to the highest.
var Spectrum = Palette{
	{1.00, 0.16, 0.10}, // red
	{1.00, 0.48, 0.06}, // orange
	{0.80, 0.85, 0.12}, // yellow
	{0.12, 0.90, 0.35}, // green
	{0.05, 0.75, 0.90}, // cyan
	{0.22, 0.35, 1.00}, // blue
	{0.75, 0.22, 1.00}, // violet
}

// Shades are seven neighbours of one colour.
func Shades(c color.NRGBA) (p Palette) {
	r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
	for i := range p {
		// A small turn around the gray axis changes the hue and keeps the brightness.
		a := (float64(i) - Bands/2) * 9 * math.Pi / 180
		k, s := (1-math.Cos(a))/3, math.Sin(a)/math.Sqrt(3)
		m := math.Cos(a) + k
		bright := 1 - .12*float64(i%3)
		for j, v := range [3]float64{m*r + (k-s)*g + (k+s)*b, (k+s)*r + m*g + (k-s)*b, (k-s)*r + (k+s)*g + m*b} {
			p[i][j] = math.Max(0, math.Min(1, v)) * bright
		}
	}
	return p
}

const (
	turn    = 48  // the length of the edge that goes around an outer corner
	spacing = 137 // between two spots; they are nearer to each other around small things
)

// Ring is the light around a rectangle.
type Ring struct {
	Size   image.Point // of the rectangle
	Round  int         // the radius of its corners
	Out    int         // how far the light goes
	In     [4]int      // and how far inside, at the top, right, bottom and left
	Colors Palette
	Edge   *Edge // if set, the spots take their colours from it instead
	Rays   bool  // short rays over the edge instead of a cloud

	row  []cell // along the edge, clockwise from the top left corner
	fade [256]float32

	beams []Beam  // like row
	line  []cell4 // the light of one line of the picture
	rim   []float32
}

type cell struct{ r, g, b, a, reach float32 }

type cell4 = [4]float32

func (l *Ring) length() int { return 2*(l.Size.X+l.Size.Y) + 4*turn }

// Set computes the colours for the time t, in seconds. With the level 1 a spot can be as bright as it gets;
// strength then dims all of them.
func (l *Ring) Set(t, level, strength float64) {
	if l.fade[0] == 0 {
		for i := range l.fade {
			v := 1 - float32(i)/float32(len(l.fade)-1)
			l.fade[i] = v * v
		}
	}
	n := l.length()
	if len(l.row) != n {
		l.row = make([]cell, n)
	}
	clear(l.row)
	// The colours go there and back, so that they meet without a step.
	spots := 2 * Bands * max(1, int(math.Round(float64(n)/(2*Bands*spacing))))
	gap := float64(n) / float64(spots)
	for k := range spots {
		b := k % (2 * Bands)
		if b >= Bands {
			b = 2*Bands - 1 - b
		}
		f := float64(k)
		// Two waves that never meet in the same way: most spots glimmer, and a few flare up.
		wave := (.5 + .5*math.Sin(t*(1.7+.31*math.Mod(f*1.618, 3))+f*2.4)) * (.5 + .5*math.Sin(t*(2.9-.27*math.Mod(f*2.236, 4))+f*4.1))
		v := math.Min(1, level*(.04+1.2*math.Pow(wave, .85)))
		if v < .004 {
			continue
		}
		color := l.Colors[b]
		at := (f + .5 + .3*math.Sin(t/(3+float64(b))+f*3)) * gap
		width := (.4 + .4*v) * gap
		if l.Rays { // the rays bring the darkness between them
			v = math.Min(1, level*(.45+.7*wave))
			width = .62 * gap
		}
		if l.Edge != nil {
			color = l.near(at)
		}
		for i := int(at - 3.4*width); i <= int(at+3.4*width); i++ {
			d := (float64(i) + .5 - at) / width
			c := &l.row[((i%n)+n)%n]
			w := float32(v * math.Exp(-d*d/2))
			c.r += w * float32(color[0])
			c.g += w * float32(color[1])
			c.b += w * float32(color[2])
		}
	}
	for i := range l.row {
		c := &l.row[i]
		c.r, c.g, c.b = min(1, c.r), min(1, c.g), min(1, c.b)
		loud := max(c.r, c.g, c.b)
		c.reach = float32(len(l.fade)-1) / (.55 + .45*loud) // a brighter spot reaches further
		s := float32(255 * math.Min(1, strength))
		c.r, c.g, c.b, c.a = c.r*s, c.g*s, c.b*s, loud*s
	}
	if l.Rays {
		l.aim(t)
	}
}

// aim prepares the rays.
func (l *Ring) aim(t float64) {
	if len(l.beams) != len(l.row) {
		l.beams = make([]Beam, len(l.row))
	}
	Beams(l.beams, t, .6)
	if l.rim == nil {
		l.rim = make([]float32, 24)
		for i := range l.rim {
			l.rim[i] = float32(Horizon(float64(i)))
		}
	}
}

// even is the length of all rays around a rectangle, as a part of how far the light may go.
const even = .8

// longest is how many times a side may be longer than the other while the rays come from one point.
const longest = 1.8

// shine is the light at a point, for rays. They all come from the middle of the rectangle, and go equally far
// over its edge.
func (l *Ring) shine(sum *cell, x, y int, inside bool) {
	hw, hh := float32(l.Size.X)/2, float32(l.Size.Y)/2
	dx, dy := float32(x)+.5-hw, float32(y)+.5-hh
	if inside {
		// Here the light comes from each side by itself, straight.
		for side, d := range [4]float32{hh + dy, hw - dx, hh - dy, hw + dx} {
			if in := float32(l.In[side]); d < in {
				if side%2 == 0 {
					l.at(sum, side, hw+dx, d, in)
				} else {
					l.at(sum, side, hh+dy, d, in)
				}
			}
		}
		return
	}
	// Around a long thing the rays at the corners would lie flat. There they come from a line in the middle, as
	// if from the middle of a shorter thing.
	rx, ry := min(hw, longest*hh), min(hh, longest*hw)
	ox, oy := (max(dx, -dx)-hw)/rx, (max(dy, -dy)-hh)/ry
	t := max(ox, oy, 0) // how far out, as a part of the way from the middle to the edge
	deep := float32(l.Out)
	if oy >= ox {
		ex := dx / (1 + t*rx/hw)
		lean := ex / hw * rx
		side := 0
		if dy > 0 {
			side = 2
		}
		l.at(sum, side, hw+ex, t*float32(math.Sqrt(float64(lean*lean+ry*ry))), deep)
		return
	}
	ey := dy / (1 + t*ry/hh)
	lean := ey / hh * ry
	side := 3
	if dx > 0 {
		side = 1
	}
	l.at(sum, side, hh+ey, t*float32(math.Sqrt(float64(lean*lean+rx*rx))), deep)
}

// at adds the light of the place on a side, 0 for the top one and then clockwise, that is so far from its left
// or upper end. For rays the row has no part for the corners.
func (l *Ring) at(sum *cell, side int, along, dist, depth float32) {
	w, h := float32(l.Size.X), float32(l.Size.Y)
	switch side {
	case 1:
		along += w
	case 2:
		along = w + h + w - along
	case 3:
		along = 2*w + h + h - along
	}
	if dist >= depth {
		return
	}
	n := len(l.row)
	pos := along / (2 * (w + h)) * float32(n)
	i := int(pos)
	next := pos - float32(i)
	l.ray(sum, i%n, dist, depth, 1-next)
	l.ray(sum, (i+1)%n, dist, depth, next)
}

// ray is the light of one place at a distance from the edge.
func (l *Ring) ray(sum *cell, pos int, dist, depth, share float32) {
	c, b := &l.row[pos], l.beams[pos]
	var f, white float32
	if i := int(dist / (depth * even) * float32(len(l.fade)-1)); i < len(l.fade) {
		f = l.fade[i] * b.Bright
	}
	if i := int(dist); i < len(l.rim) {
		white = l.rim[i] * (.35 + .65*min(1, b.Bright))
	}
	if f+white <= 0 {
		return
	}
	f, white = f*share, white*share
	pale := white * .45 * c.a // the line itself is nearly white
	f += white * .55
	sum.r, sum.g, sum.b, sum.a = sum.r+c.r*f+pale, sum.g+c.g*f+pale, sum.b+c.b*f+pale, sum.a+c.a*f+pale
}

// Draw puts the light over a picture, where the rectangle has its corner at the given place.
func (l *Ring) Draw(img *image.RGBA, at image.Point) {
	w, h, n := l.Size.X, l.Size.Y, len(l.row)
	right, bottom, left := w+turn, w+h+2*turn, 2*w+h+3*turn // where the sides begin
	rad := l.Round
	if wide := img.Rect.Dx(); cap(l.line) < wide {
		l.line = make([]cell4, wide)
	}
	line := l.line[:img.Rect.Dx()]
	for py := img.Rect.Min.Y; py < img.Rect.Max.Y; py++ {
		y := py - at.Y
		clear(line)
		oy := max(rad-y, y-h+1+rad) // how far it is above or below the part without round corners
		// From dark to light nothing shines: inside, away from all sides.
		dark, bright := max(rad, l.In[3]), w-max(rad+1, l.In[1])
		if oy > 0 || y < l.In[0] || h-1-y < l.In[2] {
			dark = bright
		}
		for px := img.Rect.Min.X; px < img.Rect.Max.X; px++ {
			x := px - at.X
			if x >= dark && x < bright {
				px = at.X + bright - 1
				continue
			}
			ox := max(rad-x, x-w+1+rad)
			var sum cell
			add := func(pos int, dist, depth float32) {
				pos = min(max(pos, 0), n-1)
				c := &l.row[pos]
				if i := int(dist / depth * c.reach); i < len(l.fade) {
					f := l.fade[i]
					sum.r, sum.g, sum.b, sum.a = sum.r+c.r*f, sum.g+c.g*f, sum.b+c.b*f, sum.a+c.a*f
				}
			}
			out, deep := float32(max(ox, oy)-rad), float32(l.Out)
			corner := ox > 0 && oy > 0
			if corner {
				out = float32(math.Sqrt(float64(ox*ox+oy*oy))) - float32(rad)
			}
			switch {
			case out >= deep:
				continue
			case l.Rays:
				l.shine(&sum, x, y, out <= 0)
			case out > 0 && corner:
				// How far it is around the corner, clockwise.
				part := float64(ox) / float64(ox+oy)
				around := float64(turn + 2*rad)
				switch {
				case y < rad && x >= rad:
					add(w-rad+int(part*around), out, deep)
				case y >= rad && x >= rad:
					add(right+h-rad+int((1-part)*around), out, deep)
				case y >= rad:
					add(bottom+w-rad+int(part*around), out, deep)
				default:
					add((left+h-rad+int((1-part)*around))%n, out, deep) // it ends on the top side
				}
			case out > 0 && oy > ox:
				if y < rad {
					add(x, out, deep)
				} else {
					add(bottom+w-1-x, out, deep)
				}
			case out > 0:
				if x >= rad {
					add(right+y, out, deep)
				} else {
					add(left+h-1-y, out, deep)
				}
			default:
				if y < l.In[0] {
					add(x, float32(y), float32(l.In[0]))
				}
				if d := w - 1 - x; d < l.In[1] {
					add(right+y, float32(d), float32(l.In[1]))
				}
				if d := h - 1 - y; d < l.In[2] {
					add(bottom+w-1-x, float32(d), float32(l.In[2]))
				}
				if x < l.In[3] {
					add(left+h-1-y, float32(x), float32(l.In[3]))
				}
			}
			line[px-img.Rect.Min.X] = cell4{sum.r, sum.g, sum.b, sum.a}
		}
		if len(line) > 0 {
			pix.Light(img.Pix[img.PixOffset(img.Rect.Min.X, py):], line)
		}
	}
}
