package main

import (
	"encoding/binary"
	"math"
)

// zoom is how many screen pixels share one computed colour. The X server
// blends between them.
const zoom = 8

// Light is a row of colours along one edge of the screen.
type Light struct {
	strength float64
	row      []byte // premultiplied BGRA
}

func newLight(width int, strength float64) *Light {
	return &Light{strength, make([]byte, 4*((width+zoom-1)/zoom))}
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

// colors go from the lowest band to the highest.
var colors = [bands][3]float64{
	{1.00, 0.16, 0.10}, // red
	{1.00, 0.48, 0.06}, // orange
	{0.80, 0.85, 0.12}, // yellow
	{0.12, 0.90, 0.35}, // green
	{0.05, 0.75, 0.90}, // cyan
	{0.22, 0.35, 1.00}, // blue
	{0.75, 0.22, 1.00}, // violet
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
					sum[c] += k * colors[b][c]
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
