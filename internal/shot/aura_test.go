package shot

import (
	"image"
	"image/color"
	"image/draw"
	"testing"

	"github.com/unra73d/x11-aura-go/internal/light"
)

// The strips must hold all of the light, and nothing twice.
func TestStrips(t *testing.T) {
	screen := image.Rect(0, 0, 700, 500)
	for _, r := range []image.Rectangle{image.Rect(100, 100, 500, 400), image.Rect(200, 200, 240, 210), screen, image.Rect(0, 0, 350, 500)} {
		a := newAura(r, screen, light.Spectrum)
		a.step(bloom)
		want := image.NewRGBA(screen)
		a.ring.Draw(want, r.Min)
		got := image.NewRGBA(screen)
		seen := image.NewAlpha(screen)
		for _, s := range a.strips() {
			s = s.Intersect(screen)
			part := image.NewRGBA(s)
			a.ring.Draw(part, r.Min)
			draw.Draw(got, s, part, s.Min, draw.Src)
			for y := s.Min.Y; y < s.Max.Y; y++ {
				for x := s.Min.X; x < s.Max.X; x++ {
					if seen.AlphaAt(x, y).A != 0 {
						t.Fatalf("%v: %d, %d is drawn twice", r, x, y)
					}
					seen.SetAlpha(x, y, color.Alpha{A: 1})
				}
			}
		}
		for i := range want.Pix {
			if want.Pix[i] != got.Pix[i] {
				t.Fatalf("%v: light is missing at %d, %d", r, i/4%700, i/4/700)
			}
		}
	}
}
