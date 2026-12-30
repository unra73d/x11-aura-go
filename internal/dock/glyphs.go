package dock

import (
	"image"
	"image/color"
	"math"

	"github.com/unra73d/x11-aura-go/internal/ui"
)

// shape fills the part of r where inside is true. The coordinates run from 0 to 1.
func shape(dst *image.RGBA, r image.Rectangle, c color.NRGBA, inside func(x, y float64) bool) {
	const n = 4 // samples per pixel side
	in := r.Intersect(dst.Rect)
	for py := in.Min.Y; py < in.Max.Y; py++ {
		for px := in.Min.X; px < in.Max.X; px++ {
			hits := 0
			for i := range n * n {
				x := (float64(px-r.Min.X) + (float64(i%n)+.5)/n) / float64(r.Dx())
				y := (float64(py-r.Min.Y) + (float64(i/n)+.5)/n) / float64(r.Dy())
				if inside(x, y) {
					hits++
				}
			}
			if hits > 0 {
				ui.Blend(dst, px, py, c, float64(hits)/(n*n))
			}
		}
	}
}

// shade makes the background less transparent from the given position to the end
// of the dock, with a gradient before it, so that the small icons are readable.
func (d *Dock) shade(img *image.RGBA, from int) {
	const target = 0xf0
	have := float64(d.cfg.Background.A)
	if have == 0 || have >= target {
		return
	}
	ramp := float64(d.cfg.IconSize) * 3 / 2
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			at := x
			if d.vertical() {
				at = y
			}
			t := math.Min(1, (float64(at-from)+ramp)/ramp)
			if t <= 0 {
				continue
			}
			t = t * t * (3 - 2*t)
			f := (have + (target-have)*t) / have
			p := img.Pix[img.PixOffset(x, y):]
			for i := range 4 {
				p[i] = uint8(math.Min(255, float64(p[i])*f+.5))
			}
		}
	}
}
