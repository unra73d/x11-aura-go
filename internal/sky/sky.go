package sky

import (
	"image"
	"math"
	"math/rand/v2"
	"runtime"
	"sync"

	"github.com/unra73d/x11-aura-go/internal/light"
)

// dice gives the same numbers for the same seed, also with later versions of Go.
type dice struct{ *rand.ChaCha8 }

func (d dice) unit() float64               { return float64(d.Uint64()>>11) / (1 << 53) }
func (d dice) in(from, to float64) float64 { return from + (to-from)*d.unit() }
func (d dice) n(n int) int                 { return int(d.unit() * float64(n)) }

// noise is a smooth random surface with values from about -1 to 1.
type noise struct {
	// For each point of a grid that repeats after 256, the directions, 0 to 7, at the four corners of the square that
	// starts there. Each takes three bits.
	squares [1 << 16]uint16
}

func newNoise(d dice) *noise {
	var perm [256]uint8
	for i := range perm {
		perm[i] = uint8(i)
	}
	for i := 255; i > 0; i-- {
		j := d.n(i + 1)
		perm[i], perm[j] = perm[j], perm[i]
	}
	n := &noise{}
	for i := range n.squares {
		corner := func(right, down int) uint16 {
			return uint16(perm[(int(perm[(i+right)&255])+i>>8+down)&255] & 7)
		}
		n.squares[i] = corner(0, 0) | corner(1, 0)<<3 | corner(0, 1)<<6 | corner(1, 1)<<9
	}
	return n
}

func (n *noise) at(x, y float64) float64 {
	fx, fy := math.Floor(x), math.Floor(y)
	xi, yi := int(fx)&255, int(fy)&255
	x, y = x-fx, y-fy
	square := n.squares[yi<<8|xi]
	corner := func(i, j int, dx, dy float64) float64 {
		switch square >> (3*i + 6*j) & 7 {
		case 0:
			return dx + dy
		case 1:
			return dx - dy
		case 2:
			return -dx + dy
		case 3:
			return -dx - dy
		case 4:
			return 1.414 * dx
		case 5:
			return -1.414 * dx
		case 6:
			return 1.414 * dy
		}
		return -1.414 * dy
	}
	ease := func(t float64) float64 { return t * t * t * (t*(t*6-15) + 10) }
	u, v := ease(x), ease(y)
	a := corner(0, 0, x, y)*(1-u) + corner(1, 0, x-1, y)*u
	b := corner(0, 1, x, y-1)*(1-u) + corner(1, 1, x-1, y-1)*u
	return a*(1-v) + b*v
}

// cloud adds finer and finer noise.
func (n *noise) cloud(x, y float64, octaves int) float64 {
	sum, size := 0., .6
	for range octaves {
		sum += n.at(x, y) * size
		x, y, size = x*2.03+17.1, y*2.03+9.7, size*.5
	}
	return sum
}

func smooth(from, to, v float64) float64 {
	t := max(0, min(1, (v-from)/(to-from)))
	return t * t * (3 - 2*t)
}

type rgb = [3]float64

func mix(a, b rgb, t float64) rgb {
	return rgb{a[0] + (b[0]-a[0])*t, a[1] + (b[1]-a[1])*t, a[2] + (b[2]-a[2])*t}
}

// Draw makes the picture in the look with this name. Other sizes show the same sky, wider ones more of it.
func Draw(name string, seed Seed, colors light.Palette, size image.Point) *image.RGBA {
	return paint(name, seed, colors, size, 1)
}

// How strong the light is in the two pictures of a sky that moves. It goes from one to the other in some places.
// In a still one it is 1.
const (
	Dim    = .42
	Bright = 1.55
)

func paint(name string, seed Seed, colors light.Palette, size image.Point, strong float64) *image.RGBA {
	d := dice{rand.NewChaCha8(seed)}
	s := pickLook(name).make(d, newNoise(d), pick(d, colors))
	img := image.NewRGBA(image.Rectangle{Max: size})
	// The light is smooth, so half of the points are enough.
	hw, hh := size.X/2+2, size.Y/2+2
	half := make([]rgb, hw*hh)
	h := float64(size.Y)
	rows(hh, func(y int) {
		for x := range hw {
			half[y*hw+x] = scale(s.light((float64(2*x)-float64(size.X)/2)/h, float64(2*y)/h), strong)
		}
	})
	stars := makeStars(d, size)
	tops := make([][]float64, len(s.ridges)) // the rows where the mountains start
	for i, m := range s.ridges {
		tops[i] = make([]float64, size.X)
		for x := range size.X {
			tops[i][x] = m.top((float64(x)-float64(size.X)/2)/h) * h
		}
	}
	rows(size.Y, func(y int) {
		line := make([]rgb, size.X)
		for x := range line {
			a, b := half[y/2*hw+x/2], half[y/2*hw+x/2+1]
			c, e := half[(y/2+1)*hw+x/2], half[(y/2+1)*hw+x/2+1]
			line[x] = mix(mix(a, b, float64(x&1)/2), mix(c, e, float64(x&1)/2), float64(y&1)/2)
		}
		for _, st := range stars[y] {
			st.draw(line, y)
		}
		for x, c := range line {
			for i, m := range s.ridges {
				if k := float64(y) + 1 - tops[i][x]; k > 0 {
					c = mix(c, m.color, min(1, k))
				}
			}
			p := img.Pix[y*img.Stride+4*x:][:4]
			grain := dither(x, y)
			for i, v := range c {
				p[i] = uint8(max(0, min(255, tone(v)+grain)))
			}
			p[3] = 255
		}
	})
	return img
}

// The table of tone has toneSteps entries for each doubling of the light, from 2^toneLow to 2^toneHigh.
const (
	toneBits  = 6
	toneSteps = 1 << toneBits
	toneLow   = -16
	toneHigh  = 4
)

var toneTable = sync.OnceValue(func() *[(toneHigh-toneLow)*toneSteps + 1]float64 {
	var t [(toneHigh-toneLow)*toneSteps + 1]float64
	for i := range t {
		t[i] = exactTone(math.Ldexp(1+float64(i%toneSteps)/toneSteps, toneLow+i/toneSteps))
	}
	return &t
})

// exactTone is how bright a light looks in the picture, up to 255. Nothing is ever cut off.
func exactTone(v float64) float64 { return 255 * math.Pow(1-math.Exp(-v), 1/1.6) }

// tone is exactTone from a table, for the millions of points of a picture.
func tone(v float64) float64 {
	const first = (1023 + toneLow) << toneBits
	if !(v > 1./(1<<-toneLow)) || v >= 1<<toneHigh {
		return exactTone(max(0, v))
	}
	bits := math.Float64bits(v) // the exponent and the first bits after it are the place in the table
	i := bits>>(52-toneBits) - first
	part := float64(bits&(1<<(52-toneBits)-1)) / (1 << (52 - toneBits))
	t := toneTable()
	return t[i] + (t[i+1]-t[i])*part
}

// dither hides the steps between dark colours.
func dither(x, y int) float64 {
	v := uint32(x)*374761393 + uint32(y)*668265263
	v = (v ^ v>>13) * 1274126177
	return float64((v^v>>16)&1023) / 1023
}

type star struct {
	x, y, radius, light float64
	color               rgb
	flare               float64
}

// makeStars lists for each row the stars that shine into it.
func makeStars(d dice, size image.Point) [][]star {
	list := make([][]star, size.Y)
	h := float64(size.Y)
	scale := h / 1080
	const wide = 4 // the sky goes on beyond the picture
	for range 420 {
		u, v := d.in(-wide/2, wide/2), d.unit()
		big, warm := d.unit(), d.unit()
		st := star{x: u*h + float64(size.X)/2, y: v * h}
		m := math.Pow(big, 9)
		st.light = (.03 + .22*big*big*big + 1.1*m) * min(1, .3+.7*scale)
		st.radius = max(.5, (.55+.7*m)*scale)
		st.color = mix(rgb{.72, .82, 1}, rgb{1, .86, .70}, smooth(.35, .95, warm))
		if big > .993 {
			st.flare = (8 + 1600*(big-.993)) * scale
		}
		reach := max(4*st.radius, st.flare)
		for y := max(0, int(st.y-reach)); y <= min(size.Y-1, int(st.y+reach)); y++ {
			list[y] = append(list[y], st)
		}
	}
	return list
}

func (st *star) draw(line []rgb, y int) {
	reach := max(4*st.radius, st.flare)
	dy := float64(y) + .5 - st.y
	for x := max(0, int(st.x-reach)); x <= min(len(line)-1, int(st.x+reach)); x++ {
		dx := float64(x) + .5 - st.x
		r := dx*dx + dy*dy
		v := math.Exp(-r / (2 * st.radius * st.radius))
		if st.flare > 0 {
			d := math.Sqrt(r) / st.flare
			if d < 1 {
				thin := math.Exp(-min(math.Abs(dx), math.Abs(dy)) / (.5 * st.radius))
				v += (1 - d) * (1 - d) * (1 - d) * (.05 + .4*thin)
			}
		}
		v *= st.light
		for i := range line[x] {
			line[x][i] += st.color[i] * v
		}
	}
}

// rows runs do for all lines, on all processors.
func rows(n int, do func(y int)) {
	var wg sync.WaitGroup
	workers := runtime.GOMAXPROCS(0)
	for w := range workers {
		wg.Go(func() {
			for y := w; y < n; y += workers {
				do(y)
			}
		})
	}
	wg.Wait()
}
