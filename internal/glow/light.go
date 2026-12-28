package glow

import (
	"encoding/binary"
	"math"

	"github.com/unra73d/x11-aura-go/internal/light"
	"github.com/unra73d/x11-aura-go/internal/pix"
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
	wide  [][4]float32 // the row, with a colour for each pixel of the rays
	share []float32    // how much of it a pixel gets
	img   []byte       // the rays, with fine pixels for one on the screen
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
	if len(l.wide) != w {
		l.wide, l.share = make([][4]float32, w), make([]float32, w)
	}
	cells := len(l.row) / 4
	for x := range l.wide {
		at := max(0, min(float64(cells-1), float64(x*fine)/zoom-.5))
		i := int(at)
		j, k := min(i+1, cells-1), float32(at-float64(i))
		for n := range l.wide[x] {
			l.wide[x][n] = float32(l.row[4*i+n])*(1-k) + float32(l.row[4*j+n])*k
		}
	}
	reach := float32(h-1) * float32(.5+.5*loud)
	for y := range h {
		out := h - 1 - y
		white := float32(light.Horizon(float64(out * fine)))
		for x, b := range l.beams {
			f := max(0, 1-float32(out)/(reach*b.Long))
			l.share[x] = f*f*b.Bright + .5*white
		}
		pix.Shine(l.img[4*w*y:][:4*w], l.wide, l.share, .4*white)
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
