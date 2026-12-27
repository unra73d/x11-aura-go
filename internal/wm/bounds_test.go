package wm

import (
	"image"
	"math"
	"testing"
)

func TestHugeSizes(t *testing.T) {
	const huge = math.MaxInt32
	fits := func(what string, p image.Point) {
		t.Helper()
		if p.X < 1 || p.Y < 1 || p.X > maxSide || p.Y > maxSide {
			t.Errorf("%s: %v", what, p)
		}
	}

	r := bounded(image.Rect(-huge, huge, 0, huge+huge))
	fits("asked for", r.Size())
	o := inset{1, 1, titleH + 1, 1}.outside(r).Inset(-gripWidth)
	if o.Min.X < math.MinInt16 || o.Min.Y < math.MinInt16 || r.Min.Y > math.MaxInt16 {
		t.Error("place:", r, o)
	}
	if o := (inset{1, 1, titleH + 1, 1}).outside(r); o.Dx() > math.MaxInt16 || o.Dy() > math.MaxInt16 {
		t.Error("frame:", o)
	}

	v := make([]uint32, 18)
	v[0] = hasLeast | hasBase | hasStep
	for _, i := range []int{5, 6, 9, 10, 15, 16} {
		v[i] = huge
	}
	s := readSizes(v)
	fits("least", s.least)
	fits("step", s.step)
	fits("base", s.base)
	fits("most", s.most)

	v = make([]uint32, 18)
	v[0] = hasAspect
	v[11], v[12], v[13], v[14] = huge, 1, huge, 1
	fits("wide", readSizes(v).fit(image.Pt(800, 600)))
	v[11], v[12], v[13], v[14] = 1, huge, 1, huge
	fits("thin", readSizes(v).fit(image.Pt(800, 600)))
}
