package light

import (
	"image"
	"math"
)

const cells = 16

// Edge has the colours of a picture near its four sides, clockwise from the top left corner.
type Edge [4][cells][3]float64

// EdgeOf reads the colours of a picture, best of a small one. Colourful places count more than gray ones.
func EdgeOf(img *image.RGBA) *Edge {
	e := &Edge{}
	b := img.Rect
	for side := range e {
		for i := range cells {
			var sum [3]float64
			n := 0.
			const deep, wide = 6, 5
			for u := range wide {
				for v := range deep {
					along, in := (float64(i)+(float64(u)+.5)/wide)/cells, (float64(v)+.5)/deep/3 // a third of the picture
					x, y := along, in
					switch side {
					case 1:
						x, y = 1-in, along
					case 2:
						x, y = 1-along, 1-in
					case 3:
						x, y = in, 1-along
					}
					p := img.Pix[img.PixOffset(b.Min.X+int(x*float64(b.Dx())), b.Min.Y+int(y*float64(b.Dy()))):]
					r, g, bl := float64(p[0])/255, float64(p[1])/255, float64(p[2])/255
					w := .04 + (max(r, g, bl)-min(r, g, bl))*(1-.7*in*3)
					sum[0], sum[1], sum[2], n = sum[0]+r*w, sum[1]+g*w, sum[2]+bl*w, n+w
				}
			}
			top := max(sum[0], sum[1], sum[2]) / n
			if top < .01 {
				continue // black gives no light
			}
			// Dark colours shine too, but less.
			k := math.Pow(top, -.6) / n
			for c := range sum {
				e[side][i][c] = math.Min(1, sum[c]*k)
			}
		}
	}
	return e
}

// near is the colour at a place of the row.
func (l *Ring) near(at float64) [3]float64 {
	n := float64(l.length())
	at = math.Mod(at+n, n)
	side := 0
	for ; side < 3; side++ {
		if long := float64([3]int{l.Size.X, l.Size.Y, l.Size.X}[side]); at < long+turn {
			break
		} else {
			at -= long + turn
		}
	}
	long := float64([4]int{l.Size.X, l.Size.Y, l.Size.X, l.Size.Y}[side])
	return l.Edge[side][min(cells-1, max(0, int(at/max(1, long)*cells)))]
}
