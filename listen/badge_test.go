package main

import (
	"image"
	"image/draw"
	"image/png"
	"os"
	"testing"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

// The light has many colours, reaches further when the voice is loud, and never leaves the window.
func TestAuraColours(t *testing.T) {
	for _, shape := range []string{"cloud", "rays"} {
		t.Run(shape, func(t *testing.T) { testAura(t, shape) })
	}
}

func testAura(t *testing.T, shape string) {
	theme := conf.DefaultTheme()
	theme.AuraShape = shape
	sheet := image.NewRGBA(image.Rect(0, 0, 4*auraSize, auraSize))
	draw.Draw(sheet, sheet.Rect, image.Black, image.Point{}, draw.Src)
	var sums [4]int
	for i, c := range []struct {
		look
		loud float64
	}{{listening, 0}, {listening, .8}, {thinking, 0}, {failed, 0}} {
		var a aura
		img := image.NewRGBA(image.Rect(0, 0, auraSize, auraSize))
		for range 60 {
			a.step(c.look, c.loud)
		}
		a.draw(img, c.look, theme)
		for k := 0; k < len(img.Pix); k += 4 {
			p := img.Pix[k : k+4]
			if max(p[0], p[1], p[2]) > p[3] {
				t.Fatal("a colour is brighter than its alpha")
			}
			sums[i] += int(p[3])
		}
		if img.Pix[3] != 0 {
			t.Error("light in the corner")
		}
		draw.Draw(sheet, img.Rect.Add(image.Pt(i*auraSize, 0)), img, image.Point{}, draw.Over)
	}
	sign := core * core * 801 // it is the same in all of them: pi times 255
	if sums[1]-sign < (sums[0]-sign)*3/2 {
		t.Error("a loud voice must shine more", sums)
	}
	if p := os.Getenv("PICTURE"); p != "" {
		f, _ := os.Create(p + "-" + shape + ".png")
		png.Encode(f, sheet)
		f.Close()
	}
}

func BenchmarkAura(b *testing.B) {
	var a aura
	img := image.NewRGBA(image.Rect(0, 0, auraSize, auraSize))
	for b.Loop() {
		a.step(listening, .5)
		a.draw(img, listening, conf.DefaultTheme())
	}
}

// However loud the voice is, the light ends long before the window does.
func TestLightIsShort(t *testing.T) {
	for _, shape := range []string{"cloud", "rays"} {
		t.Run(shape, func(t *testing.T) { testShort(t, shape) })
	}
}

func testShort(t *testing.T, shape string) {
	theme := conf.DefaultTheme()
	theme.AuraShape = shape
	reach := func(loud float64) (far float64) {
		var a aura
		img := image.NewRGBA(image.Rect(0, 0, auraSize, auraSize))
		for range 200 {
			a.step(listening, loud)
			a.draw(img, listening, theme)
			for i, p := range places() {
				if img.Pix[4*i+3] > 2 {
					far = max(far, float64(p.dist)-core)
				}
			}
		}
		return far
	}
	quiet, usual, loud := reach(0), reach(.4), reach(1)
	if quiet < 6 || usual < quiet*1.5 || loud > usual*1.5 || loud > 80 {
		t.Error("light of", quiet, usual, loud, "pixels")
	}
	t.Log(quiet, usual, loud)
}
