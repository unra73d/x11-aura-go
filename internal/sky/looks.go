package sky

import (
	"math"
	"strings"

	"github.com/unra73d/x11-aura-go/internal/light"
)

// scene is a sky: u is 0 in the middle, v goes from 0 at the top to 1 at the bottom.
type scene struct {
	light  func(u, v float64) rgb
	ridges []mountains // from far to near
}

type mountains struct {
	color rgb
	top   func(u float64) float64 // the height v where they begin
}

type look struct {
	Name, Label string
	make        func(dice, *noise, colors) scene
}

// Looks are the kinds of sky, by the names they have in the settings.
var Looks = []look{{"aura", "Aura: northern lights", arctic}, {Live, "Aura: moving northern lights", arctic}, {"aura-silk", "Aura: silk", silk}}

// Live is the sky that moves.
const Live = "aura-live"

// Is tells if a wallpaper is a sky and not a file.
func Is(name string) bool { return Label(name) != "" }

func Label(name string) string {
	for _, l := range Looks {
		if l.Name == name {
			return l.Label
		}
	}
	return ""
}

func pickLook(name string) look {
	for _, l := range Looks {
		if strings.EqualFold(l.Name, name) {
			return l
		}
	}
	return Looks[0]
}

// colors of one sky: the light from its lower edge upwards, and the night behind.
type colors struct {
	light [3]rgb
	night rgb
}

// pick takes the colours that the user has chosen. The rainbow has too many for a sky, so it gets the ones that
// northern lights have: from green to blue, with violet above.
func pick(d dice, p light.Palette) colors {
	first, step := d.n(light.Bands), 1+d.n(2)
	low, middle, high, night := d.in(135, 205), d.in(15, 50), d.in(45, 115), d.in(225, 262)
	if p != light.Spectrum {
		at := func(i int) rgb { return p[(first+i*step)%light.Bands] }
		return colors{[3]rgb{at(0), at(1), at(2)}, mix(rgb{.004, .0045, .009}, at(1), .02)}
	}
	return colors{[3]rgb{hue(low, .62), hue(low+middle, .66), hue(low+high, .72)}, scale(hue(night, .74), .05)}
}

func scale(c rgb, k float64) rgb { return rgb{c[0] * k, c[1] * k, c[2] * k} }

// hue is a colour of the circle in degrees; full says how far it is from white.
func hue(h, full float64) rgb {
	var c rgb
	for i, at := range []float64{0, 120, 240} {
		off := math.Abs(math.Mod(h-at+540, 360) - 180)
		c[i] = 1 - full*smooth(45, 125, off)
	}
	return c
}

func plus(c *rgb, col rgb, k float64) {
	for i := range c {
		c[i] += col[i] * k
	}
}

// arctic looks up from between black hills at folded bands high above, which run to the horizon.
func arctic(d dice, n *noise, c colors) scene {
	ox, oz, og := d.in(0, 200), d.in(0, 200), d.in(0, 200)
	sin, cos := math.Sincos(d.in(-.8, .8))
	valley, left, right := d.in(-.45, .45), d.in(.12, .36), d.in(.12, .36)
	return scene{
		light: func(u, v float64) rgb {
			up := max(0, .95-v)
			sum := scale(c.night, .55+1.5*math.Exp(-up*2.2))
			shift := dither(int(u*2000)+9000, int(v*2000)) // or the steps would show near the horizon
			way := path{u: u * .85, near: 1 / (up*1.35 + .27), sin: sin, cos: cos, ox: ox, oz: oz, shift: shift}
			shares, wide := way.follow(n)
			for i, k := range shares {
				plus(&sum, c.light[i], k*.17)
			}
			plus(&sum, mix(c.light[1], c.light[2], .5), .24*wide*smooth(0, .3, up)) // the air shines too
			if low := math.Exp(-up * up / .03); low > 1e-5 {
				haze := smooth(-.2, .5, n.cloud(u*.9+og, v*4.5+og, 4)) * low
				plus(&sum, mix(c.light[0], c.night, .4), .10*haze)
			}
			return sum
		},
		ridges: []mountains{
			{mix(rgb{}, mix(c.night, c.light[1], .12), .28), func(u float64) float64 {
				return .93 - .17*peaks(n, u*1.5+og+50, 6) - .03*n.at(u*1.2+og, 35)
			}},
			{rgb{.0010, .0011, .0018}, func(u float64) float64 {
				side := u - valley
				rise := left
				if side > 0 {
					rise = right
				}
				hill := smooth(.02, 1.05, math.Abs(side))
				return .975 - rise*hill*(.75+.75*peaks(n, u*1.9+og, 7)) - .03*peaks(n, u*4+og, 5)
			}},
		},
	}
}

const steps = 72 // along a path; the fast code needs a multiple of 8

// path is one line of sight through the bands.
type path struct{ u, near, sin, cos, ox, oz, shift float64 }

// follow adds up the light on the path: how much there is of each of the three colours, and of the soft shine around.
func (p *path) follow(n *noise) (shares [3]float64, wide float64) {
	if fast {
		return p.followFast(n)
	}
	return p.followPlain(n)
}

func (p *path) followPlain(n *noise) (shares [3]float64, wide float64) {
	for i := range steps {
		f := (float64(i) + p.shift) / steps
		z := (1 + 1.15*f) * p.near
		x := p.u * z
		x, z = x*p.cos-z*p.sin+p.ox, x*p.sin+z*p.cos+p.oz
		w := n.cloud(x*.42, z*.42, 2)
		band := 2.2 * n.at(x*.5+1.4*w, z*.8+1.1*w)
		edge := max(0, 1-math.Abs(band*.75))
		wide += edge * edge / steps * math.Exp(-1.5*f)
		edge = max(0, 1-math.Abs(band))
		k := edge * edge * edge
		k *= k
		if k < .002 {
			continue
		}
		rays := .62 + .55*n.at(x*3.2, z*3.2) + .4*n.at(x*11, z*11)
		k *= max(0, rays) * math.Exp(-2.7*f) * smooth(0, .09, f) * (.45 + .75*smooth(-.4, .4, n.at(x*.35+7, z*.35)))
		a, b := smooth(.02, .4, f), smooth(.3, .95, f)
		shares[0] += k * (1 - a) * (1 - b)
		shares[1] += k * a * (1 - b)
		shares[2] += k * b
	}
	return shares, wide
}

// peaks is a line of mountains between 0 and about 1: sharp above and round below.
func peaks(n *noise, x float64, octaves int) float64 {
	sum, size, last := 0., .62, 1.
	for i := range octaves {
		p := 1 - math.Abs(1.6*n.at(x, 15+7.3*float64(i)))
		p = max(0, p) * max(0, p)
		sum += p * size * last // rough above, smooth in the valleys
		last = min(1, p*1.3)
		x, size = x*2.07+3.1, size*.46
	}
	return sum
}

// silk is a cloth of light without any rays.
func silk(d dice, n *noise, c colors) scene {
	o, slope := d.in(0, 200), d.in(-.35, .35)
	return scene{light: func(u, v float64) rgb {
		sum := c.night
		for i := range 4 {
			f := float64(i)
			x := u*.8 + o + f*.37
			y := .55 + slope*u + .34*n.at(x, 2+f*.22) + .12*n.at(x*2.3, 8+f*.3) + (f-1.5)*.05
			wide := .10 + .09*n.at(x*1.4, 30+f)
			off := v - y
			k := 0.
			if off > 0 {
				k = math.Exp(-off * off / (.02 * wide * wide * 20))
			} else {
				k = math.Exp(off / (wide * 1.05))
			}
			k *= .55 + .6*n.at(x*1.7, 50+f+v*.8)
			plus(&sum, mix(c.light[i%3], c.light[(i+1)%3], smooth(-.25, .05, -off)), max(0, k)*.42)
		}
		return sum
	}}
}
