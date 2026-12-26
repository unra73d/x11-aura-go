package wm

import (
	"image"
	"testing"
)

func r(x, y, w, h int) image.Rectangle { return image.Rect(x, y, x+w, y+h) }

func TestZone(t *testing.T) {
	m := r(0, 0, 1920, 1080)
	for p, want := range map[image.Point]tile{{0, 500}: left, {1919, 500}: right, {900, 0}: whole, {0, 5}: topLeft,
		{1919, 1070}: bottomRight, {900, 500}: free, {900, 1079}: free} {
		if got := zone(p, m); got != want {
			t.Errorf("%v: %v, not %v", p, got, want)
		}
	}
	if left.in(m) != r(0, 0, 960, 1080) || bottomRight.in(m) != r(960, 540, 960, 540) {
		t.Error("wrong parts of the screen")
	}
}

func TestMagnet(t *testing.T) {
	screen := r(0, 0, 1000, 800)
	if got := magnet(r(7, 300, 200, 100), []image.Rectangle{screen}); got != r(0, 300, 200, 100) {
		t.Error(got)
	}
	if got := magnet(r(300, 300, 200, 100), []image.Rectangle{screen, r(504, 250, 200, 300)}); got != r(304, 300, 200, 100) {
		t.Error(got)
	}
	if got := magnet(r(300, 300, 200, 100), []image.Rectangle{screen}); got != r(300, 300, 200, 100) {
		t.Error(got)
	}
}

func TestRoom(t *testing.T) {
	a := r(0, 30, 1000, 770)
	if got := roomFor(image.Pt(400, 300), a, nil); got != image.Pt(300, 265) {
		t.Error("the first one is not in the middle: ", got)
	}
	one := r(300, 265, 400, 300)
	at := roomFor(image.Pt(250, 300), a, []image.Rectangle{one})
	if n := (image.Rectangle{Min: at, Max: at.Add(image.Pt(250, 300))}); n.Overlaps(one) || !n.In(a) {
		t.Error("it covers the first one: ", n)
	}
	if at := roomFor(image.Pt(900, 700), a, []image.Rectangle{r(50, 65, 900, 700)}); at == image.Pt(50, 65) {
		t.Error("it hides the first one")
	}
	if at := roomFor(image.Pt(5000, 5000), a, nil); at != a.Min {
		t.Error("a large one has to begin inside: ", at)
	}
}

func TestReachable(t *testing.T) {
	areas := []image.Rectangle{r(0, 0, 1000, 800), r(1000, 0, 1000, 800)}
	for from, want := range map[image.Rectangle]image.Rectangle{
		r(100, 100, 300, 200): r(100, 100, 300, 200), r(3000, 100, 300, 200): r(700, 100, 300, 200),
		r(1500, -50, 300, 200): r(1500, 0, 300, 200), r(1900, 100, 300, 200): r(1900, 100, 300, 200)} {
		if got := reachable(from, areas); got != want {
			t.Errorf("%v: %v, not %v", from, got, want)
		}
	}
}

func TestSizes(t *testing.T) {
	v := make([]uint32, 18)
	v[0] = hasLeast | hasStep | hasBase
	v[5], v[6], v[9], v[10], v[15], v[16] = 30, 40, 10, 20, 5, 5
	s := readSizes(v)
	if got := s.fit(image.Pt(99, 101)); got != image.Pt(95, 85) {
		t.Error(got)
	}
	if got := s.fit(image.Pt(1, 1)); got.X < 25 || got.Y < 25 {
		t.Error(got)
	}
	if readSizes(nil).fixed() || readSizes([]uint32{1, 2}).fixed() {
		t.Error("without wishes every size is right")
	}
	s = sizes{least: image.Pt(1, 1), most: image.Pt(9999, 9999), step: image.Pt(1, 1), thin: 2, wide: 2}
	if got := s.fit(image.Pt(400, 400)); got != image.Pt(400, 200) {
		t.Error(got)
	}
}

func TestStretch(t *testing.T) {
	s := readSizes(nil)
	if got := stretch(r(100, 100, 200, 200), image.Pt(-50, 30), image.Pt(-1, 0), s); got != r(50, 100, 250, 200) {
		t.Error(got)
	}
	s.least = image.Pt(150, 150)
	if got := stretch(r(100, 100, 200, 200), image.Pt(500, 500), image.Pt(-1, -1), s); got != r(150, 150, 150, 150) {
		t.Error("the other edges have to stay: ", got)
	}
}

func TestSettle(t *testing.T) {
	in := inset{1, 1, 29, 1}
	size := image.Pt(300, 200)
	if got := settle(image.Pt(0, 0), size, in, 1); in.outside(got).Min != (image.Point{}) {
		t.Error(got)
	}
	if got := settle(image.Pt(700, 500), size, in, 9); in.outside(got).Max != image.Pt(1000, 700) {
		t.Error("south-east: ", in.outside(got))
	}
	if got := settle(image.Pt(7, 7), size, in, 10); got.Min != image.Pt(7, 7) {
		t.Error("static: ", got)
	}
}

func TestStruts(t *testing.T) {
	screen := image.Pt(2000, 800)
	s, ok := readStrut([]uint32{0, 0, 0, 60, 0, 0, 0, 0, 0, 0, 0, 999}, nil, screen)
	if !ok {
		t.Fatal("no strut")
	}
	if got := without(r(0, 0, 1000, 800), []strut{s}, screen); got != r(0, 0, 1000, 740) {
		t.Error(got)
	}
	if got := without(r(1000, 0, 1000, 800), []strut{s}, screen); got != r(1000, 0, 1000, 800) {
		t.Error("the other monitor has no dock: ", got)
	}
	if _, ok := readStrut(nil, nil, screen); ok {
		t.Error("a strut from nothing")
	}
}

func TestZoneOf(t *testing.T) {
	w := r(100, 100, 400, 300)
	for p, want := range map[image.Point]image.Point{{98, 250}: {X: -1}, {502, 250}: {X: 1}, {300, 402}: {Y: 1}, {98, 98}: {X: -1, Y: -1},
		{495, 402}: {X: 1, Y: 1}} {
		if got := zoneOf(p, w); got != want {
			t.Errorf("%v: %v, not %v", p, got, want)
		}
	}
}

func TestConfig(t *testing.T) {
	c := newConfig(theme())
	for _, l := range [][2]string{{"desktops", "4"}, {"mouse", "super"}, {"snap", "false"}, {"key.super+q", ":close"}, {"key.alt+f4", "none"}} {
		if err := c.set(l[0], l[1]); err != nil {
			t.Error(err)
		}
	}
	for _, l := range [][2]string{{"desktops", "0"}, {"mouse", "x"}, {"key.super+q", ":nothing"}, {"key.q", ":close"}, {"what", "1"}} {
		if c.set(l[0], l[1]) == nil {
			t.Error("accepted: ", l)
		}
	}
	for k, do := range defaultKeys {
		if do[0] == ':' && !known(do) {
			t.Error("unknown: ", k, do)
		}
	}
}
