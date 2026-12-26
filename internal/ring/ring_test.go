package ring

import (
	"image"
	"testing"

	"github.com/unra73d/x11-aura-go/internal/wheel"
)

func TestPages(t *testing.T) {
	list := func(n int) []*thing { return make([]*thing, n) }
	for _, c := range []struct {
		fixed, open int
		want        []int
	}{{0, 0, nil}, {8, 0, []int{8}}, {9, 0, []int{6, 3}}, {5, 2, []int{5, 2}}, {8, 1, []int{6, 2, 1}}, {0, 8, []int{8}}} {
		got := pages(list(c.fixed), list(c.open))
		if len(got) != len(c.want) {
			t.Fatalf("%d programs and %d windows make %d pages", c.fixed, c.open, len(got))
		}
		for i, p := range got {
			if len(p.things) != c.want[i] {
				t.Errorf("%d programs and %d windows: page %d has %d", c.fixed, c.open, i, len(p.things))
			}
		}
	}
}

func TestLook(t *testing.T) {
	r := &ring{pages: pages(make([]*thing, 5), make([]*thing, 2))}
	for _, c := range []struct {
		at         image.Point
		thing, hot int
	}{{image.Pt(3, 5), -1, -1}, {image.Pt(0, -900), 2, -1}, {image.Pt(100, 900), -1, wheel.On}, {image.Pt(-100, 900), -1, wheel.Back}} {
		r.last = c.at
		if at, hot := r.look(); at != c.thing || hot != c.hot {
			t.Errorf("%v: %d, %d", c.at, at, hot)
		}
	}
}
