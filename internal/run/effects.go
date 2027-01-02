package run

import (
	"image"
	"image/color"
	"math"

	"github.com/unra73d/x11-aura-go/internal/pix"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// bigName paints a name for a flight: 19 px with its glow.
func bigName(name string, c color.NRGBA, bold *ui.Fonts) *image.RGBA {
	name = cutName(name, 32)
	const px, pad = 19, 16
	tw := bold.Width(name, px)
	iw, ih := max(1, tw+2*pad), px+2*pad
	maskImg := image.NewRGBA(image.Rect(0, 0, iw, ih))
	bold.Left(maskImg, name, pad, ih/2, px, color.White)
	alpha := make([]float32, iw*ih)
	for i := range alpha {
		alpha[i] = float32(maskImg.Pix[4*i+3]) / 255
	}
	glow := pix.BlurAlpha(alpha, iw, ih, 4.5)
	out := image.NewRGBA(image.Rect(0, 0, iw, ih))
	for i := range alpha {
		ta := float64(alpha[i])
		ga := math.Min(1, float64(glow[i])*.9)
		oa := ta + ga*(1-ta)
		p := out.Pix[4*i:]
		p[0] = uint8(min(255, float64(c.R)*oa+.5))
		p[1] = uint8(min(255, float64(c.G)*oa+.5))
		p[2] = uint8(min(255, float64(c.B)*oa+.5))
		p[3] = uint8(min(255, oa*255+.5))
	}
	return out
}

// paintFlame draws the fire behind a flying name, which is at the right end.
func paintFlame(img *image.RGBA, c color.NRGBA, moment float64) {
	clear(img.Pix)
	const fw, fh = 300, 90
	for i := range 22 {
		f := float64(i)/21 - .5
		own := math.Mod(math.Abs(math.Sin(float64(i)*12.9898)*43758.5453), 1)
		glim := .7 + .3*math.Sin(moment*2*math.Pi*float64(1+i%3)+float64(i)*2.4)
		long := (60 + own*240) * (1 - math.Abs(f)*.9) * glim
		a := glim * (.18 + own*.38)
		cosA, sinA := math.Cos(f*.42), math.Sin(f*.42)
		for d := 0.; d < long; d++ {
			px, py := float64(fw)-1-d*cosA, float64(fh)/2+f*30+d*sinA
			fade := a * (1 - d/long)
			if t := d / 8; t < 1 {
				fade *= t * t * (3 - 2*t)
			}
			for k := -4; k <= 4; k++ {
				X, Y := int(px), int(py)+k
				if X < 0 || Y < 0 || X >= fw || Y >= fh {
					continue
				}
				v := fade * math.Exp(-float64(k*k)/6)
				o := img.PixOffset(X, Y)
				for j, b := range [4]float64{float64(c.R), float64(c.G), float64(c.B), 255} {
					img.Pix[o+j] = byte(min(255, float64(img.Pix[o+j])+v*b))
				}
			}
		}
	}
}

// paintPuff paints a small cloud of a few soft balls stuck together.
func paintPuff(c color.NRGBA) *image.RGBA {
	const size = 96
	balls := [][3]float64{{48, 52, 32}, {30, 56, 22}, {68, 56, 24}, {40, 38, 22}, {60, 40, 20}}
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		for x := range size {
			total := 0.0
			for _, b := range balls {
				d := math.Hypot(float64(x)+.5-b[0], float64(y)+.5-b[1]) / b[2]
				if d >= 1 {
					continue
				}
				var a float64
				if d < .6 {
					a = .467 + (.2-.467)*(d/.6)
				} else {
					a = .2 * (1 - (d-.6)/.4)
				}
				total = a + total*(1-a)
			}
			p := img.Pix[4*(y*size+x):]
			p[0] = uint8(math.Round(float64(c.R) * total))
			p[1] = uint8(math.Round(float64(c.G) * total))
			p[2] = uint8(math.Round(float64(c.B) * total))
			p[3] = uint8(math.Round(255 * total))
		}
	}
	return img
}

type flameImg struct {
	g, moment int
	img       *image.RGBA
}

// paintFlames paints all the flame sprites, one moment of all colours at a time.
func paintFlames(colors [4]color.NRGBA, out chan<- flameImg) {
	guard("flames", func() {
		for m := range 16 {
			for g := range colors {
				img := image.NewRGBA(image.Rect(0, 0, 300, 90))
				paintFlame(img, colors[g], float64(m)/16)
				out <- flameImg{g: g, moment: m, img: img}
			}
		}
	})
}
