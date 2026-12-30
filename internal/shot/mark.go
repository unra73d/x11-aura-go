package shot

import (
	"image"
	"image/color"
	"math"

	"github.com/unra73d/x11-aura-go/internal/ui"
)

// pt is a point in picture coordinates, which need not be whole pixels.
type pt struct{ x, y float64 }

// mark is one drawn line. Its points are in picture coordinates, so the same line
// can be drawn in the preview and at the full size of the saved picture.
type mark struct {
	points []pt
	colour color.NRGBA
	width  float64 // in picture pixels
}

// minGap is the least distance between two points of a line, in picture pixels.
const minGap = .5

// add puts a point at the end of the line, unless it is too close to the last one.
func (m *mark) add(p pt) bool {
	if n := len(m.points); n > 0 {
		l := m.points[n-1]
		if dx, dy := p.x-l.x, p.y-l.y; dx*dx+dy*dy < minGap*minGap {
			return false
		}
	}
	m.points = append(m.points, p)
	return true
}

// drawMark blends one line into dst, limited to clip. at is where the picture's
// corner lies in dst, and k is how many dst pixels go for one picture pixel.
// The whole line is painted from one cover mask, so where its parts overlap the
// colour is put on once.
func drawMark(dst *image.RGBA, at image.Point, k float64, clip image.Rectangle, m mark) {
	n := len(m.points)
	if n == 0 {
		return
	}
	r := m.width * k / 2
	pts := make([]pt, n)
	for i, p := range m.points {
		pts[i] = pt{float64(at.X) + p.x*k, float64(at.Y) + p.y*k}
	}
	minX, minY, maxX, maxY := pts[0].x, pts[0].y, pts[0].x, pts[0].y
	for _, p := range pts[1:] {
		minX, maxX = min(minX, p.x), max(maxX, p.x)
		minY, maxY = min(minY, p.y), max(maxY, p.y)
	}
	pad := r + 1
	b := image.Rect(int(math.Floor(minX-pad)), int(math.Floor(minY-pad)),
		int(math.Ceil(maxX+pad)), int(math.Ceil(maxY+pad))).Intersect(dst.Rect).Intersect(clip)
	if b.Empty() {
		return
	}
	w := b.Dx()
	mask := make([]uint8, w*b.Dy())
	segments := max(1, n-1)
	for i := 0; i < segments; i++ {
		a, c := pts[0], pts[0]
		if n > 1 {
			a, c = pts[i], pts[i+1]
		}
		sb := image.Rect(int(math.Floor(min(a.x, c.x)-pad)), int(math.Floor(min(a.y, c.y)-pad)),
			int(math.Ceil(max(a.x, c.x)+pad)), int(math.Ceil(max(a.y, c.y)+pad))).Intersect(b)
		for y := sb.Min.Y; y < sb.Max.Y; y++ {
			py := float64(y) + .5
			row := (y - b.Min.Y) * w
			for x := sb.Min.X; x < sb.Max.X; x++ {
				d := math.Sqrt(segDist2(float64(x)+.5, py, a, c))
				if cov := r + .5 - d; cov > 0 {
					v := uint8(min(cov, 1)*255 + .5)
					if i := row + x - b.Min.X; v > mask[i] {
						mask[i] = v
					}
				}
			}
		}
	}
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < w; x++ {
			if v := mask[y*w+x]; v != 0 {
				ui.Blend(dst, b.Min.X+x, b.Min.Y+y, m.colour, float64(v)/255)
			}
		}
	}
}

// segDist2 is the squared distance from a point to a segment.
func segDist2(px, py float64, a, c pt) float64 {
	dx, dy := c.x-a.x, c.y-a.y
	var t float64
	if l2 := dx*dx + dy*dy; l2 > 0 {
		t = min(1, max(0, ((px-a.x)*dx+(py-a.y)*dy)/l2))
	}
	qx, qy := a.x+t*dx-px, a.y+t*dy-py
	return qx*qx + qy*qy
}
