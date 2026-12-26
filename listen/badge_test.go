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
		a.draw(img, c.look, conf.DefaultTheme())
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
	if sums[1] < sums[0]*3/2 {
		t.Error("a loud voice must shine more", sums)
	}
	if p := os.Getenv("PICTURE"); p != "" {
		f, _ := os.Create(p)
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
