package wheel

import (
	"math"
	"testing"
)

// Every direction belongs to one sector, for any number of things and on every page.
func TestSectors(t *testing.T) {
	for total := range 40 {
		seen := 0
		for n := range Pages(total) {
			p := PageOf(total, n)
			seen += p.Things
			sum := 0.
			for _, i := range p.Sectors() {
				turn, wide := p.Sector(i)
				sum += wide
				c := Place(turn, 200)
				if got := p.At(float64(c.X), float64(c.Y)); got != i {
					t.Errorf("%d things, page %d: sector %d is found as %d", total, n, i, got)
				}
			}
			if total > 0 && math.Abs(sum-1) > 1e-9 {
				t.Errorf("%d things, page %d: the sectors fill %v of the circle", total, n, sum)
			}
		}
		if seen != total {
			t.Errorf("%d things: %d places", total, seen)
		}
	}
}
