package ui

import (
	"image"
	"runtime"
	"strings"
	"testing"
)

func drawText(t *testing.T, s string) *image.RGBA {
	t.Helper()
	img, err := DrawSVG(strings.NewReader(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10">`+s+`</svg>`), 100)
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func TestSVG(t *testing.T) {
	type p struct{ x, y int }
	for _, c := range []struct {
		svg    string
		on     []p
		off    []p
		colour [3]uint8
	}{
		{`<rect x="2" y="2" width="4" height="4" fill="#f00"/>`, []p{{30, 30}, {21, 21}, {58, 58}}, []p{{10, 10}, {62, 30}}, [3]uint8{255, 0, 0}},
		{`<circle cx="5" cy="5" r="3" style="fill:blue"/>`, []p{{50, 50}, {25, 50}}, []p{{25, 25}, {10, 50}}, [3]uint8{0, 0, 255}},
		{`<path d="M1 1h8v8H1zM3 3v4h4V3z"/>`, []p{{20, 20}, {80, 50}}, []p{{50, 50}}, [3]uint8{}},
		{`<path fill-rule="evenodd" d="M1 1h8v8H1zM3 3h4v4H3z"/>`, []p{{20, 20}}, []p{{50, 50}}, [3]uint8{}},
		{`<path d="M1 1h8v8H1zM3 3h4v4H3z"/>`, []p{{20, 20}, {50, 50}}, nil, [3]uint8{}},
		{`<path d="M2,5a3,3 0 1,1 6,0a3,3 0 1,1-6,0"/>`, []p{{50, 50}, {50, 25}, {50, 75}}, []p{{25, 25}}, [3]uint8{}},
		{`<path d="M2 5a3 3 0 116 0a3 3 0 11-6 0"/>`, []p{{50, 25}, {50, 75}}, []p{{25, 25}}, [3]uint8{}},
		{`<path d="M1 5H9" stroke="lime" stroke-width="2"/>`, []p{{50, 45}, {50, 55}}, []p{{50, 35}, {5, 50}}, [3]uint8{0, 255, 0}},
		{`<g transform="translate(5 5) rotate(90)"><rect width="4" height="1"/></g>`, []p{{45, 70}}, []p{{70, 55}}, [3]uint8{}},
		{`<defs><rect id="a" width="2" height="2"/></defs><use href="#a" x="6" y="6"/>`, []p{{70, 70}}, []p{{10, 10}}, [3]uint8{}},
		{`<style>.x{fill:#0f0}</style><rect class="y x" width="5" height="5"/>`, []p{{20, 20}}, []p{{70, 70}}, [3]uint8{0, 255, 0}},
		{`<clipPath id="c"><rect width="5" height="10"/></clipPath><rect clip-path="url(#c)" width="10" height="10"/>`, []p{{20, 50}}, []p{{70, 50}}, [3]uint8{}},
		{`<rect width="5" height="5" display="none"/><rect x="5" width="5" height="5" fill="none"/>`, nil, []p{{20, 20}, {70, 20}}, [3]uint8{}},
	} {
		img := drawText(t, c.svg)
		for _, q := range c.on {
			if v := img.RGBAAt(q.x, q.y); v.A < 250 || [3]uint8{v.R, v.G, v.B} != c.colour {
				t.Errorf("%s: %v is %v", c.svg, q, v)
			}
		}
		for _, q := range c.off {
			if v := img.RGBAAt(q.x, q.y); v.A > 5 {
				t.Errorf("%s: %v is %v, want nothing", c.svg, q, v)
			}
		}
	}
	img := drawText(t, `<linearGradient id="g"><stop offset="0" stop-color="#000"/><stop offset="100%" stop-color="#fff"/></linearGradient><rect width="10" height="10" fill="url(#g)"/>`)
	if a, b, c := img.RGBAAt(5, 50).R, img.RGBAAt(50, 50).R, img.RGBAAt(95, 50).R; a > 20 || b < 120 || b > 135 || c < 235 {
		t.Error("the gradient is", a, b, c)
	}
}

func FuzzSVG(f *testing.F) {
	f.Add(`<g id="a" transform="scale(2"><use href="#a"/><path d="M0 0a1 1 0 0 0 1e99 1C1 2"/></g>`)
	f.Add(`<radialGradient id="r" href="#r" r="0"/><circle r="5" fill="url(#r)" stroke="red" stroke-width="1e9"/>`)
	f.Add(`<path d="mz M 1 1 L NaN 2 l 1e400 0 h" stroke="#000" stroke-linejoin="round"/>`)
	f.Fuzz(func(t *testing.T, s string) {
		DrawSVG(strings.NewReader(`<svg viewBox="0 0 10 10">`+s+`</svg>`), 16)
	})
}

// Nothing in a file may make us hold a huge amount of memory.
func TestSVGMemory(t *testing.T) {
	used := func(s string) uint64 {
		var a, b runtime.MemStats
		runtime.ReadMemStats(&a)
		DrawSVG(strings.NewReader(`<svg viewBox="0 0 10 10">`+s+`</svg>`), 64)
		runtime.ReadMemStats(&b)
		return b.TotalAlloc - a.TotalAlloc
	}
	// A long list of selectors for a long block.
	css := "<style>" + strings.Repeat("a,", 2000) + "a{" + strings.Repeat("k:v;", 2000) + "}</style>"
	if n := used(css); n > 20<<20 {
		t.Error("style", n)
	}
	deep := strings.Repeat(`<g opacity="0.9">`, 40) + `<rect width="1" height="1"/>` + strings.Repeat("</g>", 40)
	if n := used(deep); n > 24*64*64*4 {
		t.Error("layers", n)
	}
	l := parsePath("M0 0" + strings.Repeat("c999 0 0 999 0 0", 50000))
	if len(l) != 1 || len(l[0].pts) > maxPoints+100 {
		t.Error("points", len(l[0].pts))
	}
}
