package notify

import (
	"image"
	"image/color"
	"testing"

	"github.com/unra73d/x11-aura-go/internal/ui"
	"time"
)

func TestIconColor(t *testing.T) {
	white := color.NRGBA{R: 250, G: 250, B: 250, A: 255}
	img := image.NewRGBA(image.Rect(0, 0, 10, 10))
	for i := range 100 {
		c := color.RGBA{R: 120, G: 120, B: 120, A: 255}
		if i < 40 {
			c = color.RGBA{R: 100, G: 50, B: 0, A: 255}
		} else if i < 60 {
			c = color.RGBA{B: 100, A: 255}
		}
		img.SetRGBA(i%10, i/10, c)
	}
	if c := ui.IconColor(img, white); c.R != 255 || c.G < 120 || c.G > 135 || c.B != 0 {
		t.Error("orange:", c)
	}
	for i := range img.Pix {
		img.Pix[i] = 90
	}
	if c := ui.IconColor(img, white); c != white {
		t.Error("gray:", c)
	}
	if c := ui.IconColor(image.NewRGBA(image.Rect(0, 0, 4, 4)), white); c != white {
		t.Error("empty:", c)
	}
}

func TestStrength(t *testing.T) {
	now := time.Now()
	c := &card{note: &note{}, aura: &aura{born: now}, total: 10 * time.Second, end: now.Add(5 * time.Second)}
	if p, moves := c.strength(now); p < .69 || p > .72 || !moves {
		t.Error("half of the time:", p, moves)
	}
	if p, _ := c.strength(now.Add(time.Minute)); p != 0 {
		t.Error("after the end:", p)
	}
	c.inside = true
	if p, moves := c.strength(now); p != 1 || !moves {
		t.Error("under the pointer:", p, moves)
	}
	c = &card{note: &note{critical: true}, aura: &aura{born: now.Add(-breathe)}}
	if _, moves := c.strength(now); moves {
		t.Error("a critical card moves forever")
	}
}
