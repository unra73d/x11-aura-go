// Package frame puts a little of the accent into the title of the active window. Openbox draws the frames, but its themes only
// know gradients over the whole title, so a small window of ours lies over the left end of the title, inside of the frame. It is
// drawn once, and clicks go through it.
package frame

import (
	"image"
	"image/color"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// Mix goes from one colour to another by a part.
func Mix(a, b color.NRGBA, part float64) color.NRGBA {
	m := func(a, b uint8) uint8 { return uint8(float64(a) + (float64(b)-float64(a))*part + .5) }
	return color.NRGBA{R: m(a.R, b.R), G: m(a.G, b.G), B: m(a.B, b.B), A: 0xff}
}

// Title is the background of the title of the active window.
func Title(t conf.Theme) color.NRGBA { return Mix(t.Background, t.Text, .07) }

const strong = .45 // how much of the accent there is at the edge

// picture is the accent at the left edge, which fades into the background, with the icon over it.
func picture(size image.Point, t conf.Theme, icon *image.RGBA) *image.RGBA {
	img := gradient(size, size.X, t)
	if icon != nil {
		side := iconSize(size.Y)
		at := image.Pt(iconLeft, (size.Y-side)/2)
		ui.DrawIcon(img, icon, image.Rectangle{Min: at, Max: at.Add(image.Pt(side, side))})
	}
	return img
}

// Accent is the background of a whole title, with the accent in the left tenth.
func Accent(size image.Point, t conf.Theme) *image.RGBA { return gradient(size, max(size.X/10, 72), t) }

func gradient(size image.Point, wide int, t conf.Theme) *image.RGBA {
	img := image.NewRGBA(image.Rectangle{Max: size})
	base := Title(t)
	for x := range size.X {
		left := max(0, 1-(float64(x)+.5)/float64(wide))
		c := Mix(base, t.Accent, strong*left*left)
		for y := range size.Y {
			img.SetRGBA(x, y, color.RGBA(c)) // it is opaque
		}
	}
	return img
}

const iconLeft = 8

func iconSize(height int) int { return max(8, height-8) }
