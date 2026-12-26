package light

import (
	"image/color"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

// Rays tells if the lights are made of rays.
func Rays(t conf.Theme) bool { return t.AuraShape == "rays" }

// Of has the colours that the user has chosen for all lights.
func Of(t conf.Theme) Palette {
	switch t.Aura {
	case "accent":
		c := t.Accent // as bright as it can be
		k := 255 / float64(max(c.R, c.G, c.B, 1))
		return Shades(color.NRGBA{R: uint8(float64(c.R) * k), G: uint8(float64(c.G) * k), B: uint8(float64(c.B) * k), A: 255})
	case "own":
		var list []Palette
		for _, c := range t.AuraColors {
			if c.A > 0 {
				list = append(list, Shades(c))
			}
		}
		if len(list) == 0 {
			break
		}
		var p Palette
		for i := range p { // they take turns, a little different each time
			p[i] = list[i%len(list)][Bands/2+(i/len(list))%3-1]
		}
		if len(list) == 1 {
			p = list[0]
		}
		return p
	}
	return Spectrum
}
