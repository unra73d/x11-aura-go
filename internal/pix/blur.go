package pix

import "math"

// BlurAlpha blurs an alpha mask of w by h values with a Gaussian of the given sigma.
func BlurAlpha(src []float32, w, h int, sigma float64) []float32 {
	rad := int(math.Ceil(sigma * 2.5))
	kernel := make([]float32, 2*rad+1)
	var sum float32
	for i := -rad; i <= rad; i++ {
		v := float32(math.Exp(-float64(i*i) / (2 * sigma * sigma)))
		kernel[i+rad] = v
		sum += v
	}
	for i := range kernel {
		kernel[i] /= sum
	}
	tmp := make([]float32, w*h)
	for y := range h {
		for x := range w {
			var v float32
			for k := -rad; k <= rad; k++ {
				xx := min(w-1, max(0, x+k))
				v += src[y*w+xx] * kernel[k+rad]
			}
			tmp[y*w+x] = v
		}
	}
	out := make([]float32, w*h)
	for y := range h {
		for x := range w {
			var v float32
			for k := -rad; k <= rad; k++ {
				yy := min(h-1, max(0, y+k))
				v += tmp[yy*w+x] * kernel[k+rad]
			}
			out[y*w+x] = v
		}
	}
	return out
}
