package view

import (
	"image"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/unra73d/x11-aura-go/internal/pic"
)

func TestPictures(t *testing.T) {
	d := t.TempDir()
	for _, n := range []string{"b10.png", "b9.JPG", "a.txt", ".hidden.png", "odd"} {
		os.WriteFile(filepath.Join(d, n), nil, 0o600)
	}
	var got []string
	for _, p := range pictures(d, filepath.Join(d, "odd")) {
		got = append(got, filepath.Base(p))
	}
	if want := []string{"b9.JPG", "b10.png", "odd"}; !slices.Equal(got, want) {
		t.Fatal(got)
	}
}

// The point under the pointer must stay there when the size changes.
func TestZoom(t *testing.T) {
	w := &window{size: image.Pt(1000, 800), fit: true, pic: &pic.Picture{Size: image.Pt(4000, 3000)}}
	w.zoomTo(.5, w.center())
	p := image.Pt(620, 300)
	at := func() (float64, float64) {
		r := w.place()
		return float64(p.X-r.Min.X) / w.zoom, float64(p.Y-r.Min.Y) / w.zoom
	}
	x, y := at()
	for range 5 {
		w.zoomTo(w.zoom*1.2, p)
	}
	if nx, ny := at(); nx-x > 3 || x-nx > 3 || ny-y > 3 || y-ny > 3 {
		t.Fatal(x, y, nx, ny)
	}
	w.mid = [2]float64{-1e6, 1e6} // it cannot be pushed out of the stage
	if r, s := w.place(), w.stage(); !s.In(r) {
		t.Fatal(r, s)
	}
}
