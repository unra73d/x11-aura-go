// Package wheel cuts a circle into sectors, for choosing something around a field in the middle.
package wheel

import (
	"image"
	"math"

	"github.com/unra73d/x11-aura-go/internal/light"
)

// Slots is how many sectors there can be. When not everything fits, two at the bottom turn the page.
const Slots = 8

// These are the numbers of the sectors that turn the page.
const (
	On   = Slots
	Back = Slots + 1
)

// PerPage is how many of so many things there are at once.
func PerPage(total int) int {
	if total > Slots {
		return Slots - 2
	}
	return Slots
}

// Pages is into how many pages they go. There is always one.
func Pages(total int) int { return max(1, (total+PerPage(total)-1)/PerPage(total)) }

// Page is what is in the circle now.
type Page struct {
	Things int
	Turns  bool // there are other pages
}

// PageOf makes one of the pages.
func PageOf(total, page int) Page {
	n := PerPage(total)
	return Page{max(0, min(n, total-page*n)), Pages(total) > 1}
}

// Sectors are the numbers of all sectors.
func (p Page) Sectors() (list []int) {
	for i := range p.Things {
		list = append(list, i)
	}
	if p.Turns {
		list = append(list, On, Back)
	}
	return list
}

// Sector is the middle direction of a sector, clockwise from the top, and how wide it is, both in turns. The things
// share the circle evenly, or what the two at the bottom leave of it.
func (p Page) Sector(i int) (turn, wide float64) {
	n := float64(max(1, p.Things))
	switch {
	case !p.Turns:
		return float64(i) / n, 1 / n
	case i == On:
		return .5 - .5/Slots, 1. / Slots
	case i == Back:
		return .5 + .5/Slots, 1. / Slots
	}
	wide = (1 - 2./Slots) / n
	return math.Mod(.5+1./Slots+(float64(i)+.5)*wide, 1), wide
}

// At finds the sector in a direction from the middle, or -1.
func (p Page) At(dx, dy float64) int {
	for _, i := range p.Sectors() {
		turn, wide := p.Sector(i)
		if d := light.Turn(dx, dy) - turn; math.Abs(d-math.Round(d)) <= wide/2 {
			return i
		}
	}
	return -1
}

// Place is a point in a direction, seen from the middle.
func Place(turn, far float64) image.Point {
	a := 2 * math.Pi * turn
	return image.Pt(int(math.Round(far*math.Sin(a))), -int(math.Round(far*math.Cos(a))))
}

// Aim turns the light towards a direction.
type Aim struct {
	toward, power float64
}

// Move makes one step towards the direction, or towards none, and returns the strength of the light all around.
func (a *Aim) Move(turn float64, any bool) (weight [256]float32) {
	want := 0.
	if any {
		if a.power < .05 {
			a.toward = turn
		}
		d := turn - a.toward
		d -= math.Round(d) // the shorter way around
		a.toward += d * .35
		want = 1
	}
	a.power += (want - a.power) * .3
	for i := range weight {
		d := float64(i)/256 - a.toward
		d -= math.Round(d)
		weight[i] = float32(.75 + a.power*(-.42+.95*math.Exp(-(d*d)/(2*.1*.1))))
	}
	return weight
}

// Still reports whether the light has arrived there.
func (a *Aim) Still(turn float64, any bool) bool {
	if !any {
		return a.power < .02
	}
	d := turn - a.toward
	return a.power > .98 && math.Abs(d-math.Round(d)) < .003
}
