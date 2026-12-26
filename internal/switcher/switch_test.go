package switcher

import (
	"image"
	"slices"
	"testing"

	"github.com/jezek/xgb/xproto"
)

func TestOrder(t *testing.T) {
	type l = []xproto.Window
	r := first(first(l{1, 2, 3}, 3), 9)
	if !slices.Equal(r, l{9, 3, 1, 2}) {
		t.Error(r)
	}
	if got := inOrder(l{1, 2, 3, 4, 5}, r); !slices.Equal(got, l{3, 1, 2, 4, 5}) {
		t.Error(got)
	}
}

func TestGrid(t *testing.T) {
	for _, c := range []struct{ n, cols, rows int }{{1, 1, 1}, {5, 5, 1}, {11, 11, 1}, {12, 11, 2}, {200, 11, 7}} {
		if cols, rows := grid(c.n, image.Pt(1920, 1080)); cols != c.cols || rows != c.rows {
			t.Errorf("%d windows: %d x %d, want %d x %d", c.n, cols, rows, c.cols, c.rows)
		}
	}
}

func TestMove(t *testing.T) {
	s := &switcher{list: make([]*entry, 30), cols: 5, rows: 3}
	s.move(-1)
	if s.at != 29 || s.top != 3 {
		t.Errorf("back from the first one: %d, top %d", s.at, s.top)
	}
	s.move(1)
	if s.at != 0 || s.top != 0 {
		t.Errorf("on from the last one: %d, top %d", s.at, s.top)
	}
}

func TestLabel(t *testing.T) {
	s := &switcher{list: []*entry{{name: "Files", title: "Music"}, {name: "Files"}, {name: "Firefox", title: "News"}}}
	for i, want := range []string{"Music", "Files", "Firefox"} {
		if got := s.label(s.list[i]); got != want {
			t.Errorf("%d: %q, want %q", i, got, want)
		}
	}
}
