package ui

import (
	"image"
	"image/color"
	"math"
)

// Disc draws a disc that is solid in the middle, up to the radius inner, and gets clearer towards its edge.
func Disc(img *image.RGBA, middle image.Point, radius, inner float64, c color.NRGBA, solid, edge float64) {
	r := int(radius) + 1
	for y := -r; y < r; y++ {
		for x := -r; x < r; x++ {
			at := middle.Add(image.Pt(x, y))
			d := math.Hypot(float64(x)+.5, float64(y)+.5)
			if d >= radius+.5 || !at.In(img.Rect) {
				continue
			}
			t := max(0, min(1, (d-inner)/(radius-inner)))
			t = t * t * (3 - 2*t)
			a := (solid + (edge-solid)*t) * min(1, radius+.5-d)
			p := img.Pix[img.PixOffset(at.X, at.Y):][:4]
			for i, v := range [4]uint8{c.R, c.G, c.B, 255} {
				p[i] = uint8(float64(v)*a + float64(p[i])*(1-a) + .5)
			}
		}
	}
}

// Shade is a soft dark spot behind something that has to be seen on any background.
func Shade(img *image.RGBA, middle image.Point, radius, strength float64) {
	Disc(img, middle, radius, 0, color.NRGBA{}, strength, 0)
}

// Sector draws a part of a ring between two radii. The directions go clockwise from the top, in turns; gap is how
// many points it stays away from its neighbours.
func Sector(img *image.RGBA, middle image.Point, r0, r1, from, to, gap float64, c color.NRGBA) {
	sector(img, middle, r0, r1, from, to, gap, func(float64, float64) color.NRGBA { return c })
}

// Arc is like Sector, but its colour depends on the direction, as in Rim.
func Arc(img *image.RGBA, middle image.Point, r0, r1, from, to, gap float64, colors *[256]color.NRGBA) {
	sector(img, middle, r0, r1, from, to, gap, func(dx, dy float64) color.NRGBA { return colors[bend(dx, dy)] })
}

// bend is a direction, clockwise from the top.
func bend(dx, dy float64) int { return int(256*(math.Atan2(dx, -dy)/(2*math.Pi)+1)) % 256 }

func sector(img *image.RGBA, middle image.Point, r0, r1, from, to, gap float64, c func(dx, dy float64) color.NRGBA) {
	r := int(r1) + 1
	half := (to - from) / 2
	for y := -r; y < r; y++ {
		for x := -r; x < r; x++ {
			dx, dy := float64(x)+.5, float64(y)+.5
			d := math.Hypot(dx, dy)
			if d < r0-1 || d > r1+1 {
				continue
			}
			cover := min(1, d-r0+.5) * min(1, r1-d+.5)
			if to-from < .999 {
				a := math.Atan2(dx, -dy)/(2*math.Pi) - (from + half)
				a -= math.Round(a)
				cover *= max(0, min(1, (half-math.Abs(a))*2*math.Pi*d-gap/2+.5))
			}
			if cover > 0 {
				Blend(img, middle.X+x, middle.Y+y, c(dx, dy), cover)
			}
		}
	}
}

// Rim draws a thin circle whose colour depends on the direction, clockwise from the top.
func Rim(img *image.RGBA, middle image.Point, radius, wide float64, colors *[256]color.NRGBA) {
	r := int(radius+wide) + 1
	for y := -r; y < r; y++ {
		for x := -r; x < r; x++ {
			dx, dy := float64(x)+.5, float64(y)+.5
			cover := min(1, wide/2+.5-math.Abs(math.Hypot(dx, dy)-radius))
			if cover <= 0 {
				continue
			}
			Blend(img, middle.X+x, middle.Y+y, colors[bend(dx, dy)], cover)
		}
	}
}
