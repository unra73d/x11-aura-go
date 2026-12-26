package light

import (
	"image"
	"image/color"
	"math"
)

// Circle is the light around a disc. It can be stronger in one direction.
type Circle struct {
	Radius, Out int
	Colors      Palette
	Rays        bool

	ring   Ring
	points []point
}

type point struct {
	at   image.Point // from the middle
	pos  int32       // in the row of colours
	bend uint8       // the direction
	dist float32     // from the edge
}

// Set computes the colours, like that of a Ring.
func (c *Circle) Set(t, level, strength float64) {
	if c.points == nil {
		side := int(2 * math.Pi * float64(c.Radius) / 4) // a square whose edge is as long
		c.ring = Ring{Size: image.Pt(side, side), Out: c.Out, Colors: c.Colors, Rays: c.Rays}
		n := float64(c.ring.length())
		far := c.Radius + c.Out
		for y := -far; y < far; y++ {
			for x := -far; x < far; x++ {
				dx, dy := float64(x)+.5, float64(y)+.5
				d := math.Hypot(dx, dy) - float64(c.Radius)
				if d < -1.5 || d >= float64(c.Out) { // it starts under the edge, so that there is no gap
					continue
				}
				turn := Turn(dx, dy)
				c.points = append(c.points, point{image.Pt(x, y), int32(turn*n) % int32(n), uint8(int(turn*256) & 255), float32(max(0, d))})
			}
		}
	}
	c.ring.Set(t, level, strength)
}

// Turn is a direction, clockwise from the top, from 0 to 1.
func Turn(dx, dy float64) float64 {
	t := math.Atan2(dx, -dy) / (2 * math.Pi)
	return t - math.Floor(t)
}

// Draw puts the light into an empty picture. Weight has the strength in each of 256 directions, clockwise from the top.
func (c *Circle) Draw(img *image.RGBA, middle image.Point, weight *[256]float32) {
	l := &c.ring
	for i := range c.points {
		p := &c.points[i]
		var sum cell
		if c.Rays {
			l.ray(&sum, int(p.pos), p.dist, float32(c.Out), 1)
		} else {
			q := &l.row[p.pos]
			if i := int(p.dist / float32(c.Out) * q.reach); i < len(l.fade) {
				f := l.fade[i]
				sum = cell{r: q.r * f, g: q.g * f, b: q.b * f, a: q.a * f}
			}
		}
		w := weight[p.bend]
		if sum.a*w < 1 {
			continue
		}
		at := middle.Add(p.at)
		if !at.In(img.Rect) {
			continue
		}
		o := img.Pix[img.PixOffset(at.X, at.Y):][:4]
		a := min(255, sum.a*w)
		o[0], o[1], o[2], o[3] = uint8(min(a, sum.r*w)), uint8(min(a, sum.g*w)), uint8(min(a, sum.b*w)), uint8(a)
	}
}

// Around has the colours in each of 256 directions, there and back, without steps.
func Around(colors Palette) (list [256]color.NRGBA) {
	const n = 2 * Bands
	for i := range list {
		var sum [3]float64
		total := 0.
		for b := range n {
			d := float64(b)/n - float64(i)/256
			d -= math.Round(d)
			weight := math.Exp(-d * d / (2 * .1 * .1))
			c := colors[min(b, n-1-b)]
			for k := range sum {
				sum[k] += weight * c[k]
			}
			total += weight
		}
		loud := max(sum[0], sum[1], sum[2], .001*total)
		for k := range sum {
			sum[k] *= 255 / loud
		}
		list[i] = color.NRGBA{R: uint8(sum[0]), G: uint8(sum[1]), B: uint8(sum[2]), A: 255}
	}
	return list
}
