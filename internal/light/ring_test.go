package light

import (
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"testing"
)

func ring() *Ring {
	return &Ring{Size: image.Pt(400, 200), Out: 50, In: [4]int{20, 0, 20, 60}, Colors: Spectrum}
}

func TestRing(t *testing.T) {
	l := ring()
	many := map[uint32]bool{}
	for f := range 200 {
		l.Set(float64(f)/3, 1, 1)
		img := image.NewRGBA(image.Rect(0, 0, 520, 320))
		l.Draw(img, image.Pt(60, 60))
		at := func(x, y int) color.RGBA { return img.RGBAAt(x+60, y+60) }
		if at(-51, 100).A != 0 || at(200, -51).A != 0 || at(-45, -45).A != 0 || at(200, 100).A != 0 || at(390, 100).A != 0 {
			t.Fatal("the light goes too far")
		}
		for x := 0; x < 400; x += 10 {
			if at(x, -30).A > at(x, -3).A {
				t.Fatal("it must fade away from the edge")
			}
			c := at(x, -1)
			if c.R > c.A || c.G > c.A || c.B > c.A {
				t.Fatal("not premultiplied")
			}
			if m := max(c.R, c.G, c.B); m > 60 {
				many[uint32(c.R)*7/uint32(m)<<8|uint32(c.G)*7/uint32(m)<<4|uint32(c.B)*7/uint32(m)] = true
			}
		}
	}
	if len(many) < 20 {
		t.Error("only", len(many), "colours")
	}
	l.Set(1, 0, 1)
	img := image.NewRGBA(image.Rect(0, 0, 100, 100))
	l.Draw(img, image.Pt(50, 50))
	for _, b := range img.Pix {
		if b != 0 {
			t.Fatal("light at the level 0")
		}
	}
}

// A picture that is drawn in parts must have no seams.
func TestParts(t *testing.T) {
	for _, rays := range []bool{false, true} {
		testParts(t, rays)
	}
}

func testParts(t *testing.T, rays bool) {
	l := ring()
	l.Rays = rays
	l.Set(5, 1, .8)
	whole := image.NewRGBA(image.Rect(0, 0, 520, 320))
	l.Draw(whole, image.Pt(60, 60))
	for _, r := range []image.Rectangle{image.Rect(0, 0, 520, 90), image.Rect(300, 90, 520, 320)} {
		part := image.NewRGBA(r)
		l.Draw(part, image.Pt(60, 60))
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				if part.RGBAAt(x, y) != whole.RGBAAt(x, y) {
					t.Fatal("a seam at", x, y)
				}
			}
		}
	}
}

// Around a round corner the colours must follow each other without a step.
func TestCorners(t *testing.T) {
	l := &Ring{Size: image.Pt(300, 100), Round: 12, Out: 50, Colors: Spectrum}
	img := image.NewRGBA(image.Rect(0, 0, 420, 220))
	l.Set(4, 1, 1)
	l.Draw(img, image.Pt(60, 60))
	for y := range 219 {
		for x := range 419 {
			in := image.Pt(x, y).In(image.Rect(50, 50, 370, 170))
			for _, b := range []color.RGBA{img.RGBAAt(x+1, y), img.RGBAAt(x, y+1)} {
				a := img.RGBAAt(x, y)
				if d := math.Abs(float64(a.R)-float64(b.R)) + math.Abs(float64(a.G)-float64(b.G)) + math.Abs(float64(a.B)-float64(b.B)); !in && d > 40 {
					t.Fatalf("a step of %v at %d, %d", d, x, y)
				}
			}
		}
	}
}

func TestShades(t *testing.T) {
	for _, c := range Shades(color.NRGBA{R: 255, G: 255, B: 255, A: 255}) {
		if math.Abs(c[0]-c[1]) > .01 || math.Abs(c[1]-c[2]) > .01 {
			t.Error("white has a hue:", c)
		}
	}
	for _, c := range Shades(color.NRGBA{R: 255, A: 255}) {
		if c[0] < c[1] || c[0] < c[2] {
			t.Error("red has become another colour:", c)
		}
	}
}

// With PICTURE=file this draws rings on a dark ground, to look at.
func TestPicture(t *testing.T) {
	name := os.Getenv("PICTURE")
	if name == "" {
		t.Skip()
	}
	drawSamples(t, name+"-cloud.png", false)
	drawSamples(t, name+"-rays.png", true)
}

func drawSamples(t *testing.T, name string, rays bool) {
	img := image.NewRGBA(image.Rect(0, 0, 1100, 760))
	draw.Draw(img, img.Rect, image.NewUniform(color.RGBA{18, 18, 22, 255}), image.Point{}, draw.Src)
	for i, r := range []image.Rectangle{image.Rect(80, 70, 440, 134), image.Rect(80, 270, 440, 370), image.Rect(80, 520, 440, 620), image.Rect(580, 80, 1020, 680)} {
		l := &Ring{Size: r.Size(), Out: 60, Colors: Spectrum, In: [4]int{24, 24, 24, 24}}
		if i < 3 {
			l.Round, l.In = 12, [4]int{}
		}
		if i == 2 {
			l.Colors = Shades(color.NRGBA{R: 255, G: 130, A: 255})
		}
		l.Rays = rays
		l.Set(float64(3+i*4), 1, .8)
		l.Draw(img, r.Min)
		if i < 3 { // the card is over the light
			draw.Draw(img, r.Inset(2), image.NewUniform(color.RGBA{24, 26, 32, 255}), image.Point{}, draw.Src)
		}
	}
	f, err := os.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	png.Encode(f, img)
}

func BenchmarkFullScreen(b *testing.B) { benchmark(b, false) }
func BenchmarkRays(b *testing.B)       { benchmark(b, true) }

func benchmark(b *testing.B, rays bool) {
	l := &Ring{Rays: rays, Size: image.Pt(1920, 1080), Out: 60, In: [4]int{60, 60, 60, 60}, Colors: Spectrum}
	img := [2]*image.RGBA{image.NewRGBA(image.Rect(0, 0, 1920, 60)), image.NewRGBA(image.Rect(0, 60, 60, 1020))}
	for b.Loop() {
		l.Set(1, 1, 1)
		for range 2 {
			l.Draw(img[0], image.Point{})
			l.Draw(img[1], image.Point{})
		}
	}
}

// Rays stay in their place, are never brighter than their alpha, and end where the cloud would.
func TestRays(t *testing.T) {
	l := ring()
	l.Rays = true
	peak := func(at float64) (best int) {
		l.Set(at, 1, 1)
		for i, b := range l.beams {
			if b.Bright > l.beams[best].Bright {
				best = i
			}
			if b.Long <= 0 || b.Long > 1 {
				t.Fatal("a ray of the length", b.Long)
			}
		}
		return best
	}
	if a, b := peak(3), peak(3.05); a-b > 6 || b-a > 6 {
		t.Error("the brightest ray has jumped from", a, "to", b)
	}
	img := image.NewRGBA(image.Rect(0, 0, 520, 320))
	l.Draw(img, image.Pt(60, 60))
	for y := range 320 {
		for x := range 520 {
			c := img.RGBAAt(x, y)
			if max(c.R, c.G, c.B) > c.A {
				t.Fatal("not premultiplied")
			}
			if c.A > 0 && !image.Pt(x, y).In(image.Rect(10, 10, 510, 310)) {
				t.Fatal("light too far away")
			}
		}
	}
	small := &Ring{Size: image.Pt(3, 2), Round: 12, Out: 20, Rays: true, Colors: Spectrum, In: [4]int{9, 9, 9, 9}}
	small.Set(1, 1, 1)
	small.Draw(image.NewRGBA(image.Rect(0, 0, 50, 50)), image.Pt(20, 20))
}

func BenchmarkCircle(b *testing.B) {
	for _, rays := range []bool{false, true} {
		b.Run(map[bool]string{false: "cloud", true: "rays"}[rays], func(b *testing.B) {
			c := &Circle{Radius: 220, Out: 60, Colors: Spectrum, Rays: rays}
			img := image.NewRGBA(image.Rect(0, 0, 600, 600))
			var weight [256]float32
			for i := range weight {
				weight[i] = .8
			}
			for b.Loop() {
				c.Set(1, 1, 1)
				c.Draw(img, image.Pt(300, 300), &weight)
			}
		})
	}
}

func BenchmarkCard(b *testing.B) {
	for _, rays := range []bool{false, true} {
		b.Run(map[bool]string{false: "cloud", true: "rays"}[rays], func(b *testing.B) {
			l := &Ring{Rays: rays, Size: image.Pt(400, 110), Out: 50, Round: 12, Colors: Spectrum}
			img := image.NewRGBA(image.Rect(0, 0, 500, 210))
			for b.Loop() {
				l.Set(1, 1, 1)
				l.Draw(img, image.Pt(50, 50))
			}
		})
	}
}

// The fast code gives the same light as the plain one.
func TestFast(t *testing.T) {
	if !fast {
		t.Skip("only the plain code runs here")
	}
	near := func(name string, a, b []float32) {
		t.Helper()
		for i := range a {
			if d := math.Abs(float64(a[i] - b[i])); d > .01+1e-5*math.Abs(float64(b[i])) {
				t.Fatalf("%s: number %d is %v, want %v", name, i, a[i], b[i])
			}
		}
	}
	l := ring()
	l.Rays = true
	l.Set(3, 1, 1)
	for wide := range 40 {
		one, two := make([]cell, wide), make([]cell, wide)
		l.spanFast(one, 700, -1, 3, 0, 50)
		l.spanPlain(two, 700, -1, 3, 0, 50)
		l.spanFast(one, 90, 0, 0, 1, 20)
		l.spanPlain(two, 90, 0, 0, 1, 20)
		for _, a := range []aim{{200, 100, 180, 100, -130, .3, 1.16}, {200, 100, 180, 100, 60, -.4, 1.16}, {30, 200, 30, 54, 230, .55, 1.4}} {
			pos, dist, pos2, dist2 := make([]float32, wide+8), make([]float32, wide+8), make([]float32, wide+8), make([]float32, wide+8)
			from := -45 + 11*wide
			a.pointsFast(pos, dist, from, from+wide)
			a.points(pos2, dist2, from, from+wide)
			near("place", pos[:wide], pos2[:wide])
			near("distance", dist[:wide], dist2[:wide])
			l.raysFast(one, pos[:wide], dist[:wide], 50)
			l.raysPlain(two, pos[:wide], dist[:wide], 50)
		}
		for i := range one {
			near("light", one[i][:], two[i][:])
		}
	}
}
