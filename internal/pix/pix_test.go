package pix

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"math/rand/v2"
	"testing"

	"golang.org/x/image/draw"
)

func random(r *rand.Rand, b image.Rectangle) *image.RGBA {
	img := image.NewRGBA(b)
	for i := 0; i < len(img.Pix); i += 4 {
		a := []int{0, 255, r.IntN(256)}[r.IntN(3)]
		for k := range 3 {
			img.Pix[i+k] = uint8(r.IntN(a + 1))
		}
		img.Pix[i+3] = uint8(a)
	}
	return img
}

func same(t *testing.T, name string, got, want *image.RGBA) {
	t.Helper()
	if !bytes.Equal(got.Pix, want.Pix) {
		for i := range got.Pix {
			if got.Pix[i] != want.Pix[i] {
				t.Fatalf("%s: byte %d of %v is %d, want %d", name, i, got.Rect, got.Pix[i], want.Pix[i])
			}
		}
	}
}

// near allows the difference that scaling may have. What is behind a clear picture adds one more.
func near(t *testing.T, name string, got, want *image.RGBA) {
	t.Helper()
	for i := range got.Pix {
		if d := int(got.Pix[i]) - int(want.Pix[i]); d < -2 || d > 2 {
			t.Fatalf("%s: byte %d of %v is %d, want %d", name, i, got.Rect, got.Pix[i], want.Pix[i])
		}
	}
}

func clone(img *image.RGBA) *image.RGBA {
	return &image.RGBA{Pix: bytes.Clone(img.Pix), Stride: img.Stride, Rect: img.Rect}
}

// Every colour behind every colour that is possible with its alpha.
func TestOverAll(t *testing.T) {
	src, dst := image.NewRGBA(image.Rect(0, 0, 256, 1)), image.NewRGBA(image.Rect(0, 0, 256, 1))
	for a := range 256 {
		for s := range a + 1 {
			for d := range 256 {
				copy(src.Pix[4*d:], []uint8{uint8(s), uint8(a - s), uint8(s / 2), uint8(a)})
				copy(dst.Pix[4*d:], []uint8{uint8(d), uint8(d), uint8(255 - d), uint8(d)})
			}
			want := clone(dst)
			draw.Draw(want, want.Rect, src, image.Point{}, draw.Over)
			Draw(dst, dst.Rect, src, image.Point{})
			same(t, fmt.Sprint("alpha ", a, " colour ", s), dst, want)
		}
	}
}

func TestInkAll(t *testing.T) {
	mask, dst := image.NewAlpha(image.Rect(0, 0, 256, 1)), image.NewRGBA(image.Rect(0, 0, 256, 1))
	for a := range 256 {
		for c := range 256 {
			for d := range 256 {
				mask.Pix[d] = uint8(a)
				copy(dst.Pix[4*d:], []uint8{uint8(d), uint8(d), uint8(255 - d), uint8(d)})
			}
			ink := color.NRGBA{uint8(c), uint8(255 - c), uint8(c / 2), 255}
			want := clone(dst)
			draw.DrawMask(want, want.Rect, image.NewUniform(ink), image.Point{}, mask, image.Point{}, draw.Over)
			Ink(dst, image.Point{}, mask, ink)
			same(t, fmt.Sprint("mask ", a, " colour ", c), dst, want)
		}
	}
}

func TestFillAll(t *testing.T) {
	row := make([]uint8, 4*259)
	for a := range 256 {
		for c := range 256 {
			for i := range row {
				row[i] = uint8(i / 4)
			}
			in := color.NRGBA{uint8(c), uint8(255 - c), uint8(c / 2), uint8(a)}
			Fill(row, in)
			for i, v := range row {
				w := []uint8{in.R, in.G, in.B, 255}[i%4]
				if want := uint8((int(w)*a + 127 + i/4%256*(255-a)) / 255); v != want {
					t.Fatalf("%v over %d gave %d, want %d", in, i/4%256, v, want)
				}
			}
		}
	}
}

// Widths of all kinds, places partly outside, and parts of larger pictures.
func TestPlaces(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 3000 {
		dst := random(r, image.Rect(-3, 2, -3+1+r.IntN(70), 2+1+r.IntN(5)))
		src := random(r, image.Rect(5, -4, 5+1+r.IntN(70), -4+1+r.IntN(5)))
		at := image.Rect(0, 0, 1+r.IntN(70), 1+r.IntN(5)).Add(image.Pt(r.IntN(30)-15, r.IntN(6)-2))
		sp := src.Rect.Min.Add(image.Pt(r.IntN(9)-4, r.IntN(5)-2))
		want := clone(dst)
		draw.Draw(want, at, src, sp, draw.Over)
		Draw(dst, at, src, sp)
		same(t, "over", dst, want)

		mask := image.NewAlpha(image.Rect(2, 3, 2+1+r.IntN(40), 3+1+r.IntN(5)))
		for i := range mask.Pix {
			mask.Pix[i] = []uint8{0, 255, uint8(r.IntN(256))}[r.IntN(3)]
		}
		ink := color.NRGBA{uint8(r.IntN(256)), uint8(r.IntN(256)), uint8(r.IntN(256)), []uint8{255, 255, 90}[r.IntN(3)]}
		draw.DrawMask(want, mask.Rect.Sub(mask.Rect.Min).Add(at.Min), image.NewUniform(ink), image.Point{}, mask, mask.Rect.Min, draw.Over)
		Ink(dst, at.Min, mask, ink)
		same(t, "ink", dst, want)
	}
}

func TestSwapAndHalf(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	for w := range 70 {
		a, b := random(r, image.Rect(0, 0, 2*w, 1)).Pix, random(r, image.Rect(0, 0, 2*w, 1)).Pix
		got := make([]uint8, len(a))
		Swap(got, a)
		for i := range got {
			if want := a[i-i%4+[]int{2, 1, 0, 3}[i%4]]; got[i] != want {
				t.Fatal("swap", w, i, got[i], want)
			}
		}
		small := make([]uint8, 4*w)
		Half(small, a, b)
		for i := range small {
			j := i/4*8 + i%4
			if want := uint8((int(a[j]) + int(a[j+4]) + int(b[j]) + int(b[j+4]) + 2) / 4); small[i] != want {
				t.Fatal("half", w, i, small[i], want)
			}
		}
	}
}

func noisy(r *rand.Rand, b image.Rectangle, ratio image.YCbCrSubsampleRatio) *image.YCbCr {
	img := image.NewYCbCr(b, ratio)
	for _, p := range [][]uint8{img.Y, img.Cb, img.Cr} {
		for i := range p {
			p[i] = uint8(r.IntN(256))
		}
	}
	return img
}

func TestScale(t *testing.T) {
	r := rand.New(rand.NewPCG(5, 6))
	for i := range 1500 {
		b := image.Rect(4, 2, 4+1+r.IntN(40), 2+1+r.IntN(40))
		pic := random(r, b)
		if i%3 == 0 {
			for k := 3; k < len(pic.Pix); k += 4 {
				pic.Pix[k] = 255
			}
		}
		var src image.Image = pic
		if i%4 == 0 {
			src = noisy(r, b, []image.YCbCrSubsampleRatio{image.YCbCrSubsampleRatio444, image.YCbCrSubsampleRatio420}[r.IntN(2)])
		}
		if i%7 == 0 {
			src = &image.NRGBA{Pix: pic.Pix, Stride: pic.Stride, Rect: pic.Rect}
		}
		sr := b
		if i%2 == 0 {
			sr = image.Rect(b.Min.X+r.IntN(b.Dx()), b.Min.Y+r.IntN(b.Dy()), b.Max.X, b.Max.Y)
		}
		at := image.Rect(0, 0, 1+r.IntN(60), 1+r.IntN(60)).Add(image.Pt(r.IntN(20)-10, r.IntN(20)-10))
		dst, over := random(r, image.Rect(-5, -5, 40, 45)), i%5 != 0
		want := clone(dst)
		name := fmt.Sprintf("%T %v to %v over %v", src, sr, at, over)
		draw.ApproxBiLinear.Scale(want, at, src, sr, op(over), nil)
		Scale(dst, at, src, sr, over)
		near(t, "scale "+name, dst, want)
		copy(dst.Pix, want.Pix)
		draw.CatmullRom.Scale(want, at, src, sr, op(over), nil)
		Smooth(dst, at, src, sr, over)
		near(t, "smooth "+name, dst, want)
	}
}

func TestPhoto(t *testing.T) {
	r := rand.New(rand.NewPCG(7, 8))
	for _, ratio := range []image.YCbCrSubsampleRatio{image.YCbCrSubsampleRatio444, image.YCbCrSubsampleRatio422, image.YCbCrSubsampleRatio420,
		image.YCbCrSubsampleRatio440, image.YCbCrSubsampleRatio411, image.YCbCrSubsampleRatio410} {
		for range 100 {
			src := noisy(r, image.Rect(0, 0, 1+r.IntN(90), 1+r.IntN(9)), ratio)
			x, y := r.IntN(src.Rect.Dx()), r.IntN(src.Rect.Dy())
			got := random(r, image.Rect(-1, 2, 1+r.IntN(90), 3+r.IntN(9)))
			want := clone(got)
			Photo(got, src, image.Pt(x, y))
			draw.Draw(want, want.Rect, src, image.Pt(x, y), draw.Src)
			same(t, fmt.Sprint(ratio, x, y), got, want)
		}
	}
}

func TestLight(t *testing.T) {
	r := rand.New(rand.NewPCG(9, 10))
	for w := range 60 {
		img := random(r, image.Rect(0, 0, w, 1))
		light := make([][4]float32, w)
		want := clone(img)
		for i := range light {
			if a := r.Float32() * 330; r.IntN(3) > 0 {
				light[i] = [4]float32{a * r.Float32(), a * r.Float32(), a * r.Float32(), a}
			}
			keep := 1 - min(light[i][3], 255)/255
			for k := range 4 {
				want.Pix[4*i+k] = uint8(min(255, float32(float32(img.Pix[4*i+k])*keep)+light[i][k]+.5))
			}
		}
		Light(img.Pix, light)
		same(t, "light", img, want)

		share := make([]float32, w)
		for i, c := range light {
			share[i] = r.Float32()
			for k := range c {
				want.Pix[4*i+k] = uint8(min(255, float32(c[k]*share[i])+float32(float32(.3)*c[3])))
			}
		}
		Shine(img.Pix, light, share, .3)
		same(t, "shine", img, want)
	}
}

// Each benchmark has the usual way first, for comparison.
func compare(b *testing.B, plain, ours func()) {
	b.Run("draw", func(b *testing.B) {
		for b.Loop() {
			plain()
		}
	})
	b.Run("pix", func(b *testing.B) {
		for b.Loop() {
			ours()
		}
	})
}

func BenchmarkOver(b *testing.B) {
	r := rand.New(rand.NewPCG(1, 1))
	dst, src := random(r, image.Rect(0, 0, 1920, 1080)), random(r, image.Rect(0, 0, 1920, 1080))
	compare(b, func() { draw.Draw(dst, dst.Rect, src, image.Point{}, draw.Over) }, func() { Draw(dst, dst.Rect, src, image.Point{}) })
}

func BenchmarkInk(b *testing.B) {
	r := rand.New(rand.NewPCG(1, 1))
	dst, mask := random(r, image.Rect(0, 0, 40, 40)), image.NewAlpha(image.Rect(0, 0, 9, 12)) // a letter
	for i := range mask.Pix {
		mask.Pix[i] = uint8(r.IntN(256))
	}
	c := image.NewUniform(color.White)
	compare(b, func() { draw.DrawMask(dst, mask.Rect, c, image.Point{}, mask, image.Point{}, draw.Over) }, func() { Ink(dst, image.Point{}, mask, color.White) })
}

func BenchmarkScale(b *testing.B) {
	r := rand.New(rand.NewPCG(1, 1))
	dst, src := image.NewRGBA(image.Rect(0, 0, 1920, 1080)), random(r, image.Rect(0, 0, 2600, 1500))
	compare(b, func() { draw.ApproxBiLinear.Scale(dst, dst.Rect, src, src.Rect, draw.Over, nil) }, func() { Scale(dst, dst.Rect, src, src.Rect, true) })
}

func BenchmarkSmooth(b *testing.B) {
	r := rand.New(rand.NewPCG(1, 1))
	dst, src := image.NewRGBA(image.Rect(0, 0, 1920, 1080)), noisy(r, image.Rect(0, 0, 3840, 2160), image.YCbCrSubsampleRatio420)
	compare(b, func() { draw.CatmullRom.Scale(dst, dst.Rect, src, src.Rect, draw.Src, nil) }, func() { Smooth(dst, dst.Rect, src, src.Rect, false) })
}

func BenchmarkSmoothIcon(b *testing.B) {
	r := rand.New(rand.NewPCG(1, 1))
	dst, src := image.NewRGBA(image.Rect(0, 0, 48, 48)), random(r, image.Rect(0, 0, 256, 256))
	compare(b, func() { draw.CatmullRom.Scale(dst, dst.Rect, src, src.Rect, draw.Src, nil) }, func() { Smooth(dst, dst.Rect, src, src.Rect, false) })
}

func BenchmarkSwap(b *testing.B) {
	src := make([]uint8, 4*1920*1080)
	dst := make([]uint8, len(src))
	compare(b, func() {
		for i := 0; i < len(src); i += 4 {
			dst[i], dst[i+1], dst[i+2], dst[i+3] = src[i+2], src[i+1], src[i], src[i+3]
		}
	}, func() { Swap(dst, src) })
}

func BenchmarkHalf(b *testing.B) {
	src := make([]uint8, 4*3840*2)
	dst := make([]uint8, 4*1920)
	for b.Loop() {
		Half(dst, src[:4*3840], src[4*3840:])
	}
}
