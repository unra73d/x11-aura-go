package frame

import (
	"image"
	"testing"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

func TestRoom(t *testing.T) {
	e := [4]int{1, 1, 26, 1}
	if at, size := room(1200, e, 100); at != image.Pt(1, 1) || size != image.Pt(119, 24) {
		t.Error(at, size)
	}
	for _, s := range []struct{ width, text int }{{200, 180}, {60, 10}} { // the accent must not cover the name
		if _, size := room(s.width, e, s.text); size != (image.Point{}) {
			t.Error(s, size)
		}
	}
	if _, size := room(1200, [4]int{}, 0); size != (image.Point{}) {
		t.Error("a window without a frame got", size)
	}
}

func TestPicture(t *testing.T) {
	theme := conf.DefaultTheme()
	img, plain := picture(image.Pt(100, 24), theme, nil), Title(theme)
	far := func(x int) int {
		c := img.RGBAAt(x, 12)
		d := func(a, b uint8) int { return max(int(a)-int(b), int(b)-int(a)) }
		return d(c.R, plain.R) + d(c.G, plain.G) + d(c.B, plain.B)
	}
	if far(0) < 40 || far(50) >= far(0) || far(99) > 3 {
		t.Error(far(0), far(50), far(99))
	}
}
