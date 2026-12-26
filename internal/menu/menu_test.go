package menu

import (
	"image"
	"testing"

	"github.com/jezek/xgb/xproto"
)

func TestPlaced(t *testing.T) {
	s := image.Rect(100, 0, 1100, 800)
	for _, c := range []struct{ at, want image.Point }{
		{image.Pt(300, 200), image.Pt(300, 200)},
		{image.Pt(1090, 200), image.Pt(890, 200)},
		{image.Pt(300, 790), image.Pt(300, 490)},
		{image.Pt(100, 0), image.Pt(100, 0)},
		{image.Pt(1099, 799), image.Pt(899, 499)},
	} {
		got := placed(c.at, 200, 300, s)
		if got.Min != c.want || got.Dx() != 200 || got.Dy() != 300 || !got.In(s) {
			t.Errorf("at %v: %v, want %v", c.at, got, c.want)
		}
	}
}

func TestStep(t *testing.T) {
	run := func(xproto.Timestamp) error { return nil }
	m := &menu{hover: -1, list: []entry{{label: "a", run: run}, {}, {label: "b", run: run}}}
	for _, want := range []int{0, 2, 0} {
		if m.hover = m.step(1); m.hover != want {
			t.Fatalf("down gave %d, want %d", m.hover, want)
		}
	}
	m.hover = -1
	if got := m.step(-1); got != 2 {
		t.Errorf("up from nothing gave %d", got)
	}
}
