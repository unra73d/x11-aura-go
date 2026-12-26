package ui

import (
	"image"
	"image/color"
	"math"
)

// IconColor finds the colour that there is most of in an icon. Icons without colours give plain light.
func IconColor(icon *image.RGBA, plain color.NRGBA) color.NRGBA {
	var bins [12]struct{ r, g, b, n float64 }
	all := 0.
	for i := 0; i+3 < len(icon.Pix); i += 4 {
		r, g, b, alpha := float64(icon.Pix[i]), float64(icon.Pix[i+1]), float64(icon.Pix[i+2]), float64(icon.Pix[i+3])
		all += alpha / 255
		high, low := max(r, g, b), min(r, g, b)
		if high-low < 24 {
			continue
		}
		var hue float64
		switch high {
		case r:
			hue = math.Mod((g-b)/(high-low)+6, 6)
		case g:
			hue = (b-r)/(high-low) + 2
		default:
			hue = (r-g)/(high-low) + 4
		}
		n := (high - low) / 255
		bin := &bins[int(hue*2)%12]
		bin.r, bin.g, bin.b, bin.n = bin.r+r*n, bin.g+g*n, bin.b+b*n, bin.n+n
	}
	best := bins[0]
	for _, bin := range bins {
		if bin.n > best.n {
			best = bin
		}
	}
	if best.n < all*.03 || best.n == 0 {
		plain.A = 255
		return plain
	}
	return Bright(color.NRGBA{R: uint8(best.r / best.n), G: uint8(best.g / best.n), B: uint8(best.b / best.n), A: 255})
}
