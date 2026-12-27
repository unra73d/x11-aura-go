// Package pix has the inner loops that all drawing goes through. On processors with AVX2 they work on several
// pixels at once. The result is the same everywhere, to the last bit, and the same as from image/draw. Only
// scaled pictures may differ by 1 in a byte.
//
// The fast versions need GOEXPERIMENT=simd, which build.sh sets. Without it, or on older processors, the plain
// ones here do all the work.
package pix

import (
	"image"
	"image/color"

	"golang.org/x/image/draw"
)

// Each fast function returns how many bytes of the row it has done; the plain loop after it does the rest.

// Swap copies pixels and exchanges red and blue, as the X server wants them.
func Swap(dst, src []uint8) {
	dst = dst[:len(src)]
	i := 0
	if fast {
		i = swapFast(dst, src)
	}
	for ; i+4 <= len(src); i += 4 {
		s, d := src[i:i+4:i+4], dst[i:i+4:i+4]
		d[0], d[1], d[2], d[3] = s[2], s[1], s[0], s[3]
	}
}

// Fill puts one colour over a row.
func Fill(row []uint8, c color.NRGBA) {
	if len(row) < 4 {
		return
	}
	if c.A == 255 {
		row[0], row[1], row[2], row[3] = c.R, c.G, c.B, 255
		for n := 4; n < len(row); n *= 2 {
			copy(row[n:], row[:n])
		}
		return
	}
	i, a := 0, uint32(c.A)
	add := [4]uint32{uint32(c.R)*a + 127, uint32(c.G)*a + 127, uint32(c.B)*a + 127, 255*a + 127}
	if fast {
		i = fillFast(row, &add, 255-a)
	}
	for ; i+4 <= len(row); i += 4 {
		p := row[i : i+4 : i+4]
		for k := range add {
			p[k] = uint8((add[k] + uint32(p[k])*(255-a)) / 255)
		}
	}
}

const m = 0xffff

// over puts a row of pixels over another.
func over(dst, src []uint8) {
	dst = dst[:len(src)]
	i := 0
	if fast {
		i = overFast(dst, src)
	}
	for ; i+4 <= len(src); i += 4 {
		s, d := src[i:i+4:i+4], dst[i:i+4:i+4]
		a := (255 - uint32(s[3])) * 0x101 * 0x101
		d[0] = uint8((uint32(d[0])*a/m + uint32(s[0])*0x101) >> 8)
		d[1] = uint8((uint32(d[1])*a/m + uint32(s[1])*0x101) >> 8)
		d[2] = uint8((uint32(d[2])*a/m + uint32(s[2])*0x101) >> 8)
		d[3] = uint8((uint32(d[3])*a/m + uint32(s[3])*0x101) >> 8)
	}
}

// ink puts a solid colour over a row, as much as the mask says.
func ink(dst, mask []uint8, c color.NRGBA) {
	dst = dst[:4*len(mask)]
	i := 0
	if fast {
		i = inkFast(dst, mask, c) / 4
	}
	for ; i < len(mask); i++ {
		if mask[i] == 0 {
			continue
		}
		ma := uint32(mask[i])
		a := (255 - ma) * 0x101 * 0x101
		ma *= 0x101 * 0x101
		d := dst[4*i:][:4:4]
		d[0] = uint8((uint32(d[0])*a + uint32(c.R)*ma) / m >> 8)
		d[1] = uint8((uint32(d[1])*a + uint32(c.G)*ma) / m >> 8)
		d[2] = uint8((uint32(d[2])*a + uint32(c.B)*ma) / m >> 8)
		d[3] = uint8((uint32(d[3])*a + 255*ma) / m >> 8)
	}
}

// Draw puts a part of src, which starts at sp, over the part r of dst. The two must not share memory.
func Draw(dst *image.RGBA, r image.Rectangle, src *image.RGBA, sp image.Point) {
	by := sp.Sub(r.Min)
	r = r.Intersect(dst.Rect).Intersect(src.Rect.Sub(by))
	if r.Empty() {
		return
	}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		over(dst.Pix[dst.PixOffset(r.Min.X, y):][:4*r.Dx()], src.Pix[src.PixOffset(r.Min.X+by.X, y+by.Y):][:4*r.Dx()])
	}
}

// Ink puts a colour over dst through a mask, which has its corner at the given place.
func Ink(dst *image.RGBA, at image.Point, mask *image.Alpha, c color.Color) {
	r := mask.Rect.Sub(mask.Rect.Min).Add(at)
	if _, _, _, a := c.RGBA(); a != m {
		draw.DrawMask(dst, r, image.NewUniform(c), image.Point{}, mask, mask.Rect.Min, draw.Over)
		return
	}
	by := mask.Rect.Min.Sub(at)
	solid := color.NRGBAModel.Convert(c).(color.NRGBA)
	r = r.Intersect(dst.Rect)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		ink(dst.Pix[dst.PixOffset(r.Min.X, y):][:4*r.Dx()], mask.Pix[mask.PixOffset(r.Min.X+by.X, y+by.Y):][:r.Dx()], solid)
	}
}

// Light puts a row of light over a row of pixels. A pixel of light is red, green, blue and alpha, up to 255 and beyond.
func Light(dst []uint8, light [][4]float32) {
	dst = dst[:4*len(light)]
	i := 0
	if fast {
		i = lightFast(dst, light) / 4
	}
	for ; i < len(light); i++ {
		l, p := &light[i], dst[4*i:][:4:4]
		if l[3] <= 0 {
			continue
		}
		keep := 1 - min(l[3], 255)/255
		for k := range p {
			p[k] = uint8(min(255, float32(float32(p[k])*keep)+l[k]+.5))
		}
	}
}

// Shine makes a row of pixels from colours, each times its share. All get a part of their alpha more, which makes
// them paler.
func Shine(dst []uint8, colors [][4]float32, share []float32, pale float32) {
	dst, share = dst[:4*len(colors)], share[:len(colors)]
	i := 0
	if fast {
		i = shineFast(dst, colors, share, pale) / 4
	}
	for ; i < len(colors); i++ {
		c, p := &colors[i], dst[4*i:][:4:4]
		more := pale * c[3]
		for k := range p {
			p[k] = uint8(min(255, float32(c[k]*share[i])+more))
		}
	}
}

// Photo fills dst with the part of a photo that starts at sp.
func Photo(dst *image.RGBA, src *image.YCbCr, sp image.Point) {
	if !fast {
		draw.Draw(dst, dst.Rect, src, sp, draw.Src)
		return
	}
	by := sp.Sub(dst.Rect.Min)
	in := src.Rect.Sub(by).Intersect(dst.Rect)
	for y := in.Min.Y; y < in.Max.Y; y++ {
		row := dst.Pix[dst.PixOffset(in.Min.X, y):][:4*in.Dx()]
		x := in.Min.X + by.X
		for i := 0; i < len(row); {
			if (x+i/4)%2 == 0 {
				if n := photoFast(row[i:], src, x+i/4, y+by.Y); n > 0 {
					i += n
					continue
				}
			}
			c := src.YCbCrAt(x+i/4, y+by.Y)
			row[i], row[i+1], row[i+2] = color.YCbCrToRGB(c.Y, c.Cb, c.Cr)
			row[i+3] = 255
			i += 4
		}
	}
}

// Half makes a row from two rows that are twice as long: each pixel is the mean of four.
func Half(dst, a, b []uint8) {
	a, b = a[:2*len(dst)], b[:2*len(dst)]
	i := 0
	if fast {
		i = halfFast(dst, a, b)
	}
	for ; i+4 <= len(dst); i += 4 {
		s, t := a[2*i:2*i+8], b[2*i:2*i+8]
		for c := range 4 {
			dst[i+c] = uint8((int(s[c]) + int(s[c+4]) + int(t[c]) + int(t[c+4]) + 2) / 4)
		}
	}
}
