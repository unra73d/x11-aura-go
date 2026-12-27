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

	row   []cell    // along the edge, clockwise from the top left corner
	reach []float32 // like row: 255 divided by how far the light goes there, as a part of all the way
	fade  [256]float32

	beams []Beam // like row
	// What a ray gives at each place of the row: its colour, to be multiplied by the fade, and the light of the thin line
	// at the edge, by the rim. The first place comes again at the end.
	body, edge []cell
	rim        [256]float32

	// The line of a picture that is being drawn. It starts at the place from, counted from the corner of the rectangle.
	line      []cell
	from      int
	pos, dist []float32 // for rays: the place in the row and the distance from the edge
}

// cell is light: red, green, blue and alpha, up to 255.
type cell = [4]float32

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
		l.row, l.reach = make([]cell, n), make([]float32, n)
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
		// A bell: each value is the one before times a factor, which itself gets smaller by the same factor each time.
		first := int(at - 3.4*width)
		d := (float64(first) + .5 - at) / width
		w, next, less := v*math.Exp(-d*d/2), math.Exp(-(2*d+1/width)/(2*width)), math.Exp(-1/(width*width))
		for i := first; i <= int(at+3.4*width); i++ {
			c := &l.row[((i%n)+n)%n]
			for k := range color {
				c[k] += float32(w * color[k])
			}
			w, next = w*next, next*less
		}
	}
	bright := float32(255 * math.Min(1, strength))
	for i := range l.row {
		c := &l.row[i]
		c[0], c[1], c[2] = min(1, c[0]), min(1, c[1]), min(1, c[2])
		loud := max(c[0], c[1], c[2])
		l.reach[i] = float32(len(l.fade)-1) / (.55 + .45*loud) // a brighter spot reaches further
		c[0], c[1], c[2], c[3] = c[0]*bright, c[1]*bright, c[2]*bright, loud*bright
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
	if l.rim[0] == 0 {
		for i := range 24 {
			l.rim[i] = float32(Horizon(float64(i)))
		}
	}
	n := len(l.row)
	if len(l.body) != n+2 {
		l.body, l.edge = make([]cell, n+2), make([]cell, n+2)
	}
	for i := range l.body {
		c, b := &l.row[i%n], l.beams[i%n].Bright
		white := .35 + .65*min(1, b)
		for k, v := range c {
			l.body[i][k] = v * b
			l.edge[i][k] = white * (.55*v + .45*c[3]) // the line itself is nearly white
		}
	}
}

// even is the length of all rays around a rectangle, as a part of how far the light may go.
const even = .8

// longest is how many times a side may be longer than the other while the rays come from one point.
const longest = 1.8

// Draw puts the light over a picture, where the rectangle has its corner at the given place.
func (l *Ring) Draw(img *image.RGBA, at image.Point) {
	wide := img.Rect.Dx()
	if wide <= 0 {
		return
	}
	if cap(l.line) < wide {
		// The fast code writes eight at once, so it needs some room at the end.
		l.line, l.pos, l.dist = make([]cell, wide), make([]float32, wide+8), make([]float32, wide+8)
	}
	l.line, l.from = l.line[:wide], img.Rect.Min.X-at.X
	w, h := l.Size.X, l.Size.Y
	rad := max(0, min(l.Round, w/2, h/2))
	for py := max(img.Rect.Min.Y, at.Y-l.Out); py < min(img.Rect.Max.Y, at.Y+h+l.Out); py++ {
		y := py - at.Y
		clear(l.line)
		if y >= rad && y < h-rad {
			l.outside(y, -l.Out, 0)
			l.inside(y, 0, w)
			l.outside(y, w, w+l.Out)
		} else {
			l.corner(y, -l.Out, rad, rad)
			if y < 0 || y >= h {
				l.outside(y, rad, w-rad)
			} else {
				l.inside(y, rad, w-rad)
			}
			l.corner(y, w-rad, w+l.Out, rad)
		}
		pix.Light(img.Pix[img.PixOffset(img.Rect.Min.X, py):], l.line)
	}
}

// clip cuts a part of a line to what is drawn.
func (l *Ring) clip(x0, x1 int) (int, int) { return max(x0, l.from), min(x1, l.from+len(l.line)) }

// outside lights a part of a line that is straight above, below or beside the rectangle.
func (l *Ring) outside(y, x0, x1 int) {
	x0, x1 = l.clip(x0, x1)
	if x0 >= x1 {
		return
	}
	if l.Rays {
		l.aimed(y, x0, x1)
		l.rays(x0, x1, l.Out)
		return
	}
	w, h := l.Size.X, l.Size.Y
	right, bottom, left := l.sides()
	switch {
	case y < 0:
		l.span(x0, x1, x0, 1, -y, 0, l.Out)
	case y >= h:
		l.span(x0, x1, bottom+w-1-x0, -1, y-h+1, 0, l.Out)
	case x0 < 0:
		l.span(x0, x1, left+h-1-y, 0, -x0, -1, l.Out)
	default:
		l.span(x0, x1, right+y, 0, x0-w+1, 1, l.Out)
	}
}

// sides tells where they begin in the row.
func (l *Ring) sides() (right, bottom, left int) {
	w, h := l.Size.X, l.Size.Y
	return w + turn, w + h + 2*turn, 2*w + h + 3*turn
}

// inside lights a part of a line in the rectangle, where light comes from each side by itself, straight.
func (l *Ring) inside(y, x0, x1 int) {
	x0, x1 = l.clip(x0, x1)
	w, h := l.Size.X, l.Size.Y
	right, bottom, left := l.sides()
	if y < l.In[0] {
		l.span(x0, x1, x0, 1, y, 0, l.In[0])
	}
	if from := max(x0, w-l.In[1]); from < x1 {
		l.span(from, x1, right+y, 0, w-1-from, -1, l.In[1])
	}
	if d := h - 1 - y; d < l.In[2] {
		l.span(x0, x1, bottom+w-1-x0, -1, d, 0, l.In[2])
	}
	if to := min(x1, l.In[3]); x0 < to {
		l.span(x0, to, left+h-1-y, 0, x0, 1, l.In[3])
	}
}

// corner lights a part of a line next to a corner, which may be round.
func (l *Ring) corner(y, x0, x1, rad int) {
	x0, x1 = l.clip(x0, x1)
	if x0 >= x1 {
		return
	}
	w, h := l.Size.X, l.Size.Y
	right, bottom, left := l.sides()
	around := float64(turn + 2*rad)
	oy := max(rad-y, y-h+1+rad)
	if l.Rays {
		l.aimed(y, x0, x1)
	}
	for x := x0; x < x1; x++ {
		ox := max(rad-x, x-w+1+rad)
		out := float32(math.Sqrt(float64(ox*ox+oy*oy))) - float32(rad)
		if out <= 0 || out >= float32(l.Out) {
			if l.Rays {
				l.dist[x-l.from] = far
			}
			continue
		}
		if l.Rays {
			continue
		}
		// How far it is around the corner, clockwise.
		part, pos := float64(ox)/float64(ox+oy), 0
		switch {
		case y < rad && x >= rad:
			pos = w - rad + int(part*around)
		case x >= rad:
			pos = right + h - rad + int((1-part)*around)
		case y >= rad:
			pos = bottom + w - rad + int(part*around)
		default:
			pos = (left + h - rad + int((1-part)*around)) % len(l.row) // it ends on the top side
		}
		if i := int(out / float32(l.Out) * l.reach[pos]); i < len(l.fade) {
			f, c, to := l.fade[i], &l.row[pos], &l.line[x-l.from]
			for k := range to {
				to[k] += c[k] * f
			}
		}
	}
	if l.Rays {
		l.rays(x0, x1, l.Out)
	}
	if y < 0 || y >= h {
		return
	}
	// What the round corner leaves of the rectangle.
	for x := x0; x < x1; x++ {
		if ox := max(rad-x, x-w+1+rad); x >= 0 && x < w && ox*ox+oy*oy <= rad*rad {
			l.inside(y, x, x+1)
		}
	}
}

const far = 1e9

// span adds the light from one side to a part of a line. At its first point the light comes from the place pos of the
// row and is dist away; step and grow are what is added for each point.
func (l *Ring) span(x0, x1, pos, step, dist, grow, depth int) {
	if grow == 0 && dist >= depth {
		return
	}
	if l.Rays {
		// The row has no part for the corners here.
		w, h := float32(l.Size.X), float32(l.Size.Y)
		_, bottom, left := l.sides()
		at := float32(pos) + .5
		switch {
		case pos >= left:
			at -= 3 * turn
		case pos >= bottom:
			at -= 2 * turn
		case pos >= l.Size.X:
			at -= turn
		}
		scale := float32(len(l.row)) / (2 * (w + h))
		for x := x0; x < x1; x++ {
			i := float32(x - x0)
			l.pos[x-l.from] = (at + i*float32(step)) * scale
			l.dist[x-l.from] = float32(dist) + .5 + i*float32(grow)
		}
		l.rays(x0, x1, depth)
		return
	}
	line := l.line[x0-l.from : x1-l.from]
	if fast {
		l.spanFast(line, pos, step, dist, grow, depth)
		return
	}
	l.spanPlain(line, pos, step, dist, grow, depth)
}

func (l *Ring) spanPlain(line []cell, pos, step, dist, grow, depth int) {
	each := 1 / float32(depth)
	for x := range line {
		if i := int(float32(dist) * each * l.reach[pos]); i < len(l.fade) {
			f, c, to := l.fade[i], &l.row[pos], &line[x]
			to[0] += c[0] * f
			to[1] += c[1] * f
			to[2] += c[2] * f
			to[3] += c[3] * f
		}
		pos, dist = pos+step, dist+grow
	}
}

// aimed finds for a part of a line outside the rectangle which place of the row lights it, and how far it is from the
// edge. The rays all come from the middle of the rectangle, and go equally far over its edge.
func (l *Ring) aimed(y, x0, x1 int) {
	hw, hh := float32(l.Size.X)/2, float32(l.Size.Y)/2
	// Around a long thing the rays at the corners would lie flat. There they come from a line in the middle, as if
	// from the middle of a shorter thing.
	a := aim{hw: hw, hh: hh, rx: min(hw, longest*hh), ry: min(hh, longest*hw), dy: float32(y) + .5 - hh}
	a.oy = (max(a.dy, -a.dy) - hh) / a.ry
	a.scale = float32(len(l.row)) / (4 * (hw + hh))
	if fast {
		a.pointsFast(l.pos[x0-l.from:], l.dist[x0-l.from:], x0, x1)
		return
	}
	a.points(l.pos[x0-l.from:], l.dist[x0-l.from:], x0, x1)
}

// aim has what is the same for a whole line.
type aim struct{ hw, hh, rx, ry, dy, oy, scale float32 }

func (a *aim) points(pos, dist []float32, x0, x1 int) {
	for x := x0; x < x1; x++ {
		dx := float32(x) + .5 - a.hw
		ox := (max(dx, -dx) - a.hw) / a.rx
		t := max(ox, a.oy, 0) // how far out, as a part of the way from the middle to the edge
		var along, lean, side float32
		if a.oy >= ox {
			ex := dx / (1 + t*a.rx/a.hw)
			lean, side = ex/a.hw*a.rx, a.ry
			along = a.hw + ex
			if a.dy > 0 {
				along = 4*a.hw + 2*a.hh - along
			}
		} else {
			ey := a.dy / (1 + t*a.ry/a.hh)
			lean, side = ey/a.hh*a.ry, a.rx
			along = 2*a.hw + a.hh + ey
			if dx <= 0 {
				along = 4*a.hw + 3*a.hh - ey
			}
		}
		pos[x-x0], dist[x-x0] = along*a.scale, t*float32(math.Sqrt(float64(lean*lean+side*side)))
	}
}

// rays adds the light of rays to a part of a line, from the places in pos and the distances in dist.
func (l *Ring) rays(x0, x1, depth int) {
	x0, x1 = x0-l.from, x1-l.from
	if x0 >= x1 {
		return
	}
	line, pos, dist := l.line[x0:x1], l.pos[x0:x1], l.dist[x0:x1]
	if fast {
		l.raysFast(line, pos, dist, float32(depth))
		return
	}
	l.raysPlain(line, pos, dist, float32(depth))
}

// lit is how much of the body and of the edge of a ray shines at a distance.
func (l *Ring) lit(dist, each float32) (fade, rim float32) {
	if i := int(dist * each); i < len(l.fade) {
		fade = l.fade[i]
	}
	if i := int(dist); i < len(l.rim) {
		rim = l.rim[i]
	}
	return fade, rim
}

func (l *Ring) raysPlain(line []cell, pos, dist []float32, depth float32) {
	each := float32(len(l.fade)-1) / (depth * even)
	for x := range line {
		if dist[x] >= depth {
			continue
		}
		fade, rim := l.lit(dist[x], each)
		i := min(max(0, int(pos[x])), len(l.body)-2)
		next := pos[x] - float32(i)
		b, c, e, f, to := &l.body[i], &l.body[i+1], &l.edge[i], &l.edge[i+1], &line[x]
		for k := range to {
			to[k] += (b[k]+(c[k]-b[k])*next)*fade + (e[k]+(f[k]-e[k])*next)*rim
		}
	}
}
