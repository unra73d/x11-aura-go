package wm

import (
	"image"
	"math"
)

// This file only computes, so that it can be tested without a screen.

// inset is the space that the frame takes around the window of a program.
type inset struct{ left, right, top, bottom int }

func (i inset) outside(r image.Rectangle) image.Rectangle {
	return image.Rect(r.Min.X-i.left, r.Min.Y-i.top, r.Max.X+i.right, r.Max.Y+i.bottom)
}

func (i inset) inside(r image.Rectangle) image.Rectangle {
	in := image.Rectangle{Min: r.Min.Add(image.Pt(i.left, i.top)), Max: r.Max.Sub(image.Pt(i.right, i.bottom))}
	in.Max.X, in.Max.Y = max(in.Max.X, in.Min.X+1), max(in.Max.Y, in.Min.Y+1)
	return in
}

// maxSide is the largest width or height of a window: X has 16 bits for sizes, also for that of the frame.
const maxSide = math.MaxInt16 - titleH - 2

// bounded keeps what a program asks for within what X can say. The frame and the grip begin before the window.
func bounded(r image.Rectangle) image.Rectangle {
	const least = math.MinInt16 + titleH + 1 + gripWidth
	at := image.Pt(max(least, min(r.Min.X, math.MaxInt16)), max(least, min(r.Min.Y, math.MaxInt16)))
	return image.Rectangle{Min: at, Max: at.Add(image.Pt(max(1, min(r.Dx(), maxSide)), max(1, min(r.Dy(), maxSide))))}
}

// tile is a part of a monitor that a window fills.
type tile int

const (
	free tile = iota
	left
	right
	topLeft
	topRight
	bottomLeft
	bottomRight
	whole // only while dragging: maximize
)

func (t tile) in(a image.Rectangle) image.Rectangle {
	mid := image.Pt((a.Min.X+a.Max.X)/2, (a.Min.Y+a.Max.Y)/2)
	switch t {
	case left, topLeft, bottomLeft:
		a.Max.X = mid.X
	case right, topRight, bottomRight:
		a.Min.X = mid.X
	}
	switch t {
	case topLeft, topRight:
		a.Max.Y = mid.Y
	case bottomLeft, bottomRight:
		a.Min.Y = mid.Y
	}
	return a
}

// zone tells which tile a window gets that is dropped with the pointer at p.
func zone(p image.Point, m image.Rectangle) tile {
	l, r := p.X <= m.Min.X, p.X >= m.Max.X-1
	corner := m.Dy() / 6
	high, low := p.Y < m.Min.Y+corner, p.Y >= m.Max.Y-corner
	switch {
	case l && high:
		return topLeft
	case l && low:
		return bottomLeft
	case l:
		return left
	case r && high:
		return topRight
	case r && low:
		return bottomRight
	case r:
		return right
	case p.Y <= m.Min.Y:
		return whole
	}
	return free
}

const near = 10 // how far the edges of other windows pull

// magnet moves r so that its edges meet those of others, if they are near.
func magnet(r image.Rectangle, others []image.Rectangle) image.Rectangle {
	pull := func(best, d int) int {
		if abs(d) <= near && (best == 0 || abs(d) < abs(best)) {
			return d
		}
		return best
	}
	dx, dy := 0, 0
	for _, o := range others {
		if r.Min.Y <= o.Max.Y && r.Max.Y >= o.Min.Y {
			for _, d := range []int{o.Min.X - r.Min.X, o.Max.X - r.Max.X, o.Max.X - r.Min.X, o.Min.X - r.Max.X} {
				dx = pull(dx, d)
			}
		}
		if r.Min.X <= o.Max.X && r.Max.X >= o.Min.X {
			for _, d := range []int{o.Min.Y - r.Min.Y, o.Max.Y - r.Max.Y, o.Max.Y - r.Min.Y, o.Min.Y - r.Max.Y} {
				dy = pull(dy, d)
			}
		}
	}
	return r.Add(image.Pt(dx, dy))
}

func abs(v int) int { return max(v, -v) }

func area(r image.Rectangle) int { return r.Dx() * r.Dy() }

// roomFor finds the place for a new window where it covers the least of the others. The middle is the best one.
func roomFor(size image.Point, a image.Rectangle, others []image.Rectangle) image.Point {
	size = image.Pt(min(size.X, a.Dx()), min(size.Y, a.Dy()))
	centre := a.Min.Add(image.Pt((a.Dx()-size.X)/2, (a.Dy()-size.Y)/2))
	xs, ys := []int{centre.X, a.Min.X, a.Max.X - size.X}, []int{centre.Y, a.Min.Y, a.Max.Y - size.Y}
	for _, o := range others {
		xs = append(xs, o.Max.X, o.Min.X-size.X)
		ys = append(ys, o.Max.Y, o.Min.Y-size.Y)
	}
	best, least := centre, -1
	for _, y := range ys {
		for _, x := range xs {
			r := image.Rectangle{Min: image.Pt(x, y), Max: image.Pt(x, y).Add(size)}
			if !r.In(a) {
				continue
			}
			cost := 0
			for _, o := range others {
				cost += area(r.Intersect(o))
				if o.Min == r.Min { // it would hide the title
					cost += area(r)
				}
			}
			if least < 0 || cost < least {
				best, least = r.Min, cost
			}
		}
	}
	if least <= 0 {
		return best
	}
	// There is no free place. A little beside the others is better than in a corner.
	const step = 32
	for p := centre; ; p = p.Add(image.Pt(step, step)) {
		if !(image.Rectangle{Min: p, Max: p.Add(size)}).In(a) {
			return best
		}
		taken := false
		for _, o := range others {
			taken = taken || abs(o.Min.X-p.X) < step && abs(o.Min.Y-p.Y) < step
		}
		if !taken {
			return p
		}
	}
}

// reachable moves a window that is outside of all monitors into the first one.
func reachable(r image.Rectangle, areas []image.Rectangle) image.Rectangle {
	for _, a := range areas {
		if in := r.Intersect(a); in.Dx() >= min(60, r.Dx()) && in.Dy() >= min(20, r.Dy()) && r.Min.Y >= a.Min.Y {
			return r
		}
	}
	a := areas[0]
	for _, o := range areas {
		if area(r.Intersect(o)) > area(r.Intersect(a)) {
			a = o
		}
	}
	x := max(a.Min.X, min(r.Min.X, a.Max.X-r.Dx()))
	y := max(a.Min.Y, min(r.Min.Y, a.Max.Y-r.Dy()))
	return r.Add(image.Pt(x, y).Sub(r.Min))
}

// sizes are the wishes of a program about its size, WM_NORMAL_HINTS.
type sizes struct {
	flags       uint32
	least, most image.Point
	step, base  image.Point
	thin, wide  float64 // the limits of width / height, or 0
	gravity     uint32
}

const (
	hasUserPlace = 1 << 0
	hasPlace     = 1 << 2
	hasLeast     = 1 << 4
	hasMost      = 1 << 5
	hasStep      = 1 << 6
	hasAspect    = 1 << 7
	hasBase      = 1 << 8
	hasGravity   = 1 << 9
)

func readSizes(v []uint32) sizes {
	s := sizes{gravity: 1, least: image.Pt(1, 1), most: image.Pt(maxSide, maxSide), step: image.Pt(1, 1)}
	if len(v) < 15 {
		return s
	}
	v = append(v, 0, 0, 0)
	n := func(i int) int { return min(int(int32(v[i])), maxSide) }
	pt := func(i int) image.Point { return image.Pt(n(i), n(i+1)) }
	s.flags = v[0]
	if s.flags&hasBase != 0 {
		s.base = pt(15)
	}
	if s.flags&hasLeast != 0 {
		s.least = pt(5)
		if s.flags&hasBase == 0 {
			s.base = s.least
		}
	} else if s.flags&hasBase != 0 {
		s.least = s.base
	}
	s.least = image.Pt(max(1, s.least.X), max(1, s.least.Y))
	if m := pt(7); s.flags&hasMost != 0 && m.X > 0 && m.Y > 0 {
		s.most = image.Pt(max(m.X, s.least.X), max(m.Y, s.least.Y))
	}
	if m := pt(9); s.flags&hasStep != 0 {
		s.step = image.Pt(max(1, m.X), max(1, m.Y))
	}
	if s.flags&hasAspect != 0 && v[12] != 0 && v[14] != 0 {
		s.thin, s.wide = float64(v[11])/float64(v[12]), float64(v[13])/float64(v[14])
	}
	if s.flags&hasGravity != 0 && v[17] != 0 {
		s.gravity = v[17]
	}
	return s
}

func (s sizes) fixed() bool { return s.least == s.most }

// fit is the allowed size next to a wanted one.
func (s sizes) fit(p image.Point) image.Point {
	p = image.Pt(max(s.least.X, min(p.X, s.most.X)), max(s.least.Y, min(p.Y, s.most.Y)))
	if s.thin > 0 && s.wide >= s.thin {
		if r := float64(p.X) / float64(p.Y); r < s.thin {
			p.Y = max(1, int(float64(p.X)/s.thin+.5))
		} else if r > s.wide {
			p.X = max(1, int(float64(p.Y)*s.wide+.5))
		}
		p = image.Pt(min(p.X, maxSide), min(p.Y, maxSide)) // an extreme ratio
	}
	if s.step.X > 1 && p.X > s.base.X {
		p.X -= (p.X - s.base.X) % s.step.X
	}
	if s.step.Y > 1 && p.Y > s.base.Y {
		p.Y -= (p.Y - s.base.Y) % s.step.Y
	}
	return p
}

// settle turns the place that a program asks for into the place of its window. By the gravity, the wish is about
// a corner or the middle of the frame, or about the window itself.
func settle(at, size image.Point, i inset, gravity uint32) image.Rectangle {
	w, h := i.left+i.right, i.top+i.bottom
	dx, dy := i.left, i.top
	switch gravity {
	case 2, 5, 8: // north, centre, south
		dx = i.left - w/2
	case 3, 6, 9: // the east ones
		dx = i.left - w
	case 10: // static
		dx, dy = 0, 0
	}
	switch gravity {
	case 4, 5, 6:
		dy = i.top - h/2
	case 7, 8, 9:
		dy = i.top - h
	}
	at = at.Add(image.Pt(dx, dy))
	return image.Rectangle{Min: at, Max: at.Add(size)}
}

// strut is the space at the edges of the whole screen that a panel wants: left, right, top, bottom, and the
// range of each along its edge.
type strut [12]int

func readStrut(partial, old []uint32, screen image.Point) (s strut, ok bool) {
	v := partial
	if len(v) < 12 {
		if len(old) < 4 {
			return s, false
		}
		y, x := uint32(screen.Y), uint32(screen.X)
		v = append(old[:4:4], 0, y, 0, y, 0, x, 0, x)
	}
	for i := range s {
		s[i] = int(int32(v[i]))
	}
	return s, s[0] > 0 || s[1] > 0 || s[2] > 0 || s[3] > 0
}

// without is what the panels leave of a monitor.
func without(m image.Rectangle, struts []strut, screen image.Point) image.Rectangle {
	a := m
	meets := func(from, to, lo, hi int) bool { return from < hi && to >= lo }
	for _, s := range struts {
		if s[0] > m.Min.X && s[0] < m.Max.X && meets(s[4], s[5], m.Min.Y, m.Max.Y) {
			a.Min.X = max(a.Min.X, s[0])
		}
		if x := screen.X - s[1]; s[1] > 0 && x < m.Max.X && x > m.Min.X && meets(s[6], s[7], m.Min.Y, m.Max.Y) {
			a.Max.X = min(a.Max.X, x)
		}
		if s[2] > m.Min.Y && s[2] < m.Max.Y && meets(s[8], s[9], m.Min.X, m.Max.X) {
			a.Min.Y = max(a.Min.Y, s[2])
		}
		if y := screen.Y - s[3]; s[3] > 0 && y < m.Max.Y && y > m.Min.Y && meets(s[10], s[11], m.Min.X, m.Max.X) {
			a.Max.Y = min(a.Max.Y, y)
		}
	}
	if a.Dx() < 100 || a.Dy() < 100 {
		return m
	}
	return a
}

// stretch changes the size of a window by a pointer that has moved by d. The other edges stay.
func stretch(from image.Rectangle, d image.Point, edge image.Point, s sizes) image.Rectangle {
	size := s.fit(from.Size().Add(image.Pt(d.X*edge.X, d.Y*edge.Y)))
	r := image.Rectangle{Min: from.Min, Max: from.Min.Add(size)}
	if edge.X < 0 {
		r = r.Add(image.Pt(from.Max.X-r.Max.X, 0))
	}
	if edge.Y < 0 {
		r = r.Add(image.Pt(0, from.Max.Y-r.Max.Y))
	}
	return r
}
