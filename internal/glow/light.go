package glow

import (
	"encoding/binary"
	"math"

	"github.com/unra73d/x11-aura-go/internal/light"
)

// zoom is how many screen pixels share one computed colour. The X server
// blends between them.
const zoom = 8

// Light is a row of colours along one edge of the screen.
type Light struct {
	strength float64
	colors   light.Palette // from the lowest band to the highest
	row      []byte        // premultiplied BGRA

	rays  bool
	beams []light.Beam
	img   []byte // the rays, with fine pixels for one on the screen
}

const fine = 2

// paintRays makes a picture of rays over the bottom edge from the row of colours, which must be painted before.
func (l *Light) paintRays(width, depth int, loud, t float64) (w, h int) {
	w, h = (width+fine-1)/fine, (depth+fine-1)/fine
	if len(l.beams) != w {
		l.beams = make([]light.Beam, w)
	}
	if len(l.img) != 4*w*h {
		l.img = make([]byte, 4*w*h)
	}
	light.Beams(l.beams, t, .65*fine) // a third fewer than pixels would give
	cells := len(l.row) / 4
	for x := range w {
		at := max(0, min(float64(cells-1), float64(x*fine)/zoom-.5))
		i := int(at)
		j, k := min(i+1, cells-1), float32(at-float64(i))
		var c [4]float32
		for n := range c {
			c[n] = float32(l.row[4*i+n])*(1-k) + float32(l.row[4*j+n])*k
		}
		b := l.beams[x]
		for y := range h {
			out := float64(h - 1 - y)
			f := 1 - out/(float64(h-1)*float64(b.Long)*(.5+.5*loud))
			v := float32(0)
			if f > 0 {
				v = float32(f*f) * b.Bright
			}
			white := float32(light.Horizon(out * fine))
			pale := .4 * white * c[3]
			v += .5 * white
			p := l.img[4*(y*w+x):][:4]
			for n := range p {
				p[n] = byte(min(255, c[n]*v+pale))
			}
		}
	}
	return w, h
}

func newLight(width int, strength float64) *Light {
	return &Light{strength: strength, colors: light.Spectrum, row: make([]byte, 4*((width+zoom-1)/zoom))}
}

// fade returns the brightness by distance from the edge, as BGRA with only
// the alpha in use. The last step is zero.
func fade(depth int) []byte {
	pix := make([]byte, 4*depth)
	for d := range depth {
		t := 1 - float64(d)/float64(depth-1)
		pix[4*d+3] = byte(255*t*t + 0.5)
	}
	return pix
}

// paint computes the row for the time t, in seconds. The left half shows the
// left channel and the right half the right one. Each band is a spot of its
// own colour: the lowest in the middle of the screen, the highest at the side.
// The halves mirror each other. A louder spot is brighter and wider.
func (l *Light) paint(level *Levels, t float64) {
	type spot struct{ at, width, bright float64 }
	var spots [2][bands]spot
	for ch := range spots {
		for b := range bands {
			v := level[ch][b]
			at := (float64(b)+0.5)/bands + 0.03*math.Sin(t/(5+float64(b))+float64(3*b))
			spots[ch][b] = spot{at, 0.045 + 0.05*v, v}
		}
	}
	n := len(l.row) / 4
	for i := range n {
		x := 2*(float64(i)+0.5)/float64(n) - 1
		var sum [3]float64
		for ch := range spots {
			from := x // distance from the middle, towards the side of the channel
			if ch == 0 {
				from = -x
			}
			for b, s := range spots[ch] {
				d := (from - s.at) / s.width
				if d*d > 12 || s.bright < 0.004 {
					continue
				}
				k := s.bright * math.Exp(-d*d/2)
				for c := range sum {
					sum[c] += k * l.colors[b][c]
				}
			}
		}
		var out [3]uint32
		for c := range out {
			out[c] = uint32(255 * l.strength * min(1, sum[c]))
		}
		binary.LittleEndian.PutUint32(l.row[4*i:], out[2]|out[1]<<8|out[0]<<16|max(out[0], out[1], out[2])<<24)
	}
}
