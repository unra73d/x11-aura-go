package light

import "math"

// Beam is the light at one place of an edge when the aura is made of rays.
type Beam struct{ Bright, Long float32 } // both up to about 1

// Beams fills a row that closes in a circle, where each step is unit pixels long. The rays stay where they
// are; each one glimmers for itself.
func Beams(dst []Beam, t, unit float64) {
	clear(dst)
	n := float64(len(dst))
	for i, l := range [...]struct{ width, bright, long, speed float64 }{{90, .30, .55, .35}, {31, .32, .30, .6}, {12, .26, .15, .9}, {5, .12, 0, 1.3}} {
		count := max(3, int(math.Round(n*unit/l.width)))
		at := func(k int) float64 {
			f := float64(k%count) + 100*float64(i)
			own := math.Mod(math.Abs(math.Sin(f*12.9898)*43758.5453), 1) // how much of a ray it is at all
			return own * (.62 + .38*math.Sin(t*l.speed*(.7+.6*math.Mod(f*.618, 1))+f*2.4))
		}
		k, a, b := -1, 0., 0.
		for j := range dst {
			pos := float64(j) * float64(count) / n
			if int(pos) != k {
				k = int(pos)
				a, b = at(k), at(k+1)
			}
			p := pos - float64(k)
			v := a + (b-a)*p*p*(3-2*p)
			dst[j].Bright += float32(l.bright * v)
			dst[j].Long += float32(l.long * v)
		}
	}
	for i, b := range dst {
		s := max(0, min(1, (float64(b.Bright)-.14)/.42))
		dst[i] = Beam{float32(.08 + 1.2*s*s*(3-2*s)), float32(min(1, .36+1.3*float64(b.Long)))}
	}
}

// Horizon is the thin bright line where the light comes over an edge, at a distance from it.
func Horizon(dist float64) float64 { return .75 * math.Exp(-dist/3.2) }
