package ui

import (
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// slowRect is what RoundRect must look like, without its shortcuts.
func slowRect(dst *image.RGBA, r image.Rectangle, rad float64, c color.NRGBA) {
	rad = math.Min(rad, float64(min(r.Dx(), r.Dy()))/2)
	cx, cy := float64(r.Min.X+r.Max.X)/2, float64(r.Min.Y+r.Max.Y)/2
	hw, hh := float64(r.Dx())/2-rad, float64(r.Dy())/2-rad
	in := r.Intersect(dst.Rect)
	for y := in.Min.Y; y < in.Max.Y; y++ {
		for x := in.Min.X; x < in.Max.X; x++ {
			dx := math.Max(math.Abs(float64(x)+.5-cx)-hw, 0)
			dy := math.Max(math.Abs(float64(y)+.5-cy)-hh, 0)
			cov := rad + .5 - math.Hypot(dx, dy)
			if rad == 0 {
				cov = 1
			}
			if cov > 0 {
				Blend(dst, x, y, c, math.Min(cov, 1))
			}
		}
	}
}

func TestRoundRect(t *testing.T) {
	for _, r := range []image.Rectangle{image.Rect(3, 4, 60, 40), image.Rect(-10, -10, 30, 90), image.Rect(20, 20, 23, 50), image.Rect(5, 5, 5, 9), image.Rect(70, 1, 90, 9)} {
		for _, rad := range []float64{0, 1.5, 6, 14, 100} {
			for _, a := range []uint8{255, 0x80, 3} {
				got, want := image.NewRGBA(image.Rect(0, 0, 80, 60)), image.NewRGBA(image.Rect(0, 0, 80, 60))
				for i := range got.Pix {
					got.Pix[i] = uint8(i / 80)
				}
				copy(want.Pix, got.Pix)
				c := color.NRGBA{R: 200, G: 100, B: 7, A: a}
				RoundRect(got, r, rad, c)
				slowRect(want, r, rad, c)
				for i := range got.Pix {
					if d := int(got.Pix[i]) - int(want.Pix[i]); d < -1 || d > 1 {
						t.Fatalf("%v rad %v alpha %d: byte %d is %d, want %d", r, rad, a, i, got.Pix[i], want.Pix[i])
					}
				}
			}
		}
	}
}

func BenchmarkText(b *testing.B) {
	fs := OpenFonts("", false)
	fs.Cache = true
	img := image.NewRGBA(image.Rect(0, 0, 800, 40))
	for b.Loop() {
		fs.Left(img, "a file with a longer name, 2026.jpeg", 10, 20, 15, color.White)
	}
}

func BenchmarkFill(b *testing.B) {
	img := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	for b.Loop() {
		RoundRect(img, img.Rect, 0, color.NRGBA{R: 1, G: 2, B: 3, A: 255})
	}
}

func TestBoldOf(t *testing.T) {
	d := t.TempDir()
	for _, n := range []string{"A-Regular.ttf", "A-Bold.ttf", "B.ttf", "B-Bold.ttf", "C-Roman.otf", "C-Bold.otf", "D.ttf"} {
		if err := os.WriteFile(filepath.Join(d, n), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for in, want := range map[string]string{"A-Regular.ttf": "A-Bold.ttf", "B.ttf": "B-Bold.ttf", "C-Roman.otf": "C-Bold.otf", "D.ttf": "D.ttf"} {
		if got := boldOf(filepath.Join(d, in)); got != filepath.Join(d, want) {
			t.Errorf("%s gave %s", in, got)
		}
	}
}

func TestPrintable(t *testing.T) {
	if got := Printable("a\x1b\xffb"); got != "a??b" {
		t.Errorf("printable = %q", got)
	}
}
