package scenario

import (
	"fmt"
	"path/filepath"

	"github.com/jezek/xgb/xproto"
	"image"
	"image/color"
	"os"
	"os/exec"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func cxCheck(d *desktop, want string, ok bool, got string) {
	d.Helper()
	if !ok {
		d.fail(want, got)
	}
}

func cxMode(img *image.RGBA, r image.Rectangle) color.RGBA {
	r = r.Intersect(img.Rect)
	if r.Empty() {
		return color.RGBA{}
	}
	return commonColor(img.SubImage(r).(*image.RGBA))
}

func cxFlood(img *image.RGBA, target color.RGBA, tol int, start image.Point) (image.Rectangle, int) {
	if !start.In(img.Rect) || colorDiff(img.RGBAAt(start.X, start.Y), target) > tol {
		return image.Rectangle{}, 0
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	seen := make([]bool, w*h)
	idx := func(p image.Point) int { return (p.Y-img.Rect.Min.Y)*w + (p.X - img.Rect.Min.X) }
	queue := []image.Point{start}
	seen[idx(start)] = true
	box := image.Rect(start.X, start.Y, start.X+1, start.Y+1)
	n := 0
	dirs := [4]image.Point{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		n++
		box = box.Union(image.Rect(p.X, p.Y, p.X+1, p.Y+1))
		for _, dd := range dirs {
			q := p.Add(dd)
			if !q.In(img.Rect) || seen[idx(q)] {
				continue
			}
			if colorDiff(img.RGBAAt(q.X, q.Y), target) <= tol {
				seen[idx(q)] = true
				queue = append(queue, q)
			}
		}
	}
	return box, n
}

// cxLargestFill finds the biggest connected patch of target colour inside region.
// Keeping the flood in region stops a fill that matches the window background from escaping past
// the text that was looked at, while a hole inside a letter stays a small patch of its own.
func cxLargestFill(img *image.RGBA, target color.RGBA, tol int, region image.Rectangle) (image.Rectangle, int) {
	region = region.Intersect(img.Rect)
	if region.Empty() {
		return image.Rectangle{}, 0
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	seen := make([]bool, w*h)
	idx := func(p image.Point) int { return (p.Y-img.Rect.Min.Y)*w + (p.X - img.Rect.Min.X) }
	matches := func(p image.Point) bool {
		return p.In(region) && colorDiff(img.RGBAAt(p.X, p.Y), target) <= tol
	}
	dirs := [4]image.Point{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	var best image.Rectangle
	bestN := 0
	for y := region.Min.Y; y < region.Max.Y; y++ {
		for x := region.Min.X; x < region.Max.X; x++ {
			p := image.Pt(x, y)
			if seen[idx(p)] || !matches(p) {
				continue
			}
			seen[idx(p)] = true
			queue := []image.Point{p}
			box := image.Rect(x, y, x+1, y+1)
			n := 0
			for len(queue) > 0 {
				q := queue[0]
				queue = queue[1:]
				n++
				box = box.Union(image.Rect(q.X, q.Y, q.X+1, q.Y+1))
				for _, dd := range dirs {
					nq := q.Add(dd)
					if !nq.In(region) || seen[idx(nq)] || !matches(nq) {
						continue
					}
					seen[idx(nq)] = true
					queue = append(queue, nq)
				}
			}
			if n > bestN {
				bestN, best = n, box
			}
		}
	}
	return best, bestN
}

func cxFillBox(img *image.RGBA, ink image.Rectangle) (image.Rectangle, color.RGBA, bool) {
	tight := ink.Inset(-10).Intersect(img.Rect)
	if tight.Empty() {
		return image.Rectangle{}, color.RGBA{}, false
	}
	fill := cxMode(img, tight)
	part, n := cxLargestFill(img, fill, 3, tight)
	if n < 120 {
		return image.Rectangle{}, color.RGBA{}, false
	}
	seed, ok := image.Point{}, false
	for y := part.Min.Y; y < part.Max.Y && !ok; y++ {
		for x := part.Min.X; x < part.Max.X; x++ {
			if colorDiff(img.RGBAAt(x, y), fill) <= 3 {
				seed, ok = image.Pt(x, y), true
				break
			}
		}
	}
	if !ok {
		return image.Rectangle{}, color.RGBA{}, false
	}
	box, n := cxFlood(img, fill, 3, seed)
	if n < 120 {
		return image.Rectangle{}, color.RGBA{}, false
	}
	return box, fill, true
}

// cxEditBox finds the filled box of a field or area around some ink by walking out through its fill until a border
// or another colour stops it. It works when the field fill is the same as the window behind it.
func cxEditBox(img *image.RGBA, ink image.Rectangle) (image.Rectangle, color.RGBA, bool) {
	ink = ink.Intersect(img.Rect)
	if ink.Empty() {
		return image.Rectangle{}, color.RGBA{}, false
	}
	my := mid(ink).Y
	var seed image.Point
	found := false
	for x := ink.Min.X - 1; x >= max(img.Rect.Min.X, ink.Min.X-12); x-- {
		for _, y := range []int{my, ink.Min.Y - 1, ink.Max.Y + 1} {
			if !image.Pt(x, y).In(img.Rect) {
				continue
			}
			c := img.RGBAAt(x, y)
			if colorDiff(c, cxMode(img, ink.Inset(-6).Intersect(img.Rect))) <= 8 {
				seed, found = image.Pt(x, y), true
				break
			}
		}
		if found {
			break
		}
	}
	if !found {
		seed = image.Pt(ink.Min.X-1, my)
	}
	if !seed.In(img.Rect) {
		return image.Rectangle{}, color.RGBA{}, false
	}
	fill := img.RGBAAt(seed.X, seed.Y)
	diff := func(p image.Point) bool { return colorDiff(img.RGBAAt(p.X, p.Y), fill) <= 12 }
	if !diff(seed) {
		return image.Rectangle{}, color.RGBA{}, false
	}
	// Find a column in the left padding with fill, then walk up and down.
	x := seed.X
	for y := seed.Y; y >= img.Rect.Min.Y; y-- {
		if !diff(image.Pt(x, y)) {
			break
		}
		seed.Y = y
	}
	top := seed.Y
	for y := seed.Y; y < img.Rect.Max.Y; y++ {
		if !diff(image.Pt(x, y)) {
			break
		}
		seed.Y = y
	}
	bottom := seed.Y
	// Walk right from the ink, where the box is empty.
	rx := ink.Max.X + 1
	for rx < img.Rect.Max.X && !diff(image.Pt(rx, my)) && rx < ink.Max.X+14 {
		rx++
	}
	right := rx
	if rx < img.Rect.Max.X && diff(image.Pt(rx, my)) {
		for x := rx; x < img.Rect.Max.X; x++ {
			if !diff(image.Pt(x, my)) {
				break
			}
			right = x
		}
	}
	left := x
	for x := seed.X; x >= img.Rect.Min.X; x-- {
		if !diff(image.Pt(x, my)) {
			break
		}
		left = x
	}
	// Walk down and up on a column inside the padding near the left.
	col := left + 4
	if col > right {
		col = left + 1
	}
	if !diff(image.Pt(col, my)) {
		col = x
	}
	return image.Rect(left, top, right+1, bottom+1), fill, true
}

func cxStrongest(img *image.RGBA, r image.Rectangle, bg color.RGBA) color.RGBA {
	r = r.Intersect(img.Rect)
	if r.Empty() {
		return color.RGBA{}
	}
	best := bg
	bd := -1
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := img.RGBAAt(x, y)
			c.A = 255
			dd := colorDiff(c, bg)
			if dd > bd {
				bd, best = dd, c
			}
		}
	}
	return best
}

func cxRadius(img *image.RGBA, box image.Rectangle, fill color.RGBA) int {
	if box.Empty() {
		return 0
	}
	for x := box.Min.X; x < box.Max.X; x++ {
		if x < img.Rect.Min.X || x >= img.Rect.Max.X || box.Min.Y < img.Rect.Min.Y || box.Min.Y >= img.Rect.Max.Y {
			break
		}
		if colorDiff(img.RGBAAt(x, box.Min.Y), fill) <= 4 {
			return x - box.Min.X
		}
	}
	return 0
}

func cxBorder(img *image.RGBA, box image.Rectangle) (color.RGBA, bool) {
	if box.Empty() || box.Min.Y-3 < img.Rect.Min.Y {
		return color.RGBA{}, false
	}
	x := mid(box).X
	b := img.RGBAAt(x, box.Min.Y-1)
	o := img.RGBAAt(x, box.Min.Y-3)
	if colorDiff(b, o) > 9 && colorDiff(b, img.RGBAAt(x, box.Min.Y)) > 9 {
		return b, true
	}
	return color.RGBA{}, false
}

type cxLook struct {
	box       image.Rectangle
	fill      color.RGBA
	text      color.RGBA
	ink       image.Rectangle
	inkH      int
	radius    int
	ring      float64
	border    color.RGBA
	hasBorder bool
}

func cxRingFill(img *image.RGBA, box image.Rectangle, fill color.RGBA) float64 {
	box = box.Intersect(img.Rect)
	if box.Empty() {
		return 0
	}
	total, same := 0, 0
	for x := box.Min.X; x < box.Max.X; x++ {
		for _, y := range []int{box.Min.Y, box.Max.Y - 1} {
			total++
			if colorDiff(img.RGBAAt(x, y), fill) <= 20 {
				same++
			}
		}
	}
	for y := box.Min.Y; y < box.Max.Y; y++ {
		for _, x := range []int{box.Min.X, box.Max.X - 1} {
			total++
			if colorDiff(img.RGBAAt(x, y), fill) <= 20 {
				same++
			}
		}
	}
	return float64(same) / float64(total)
}

func cxInkIn(img *image.RGBA, box image.Rectangle, fill color.RGBA) image.Rectangle {
	r := box.Inset(4).Intersect(img.Rect)
	if r.Empty() {
		return image.Rectangle{}
	}
	out := image.Rectangle{}
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := img.RGBAAt(x, y)
			if colorDiff(c, fill) > 60 && !(int(c.B) > 140 && int(c.B)-int(c.R) > 40 && int(c.G)-int(c.R) > 15) {
				out = out.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return out
}

// cxTextHeight measures a line of text by the median height of its inked columns.
// That ignores ascenders, descenders and merged glyphs, so different words in the same font measure alike,
// while a different font size still changes the result.
func cxTextHeight(img *image.RGBA, r image.Rectangle, bg color.RGBA) int {
	r = r.Intersect(img.Rect)
	if r.Empty() {
		return 0
	}
	ink := func(x, y int) bool {
		c := img.RGBAAt(x, y)
		if int(c.B) > 140 && int(c.B)-int(c.R) > 40 && int(c.G)-int(c.R) > 15 {
			return false
		}
		return colorDiff(c, bg) > 30
	}
	var hs []int
	for x := r.Min.X; x < r.Max.X; x++ {
		minY, maxY := r.Max.Y, r.Min.Y
		for y := r.Min.Y; y < r.Max.Y; y++ {
			if ink(x, y) {
				minY, maxY = min(minY, y), max(maxY, y)
			}
		}
		if maxY >= minY {
			hs = append(hs, maxY-minY+1)
		}
	}
	if len(hs) == 0 {
		return max(0, r.Dy())
	}
	sort.Ints(hs)
	return hs[len(hs)/2]
}

func cxLookFromBox(img *image.RGBA, box image.Rectangle, fill color.RGBA, ink image.Rectangle) cxLook {
	l := cxLook{box: box, fill: fill, ink: ink, radius: cxRadius(img, box, fill), ring: cxRingFill(img, box, fill)}
	got := cxInkIn(img, box, fill)
	if !got.Empty() {
		l.ink = got
		l.inkH = cxTextHeight(img, got, fill)
		l.text = cxStrongest(img, got, fill)
	} else if !ink.Empty() {
		l.inkH = cxTextHeight(img, ink, fill)
		l.text = cxStrongest(img, ink, fill)
	} else {
		l.text = cxStrongest(img, box.Inset(2), fill)
	}
	l.border, l.hasBorder = cxBorder(img, box)
	return l
}

func cxLookAt(img *image.RGBA, ink image.Rectangle) (cxLook, bool) {
	box, fill, ok := cxFillBox(img, ink)
	if !ok {
		return cxLook{}, false
	}
	return cxLookFromBox(img, box, fill, ink), true
}

func cxReadWords(img *image.RGBA) []shotWordBox {
	if img.Rect.Empty() {
		return nil
	}
	const maxW, maxH, overlap = 760, 500, 40
	cols := max(1, (img.Rect.Dx()+maxW-1)/maxW)
	rows := max(1, (img.Rect.Dy()+maxH-1)/maxH)
	coreW := (img.Rect.Dx() + cols - 1) / cols
	coreH := (img.Rect.Dy() + rows - 1) / rows
	var words []shotWordBox
	if cols == 1 && rows == 1 {
		for _, psm := range []string{"6", "11"} {
			for _, wd := range readShotWordsPicture(img, psm) {
				words = addShotWord(words, wd)
			}
		}
	}
	if cols > 1 || rows > 1 {
		for row := 0; row < rows; row++ {
			y0 := row * coreH
			y1 := min(img.Rect.Dy(), y0+coreH)
			if y0 >= y1 {
				continue
			}
			for col := 0; col < cols; col++ {
				x0 := col * coreW
				x1 := min(img.Rect.Dx(), x0+coreW)
				if x0 >= x1 {
					continue
				}
				crop := image.Rect(max(0, x0-overlap), max(0, y0-overlap), min(img.Rect.Dx(), x1+overlap), min(img.Rect.Dy(), y1+overlap))
				tile := img.SubImage(crop.Add(img.Rect.Min)).(*image.RGBA)
				core := image.Rect(img.Rect.Min.X+x0, img.Rect.Min.Y+y0, img.Rect.Min.X+x1, img.Rect.Min.Y+y1)
				for _, psm := range []string{"6", "11"} {
					for _, wd := range shotWordsIn(readShotWordsPicture(tile, psm), core) {
						words = addShotWord(words, wd)
					}
				}
			}
		}
	}
	return words
}

func cxFindAll(words []shotWordBox, label string, region image.Rectangle) []image.Rectangle {
	toks := strings.Fields(norm(label))
	if len(toks) == 0 {
		return nil
	}
	compact := func(s string) string { return strings.ReplaceAll(s, " ", "") }
	want := compact(norm(label))
	in := func(r image.Rectangle) bool { return mid(r).In(region) }
	var matches []image.Rectangle
	for _, wd := range words {
		if compact(norm(wd.text)) == want && in(wd.rect) {
			matches = append(matches, wd.rect)
		}
	}
	if len(matches) > 0 || len(toks) == 1 {
		return matches
	}
	for _, a := range words {
		if norm(a.text) != toks[0] || !in(a.rect) {
			continue
		}
		r := a.rect
		curX := a.rect.Max.X
		curY := mid(a.rect).Y
		ok := true
		for _, tok := range toks[1:] {
			best := image.Rectangle{}
			bestD := 1 << 30
			for _, b := range words {
				if norm(b.text) != tok || !in(b.rect) || abs(mid(b.rect).Y-curY) > 7 || b.rect.Min.X < curX-2 {
					continue
				}
				dd := b.rect.Min.X - curX
				if dd < bestD {
					bestD, best = dd, b.rect
				}
			}
			if best.Empty() {
				ok = false
				break
			}
			r = r.Union(best)
			curX = best.Max.X
		}
		if ok {
			matches = append(matches, r)
		}
	}
	return matches
}

func cxOne(words []shotWordBox, label string, region image.Rectangle) (image.Rectangle, bool) {
	all := cxFindAll(words, label, region)
	if len(all) == 0 {
		return image.Rectangle{}, false
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].Min.Y != all[j].Min.Y {
			return all[i].Min.Y < all[j].Min.Y
		}
		return all[i].Min.X < all[j].Min.X
	})
	return all[0], true
}

func cxNear(words []shotWordBox, label string, region image.Rectangle, near image.Point) (image.Rectangle, bool) {
	all := cxFindAll(words, label, region)
	if len(all) == 0 {
		return image.Rectangle{}, false
	}
	best := all[0]
	bestD := 1 << 30
	for _, r := range all {
		dd := abs(mid(r).X-near.X) + abs(mid(r).Y-near.Y)
		if dd < bestD {
			bestD, best = dd, r
		}
	}
	return best, true
}

func cxAway(d *desktop) {
	d.Move(4, 300)
	time.Sleep(120 * time.Millisecond)
}

func cxWaitWord(d *desktop, region image.Rectangle, label string) (image.Rectangle, []shotWordBox) {
	d.Helper()
	var ink image.Rectangle
	var words []shotWordBox
	waitFor(d, "the text "+label+" is there", func() (bool, string, bool) {
		img := d.Grab(region)
		words = cxReadWords(img)
		r, ok := cxOne(words, label, region)
		ink = r
		return true, "not found", ok
	})
	return ink, words
}

func cxHover(d *desktop, base *image.RGBA, box image.Rectangle, region image.Rectangle) *image.RGBA {
	d.Helper()
	d.Move(mid(box).X, mid(box).Y)
	var now *image.RGBA
	waitFor(d, "the control reacts to the pointer", func() (bool, string, bool) {
		time.Sleep(30 * time.Millisecond)
		now = d.Grab(region)
		return true, "the same", pixelsDifferent(base, now) > 0
	})
	return now
}

type cxChange struct {
	box image.Rectangle
	n   int
}

func cxChanges(before, after *image.RGBA, region image.Rectangle, tol int) []cxChange {
	region = region.Intersect(before.Rect).Intersect(after.Rect)
	if region.Empty() {
		return nil
	}
	w, h := region.Dx(), region.Dy()
	mask := make([]bool, w*h)
	idx := func(x, y int) int { return (y-region.Min.Y)*w + (x - region.Min.X) }
	for y := region.Min.Y; y < region.Max.Y; y++ {
		for x := region.Min.X; x < region.Max.X; x++ {
			if colorDiff(before.RGBAAt(x, y), after.RGBAAt(x, y)) > tol {
				mask[idx(x, y)] = true
			}
		}
	}
	var out []cxChange
	seen := make([]bool, w*h)
	dirs := [8]image.Point{{1, 0}, {-1, 0}, {0, 1}, {0, -1}, {1, 1}, {1, -1}, {-1, 1}, {-1, -1}}
	for y := region.Min.Y; y < region.Max.Y; y++ {
		for x := region.Min.X; x < region.Max.X; x++ {
			if !mask[idx(x, y)] || seen[idx(x, y)] {
				continue
			}
			queue := []image.Point{image.Pt(x, y)}
			seen[idx(x, y)] = true
			box := image.Rect(x, y, x+1, y+1)
			n := 0
			for len(queue) > 0 {
				p := queue[0]
				queue = queue[1:]
				n++
				box = box.Union(image.Rect(p.X, p.Y, p.X+1, p.Y+1))
				for _, dd := range dirs {
					q := p.Add(dd)
					if !q.In(region) || seen[idx(q.X, q.Y)] || !mask[idx(q.X, q.Y)] {
						continue
					}
					seen[idx(q.X, q.Y)] = true
					queue = append(queue, q)
				}
			}
			out = append(out, cxChange{box, n})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].n > out[j].n })
	return out
}

func cxLargestChange(before, after *image.RGBA, region image.Rectangle) image.Rectangle {
	cs := cxChanges(before, after, region, 12)
	if len(cs) == 0 {
		return image.Rectangle{}
	}
	return cs[0].box
}

func cxChangedAt(before, after *image.RGBA, p image.Point) image.Rectangle {
	cs := cxChanges(before, after, before.Rect.Intersect(after.Rect), 8)
	for _, c := range cs {
		if p.In(c.box) {
			return c.box
		}
	}
	if len(cs) > 0 {
		return cs[0].box
	}
	return image.Rectangle{}
}

type cxComp struct {
	box image.Rectangle
	n   int
}

func cxNonBG(img *image.RGBA, region image.Rectangle, bg color.RGBA, tol, minArea int) []cxComp {
	region = region.Intersect(img.Rect)
	if region.Empty() {
		return nil
	}
	w, h := region.Dx(), region.Dy()
	mask := make([]bool, w*h)
	idx := func(x, y int) int { return (y-region.Min.Y)*w + (x - region.Min.X) }
	for y := region.Min.Y; y < region.Max.Y; y++ {
		for x := region.Min.X; x < region.Max.X; x++ {
			if colorDiff(img.RGBAAt(x, y), bg) > tol {
				mask[idx(x, y)] = true
			}
		}
	}
	var out []cxComp
	seen := make([]bool, w*h)
	dirs := [4]image.Point{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	for y := region.Min.Y; y < region.Max.Y; y++ {
		for x := region.Min.X; x < region.Max.X; x++ {
			if !mask[idx(x, y)] || seen[idx(x, y)] {
				continue
			}
			queue := []image.Point{image.Pt(x, y)}
			seen[idx(x, y)] = true
			box := image.Rect(x, y, x+1, y+1)
			n := 0
			for len(queue) > 0 {
				p := queue[0]
				queue = queue[1:]
				n++
				box = box.Union(image.Rect(p.X, p.Y, p.X+1, p.Y+1))
				for _, dd := range dirs {
					q := p.Add(dd)
					if !q.In(region) || seen[idx(q.X, q.Y)] || !mask[idx(q.X, q.Y)] {
						continue
					}
					seen[idx(q.X, q.Y)] = true
					queue = append(queue, q)
				}
			}
			if n >= minArea {
				out = append(out, cxComp{box, n})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].n > out[j].n })
	return out
}

func cxCursor(img *image.RGBA, region image.Rectangle) (image.Rectangle, color.RGBA, bool) {
	region = region.Intersect(img.Rect)
	if region.Empty() {
		return image.Rectangle{}, color.RGBA{}, false
	}
	w, h := region.Dx(), region.Dy()
	mask := make([]bool, w*h)
	idx := func(x, y int) int { return (y-region.Min.Y)*w + (x - region.Min.X) }
	blue := func(c color.RGBA) bool {
		return int(c.B) > 140 && int(c.B)-int(c.R) > 40 && int(c.G)-int(c.R) > 15
	}
	for y := region.Min.Y; y < region.Max.Y; y++ {
		for x := region.Min.X; x < region.Max.X; x++ {
			if blue(img.RGBAAt(x, y)) {
				mask[idx(x, y)] = true
			}
		}
	}
	var bestBox image.Rectangle
	var bestCol color.RGBA
	bestH := 0
	seen := make([]bool, w*h)
	dirs := [4]image.Point{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	for y := region.Min.Y; y < region.Max.Y; y++ {
		for x := region.Min.X; x < region.Max.X; x++ {
			if !mask[idx(x, y)] || seen[idx(x, y)] {
				continue
			}
			queue := []image.Point{image.Pt(x, y)}
			seen[idx(x, y)] = true
			box := image.Rect(x, y, x+1, y+1)
			for len(queue) > 0 {
				p := queue[0]
				queue = queue[1:]
				box = box.Union(image.Rect(p.X, p.Y, p.X+1, p.Y+1))
				for _, dd := range dirs {
					q := p.Add(dd)
					if !q.In(region) || seen[idx(q.X, q.Y)] || !mask[idx(q.X, q.Y)] {
						continue
					}
					seen[idx(q.X, q.Y)] = true
					queue = append(queue, q)
				}
			}
			if box.Dx() <= 5 && box.Dy() >= 9 && box.Dy() > bestH {
				bestH = box.Dy()
				bestBox = box
				bestCol = img.RGBAAt(mid(box).X, mid(box).Y)
			}
		}
	}
	return bestBox, bestCol, !bestBox.Empty()
}

func cxCursorUntil(d *desktop, region image.Rectangle) (image.Rectangle, color.RGBA, *image.RGBA) {
	d.Helper()
	var box image.Rectangle
	var col color.RGBA
	var img *image.RGBA
	waitFor(d, "the cursor is there", func() (bool, string, bool) {
		img = d.Grab(region)
		var ok bool
		box, col, ok = cxCursor(img, region)
		return true, "no cursor", ok
	})
	return box, col, img
}

// cxShot launches a program and stops it when the scenario ends.
type cxRun struct {
	cmd  *exec.Cmd
	done chan struct{}
}

func cxStart(d *desktop, name string, args ...string) *cxRun {
	d.Helper()
	c := exec.Command(name, args...)
	c.Stderr = os.Stderr
	d.must(c.Start())
	r := &cxRun{c, make(chan struct{})}
	go func() { c.Wait(); close(r.done) }()
	d.keep(r.stop)
	return r
}

func (r *cxRun) stop() {
	select {
	case <-r.done:
	default:
		r.cmd.Process.Kill()
		<-r.done
	}
}

func cxClose(d *desktop, class string) {
	d.Helper()
	d.until("no "+class+" window", func() bool { return len(d.Windows(class)) == 0 })
}

func cxSettingRowToggle(img *image.RGBA, sr image.Rectangle, ink image.Rectangle) (image.Rectangle, bool) {
	crop := image.Rect(sr.Max.X-180, mid(ink).Y-24, sr.Max.X-8, mid(ink).Y+24).Intersect(img.Rect)
	if crop.Empty() {
		return image.Rectangle{}, false
	}
	bg := cxMode(img, crop)
	cs := cxNonBG(img, crop, bg, 12, 40)
	for _, c := range cs {
		if c.box.Dx() >= 30 && c.box.Dx() <= 70 && c.box.Dy() >= 18 && c.box.Dy() <= 34 {
			return c.box, true
		}
	}
	return image.Rectangle{}, false
}

func cxClickHeaderIcon(d *desktop, win image.Rectangle, rowY int) {
	d.Helper()
	img := d.Grab(win)
	crop := image.Rect(win.Max.X-110, rowY-16, win.Max.X-4, rowY+16).Intersect(img.Rect)
	bg := cxMode(img, crop)
	cs := cxNonBG(img, crop, bg, 30, 8)
	for _, c := range cs {
		if c.box.Dx() >= 5 && c.box.Dx() <= 26 && c.box.Dy() >= 5 && c.box.Dy() <= 26 {
			p := mid(c.box)
			d.Click(p.X, p.Y, left)
			return
		}
	}
	d.fail("a menu icon on the header row", fmt.Sprintf("%v in %v", cs, crop))
}

func cxProgress(img *image.RGBA, card image.Rectangle) (fraction float64, height int, fill, track color.RGBA, ok bool) {
	region := card.Intersect(img.Rect)
	if region.Empty() {
		return
	}
	// The track and fill together form a wide, short, solid shape that differs from the card.
	// Find that whole shape instead of a single row or one colour piece, so its real height and width are read.
	inner := region.Inset(3)
	if inner.Empty() {
		return
	}
	cardFill := cxMode(img, card.Inset(4))
	var bar image.Rectangle
	barPixels := 0
	for _, c := range cxNonBG(img, inner, cardFill, 10, 40) {
		b := c.box
		if b.Dx() < 30 || b.Dy() < 3 || b.Dy() > 12 || b.Dx() < b.Dy()*4 {
			continue
		}
		if c.n*10 < b.Dx()*b.Dy()*4 {
			continue
		}
		if b.Dx() > bar.Dx() || (b.Dx() == bar.Dx() && c.n > barPixels) {
			bar, barPixels = b, c.n
		}
	}
	if bar.Empty() {
		return
	}
	cy := mid(bar).Y
	// Sample a small block on the left for the fill and on the right for the track, not one pixel.
	sample := func(x int) color.RGBA {
		r := image.Rect(x-1, cy-1, x+2, cy+2).Intersect(bar).Intersect(img.Rect)
		if r.Empty() {
			return img.RGBAAt(x, cy)
		}
		return cxMode(img, r)
	}
	offset := max(1, min(6, bar.Dx()/8))
	fill = sample(bar.Min.X + offset)
	track = sample(bar.Max.X - offset - 1)
	if colorDiff(fill, track) <= 8 {
		return 0, 0, color.RGBA{}, color.RGBA{}, false
	}
	fillW := 0
	for x := bar.Min.X; x < bar.Max.X; x++ {
		c := img.RGBAAt(x, cy)
		if colorDiff(c, fill) <= colorDiff(c, track) {
			fillW = x - bar.Min.X + 1
		}
	}
	if fillW <= 0 {
		return 0, 0, color.RGBA{}, color.RGBA{}, false
	}
	fraction = float64(fillW) / float64(bar.Dx())
	height = bar.Dy()
	ok = true
	return
}

// cxFilesProgress reads the bar of a running file operation in the files window.
// The status card sits near the bottom and may be drawn as a card, or the bar alone may stand out.
func cxFilesProgress(d *desktop, all, win image.Rectangle) (fraction float64, height int, fill, track color.RGBA, ok bool) {
	img := d.Grab(all)
	bg := cxMode(img, win)
	bottom := image.Rect(win.Min.X, win.Min.Y+win.Dy()*2/3, win.Max.X, win.Max.Y)
	for _, c := range cxNonBG(img, bottom, bg, 10, 100) {
		b := c.box
		if b.Dx() < win.Dx()/3 {
			continue
		}
		if b.Dy() >= 18 && b.Dy() <= 80 {
			if fraction, height, fill, track, ok = cxProgress(img, b); ok {
				return
			}
			continue
		}
		if b.Dy() >= 3 && b.Dy() <= 14 && b.Dx() >= 100 {
			region := image.Rect(b.Min.X-12, b.Min.Y-12, b.Max.X+12, b.Max.Y+12).Intersect(win)
			if fraction, height, fill, track, ok = cxProgress(img, region); ok {
				return
			}
		}
	}
	return 0, 0, color.RGBA{}, color.RGBA{}, false
}

func cxNotify(d *desktop, summary, body string, hints map[string]dbus.Variant, actions []string, timeout int32) uint32 {
	d.Helper()
	conn, err := dbus.SessionBus()
	d.must(err)
	obj := conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications")
	if actions == nil {
		actions = []string{}
	}
	if hints == nil {
		hints = map[string]dbus.Variant{}
	}
	var id uint32
	d.must(obj.Call("org.freedesktop.Notifications.Notify", 0,
		"test", uint32(0), "", summary, body, actions, hints, timeout).Store(&id))
	return id
}

func cxCloseNotify(id uint32) {
	conn, err := dbus.SessionBus()
	if err != nil {
		return
	}
	conn.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications").Call("org.freedesktop.Notifications.CloseNotification", 0, id)
}

func cxNotifyCard(d *desktop) image.Rectangle {
	d.Helper()
	var card image.Rectangle
	waitFor(d, "a notification card", func() (bool, string, bool) {
		best := 0
		for _, w := range d.Windows("aura-notify") {
			r := d.Rect(w)
			if r.Empty() {
				continue
			}
			a := r.Dx() * r.Dy()
			if card.Empty() || a < best {
				best, card = a, r
			}
		}
		return true, "no card", !card.Empty()
	})
	return card
}

func cxScreen(d *desktop) image.Rectangle {
	return d.Grab(image.Rect(0, 0, 1<<15, 1<<15)).Rect
}

func cxDrawn(d *desktop, r image.Rectangle) bool {
	if r.Empty() {
		return false
	}
	img := d.Grab(r)
	seen := map[color.RGBA]bool{}
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y && len(seen) < 2; y += 2 {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x += 2 {
			seen[img.RGBAAt(x, y)] = true
			if len(seen) >= 2 {
				return true
			}
		}
	}
	return false
}

func cxOpen(d *desktop, class string, args ...string) (*cxRun, image.Rectangle) {
	d.Helper()
	r := cxStart(d, class, args...)
	d.until("window "+class, func() bool { return len(d.Windows(class)) > 0 })
	var rect image.Rectangle
	d.until("window "+class+" drawn", func() bool {
		for _, w := range d.Windows(class) {
			rr := d.Rect(w)
			if rr.Dx()*rr.Dy() > rect.Dx()*rect.Dy() && cxDrawn(d, rr) {
				rect = rr
			}
		}
		return !rect.Empty()
	})
	d.until("the keys go to "+class, func() bool {
		f, err := xproto.GetInputFocus(d.X.Conn).Reply()
		if err != nil {
			return false
		}
		for _, w := range d.Windows(class) {
			if f.Focus == w {
				return true
			}
		}
		return false
	})
	return r, rect
}

func cxLargestLook(d *desktop, region image.Rectangle, label string) (cxLook, image.Rectangle) {
	d.Helper()
	var look cxLook
	ink, _ := cxWaitWord(d, region, label)
	img := d.Grab(region)
	var ok bool
	look, ok = cxLookAt(img, ink)
	if !ok {
		d.fail("a filled control around "+label, fmt.Sprintf("ink %v", ink))
	}
	return look, ink
}

func cxLookHover(d *desktop, region image.Rectangle, l cxLook) (cxLook, image.Rectangle) {
	d.Helper()
	base := d.Grab(region)
	d.Move(mid(l.box).X, mid(l.box).Y)
	after := base
	diff := image.Rectangle{}
	for end := time.Now().Add(1500 * time.Millisecond); time.Now().Before(end); time.Sleep(30 * time.Millisecond) {
		after = d.Grab(region)
		diff = cxLargestChange(base, after, l.box.Inset(-4).Intersect(region))
		if !diff.Empty() {
			break
		}
	}
	fill := cxMode(after, l.box)
	if diff.Empty() {
		fill = l.fill
	}
	hl := cxLookFromBox(after, l.box, fill, l.ink)
	return hl, diff
}

func cxCompare(name string, a, b cxLook, ha, hb cxLook, da, db image.Rectangle) {
}

func cxDeltaColor(from, to color.RGBA) (int, int, int) {
	return int(to.R) - int(from.R), int(to.G) - int(from.G), int(to.B) - int(from.B)
}

func cxNearDelta(a, b color.RGBA) bool {
	ar, ag, ab := cxDeltaColor(color.RGBA{}, a)
	br, bg, bb := cxDeltaColor(color.RGBA{}, b)
	return abs(ar-br) <= 10 && abs(ag-bg) <= 10 && abs(ab-bb) <= 10
}

func cxSameButton(d *desktop, what string, a, b cxLook, ha, hb cxLook, da, db image.Rectangle) {
	d.Helper()
	cxCheck(d, what+" the same height", abs(a.box.Dy()-b.box.Dy()) <= 1,
		fmt.Sprintf("heights %d and %d (%v %v)", a.box.Dy(), b.box.Dy(), a.box, b.box))
	cxCheck(d, what+" the same corner", abs(a.radius-b.radius) <= 1,
		fmt.Sprintf("radii %d and %d", a.radius, b.radius))
	cxCheck(d, what+" the same edge", (a.ring-b.ring <= 0.12 && b.ring-a.ring <= 0.12),
		fmt.Sprintf("edge fills %.2f and %.2f", a.ring, b.ring))
	cxCheck(d, what+" the same fill", colorDiff(a.fill, b.fill) <= 14,
		fmt.Sprintf("fills %v and %v (diff %d)", a.fill, b.fill, colorDiff(a.fill, b.fill)))
	cxCheck(d, what+" the same text colour", colorDiff(a.text, b.text) <= 30,
		fmt.Sprintf("text %v and %v (diff %d)", a.text, b.text, colorDiff(a.text, b.text)))
	cxCheck(d, what+" the same text size", abs(a.inkH-b.inkH) <= 1,
		fmt.Sprintf("text heights %d and %d", a.inkH, b.inkH))
	dar, dag, dab := cxDeltaColor(a.fill, ha.fill)
	dbr, dbg, dbb := cxDeltaColor(b.fill, hb.fill)
	cxCheck(d, what+" the same hover colour",
		abs(dar-dbr) <= 10 && abs(dag-dbg) <= 10 && abs(dab-dbb) <= 10,
		fmt.Sprintf("hover deltas (%d,%d,%d) and (%d,%d,%d)", dar, dag, dab, dbr, dbg, dbb))
	cxCheck(d, what+" hover covers it", !da.Empty() && !db.Empty() && abs(da.Dy()-a.box.Dy()) <= 3 && abs(db.Dy()-b.box.Dy()) <= 3,
		fmt.Sprintf("hover boxes %v and %v for %v and %v", da, db, a.box, b.box))
}

type cxIconLook struct {
	glyph    image.Rectangle
	box      image.Rectangle
	bg       color.RGBA
	rest     color.RGBA
	fill     color.RGBA
	icon     color.RGBA
	contrast int
	radius   int
}

// cxIconButton measures the icon in glyph: the window background and colour of the icon at rest,
// then its box, corner, fill and hover delta when the pointer is over it.
func cxIconButton(d *desktop, region image.Rectangle, glyph image.Rectangle) cxIconLook {
	d.Helper()
	cxAway(d)
	base := cxStill(d, region)
	around := glyph.Inset(-14).Intersect(region)
	bg := cxMode(base, around)
	icon := cxStrongest(base, glyph, bg)
	rest := base.RGBAAt(max(region.Min.X, glyph.Min.X-4), mid(glyph).Y)
	d.Move(mid(glyph).X, mid(glyph).Y)
	hover := cxStill(d, region)
	box := cxLargestChange(base, hover, glyph.Inset(-40).Intersect(region))
	fill, radius := bg, 0
	if !box.Empty() {
		fill = cxMode(hover, box.Inset(2))
		radius = cxRadius(hover, box, fill)
	}
	cxAway(d)
	return cxIconLook{glyph: glyph, box: box, bg: bg, rest: rest, fill: fill,
		icon: icon, contrast: colorDiff(icon, bg), radius: radius}
}

func cxSameIconButton(d *desktop, what string, a, b cxIconLook) {
	d.Helper()
	cxCheck(d, what+" the same box",
		!a.box.Empty() && !b.box.Empty() && abs(a.box.Dx()-b.box.Dx()) <= 1 && abs(a.box.Dy()-b.box.Dy()) <= 1,
		fmt.Sprintf("boxes %v (%dx%d) and %v (%dx%d)", a.box, a.box.Dx(), a.box.Dy(), b.box, b.box.Dx(), b.box.Dy()))
	cxCheck(d, what+" the same square shape",
		!a.box.Empty() && !b.box.Empty() && abs(a.box.Dx()-a.box.Dy()) <= 1 && abs(b.box.Dx()-b.box.Dy()) <= 1,
		fmt.Sprintf("boxes %dx%d and %dx%d", a.box.Dx(), a.box.Dy(), b.box.Dx(), b.box.Dy()))
	cxCheck(d, what+" the same corner", abs(a.radius-b.radius) <= 1,
		fmt.Sprintf("radii %d and %d", a.radius, b.radius))
	dar, dag, dab := cxDeltaColor(a.bg, a.fill)
	dbr, dbg, dbb := cxDeltaColor(b.bg, b.fill)
	cxCheck(d, what+" the same hover colour",
		abs(dar-dbr) <= 10 && abs(dag-dbg) <= 10 && abs(dab-dbb) <= 10,
		fmt.Sprintf("hover deltas (%d,%d,%d) and (%d,%d,%d)", dar, dag, dab, dbr, dbg, dbb))
	cxCheck(d, what+" show their shape only under the pointer",
		colorDiff(a.rest, a.bg) <= 8 && colorDiff(b.rest, b.bg) <= 8 && colorDiff(a.fill, a.bg) > 10 && colorDiff(b.fill, b.bg) > 10,
		fmt.Sprintf("rest %v/%v and %v/%v, hover %v/%v and %v/%v", a.rest, a.bg, b.rest, b.bg, a.fill, a.bg, b.fill, b.bg))
	cxCheck(d, what+" hover covers the icon", a.glyph.In(a.box) && b.glyph.In(b.box),
		fmt.Sprintf("boxes %v %v and icons %v %v", a.box, b.box, a.glyph, b.glyph))
	cxCheck(d, what+" have the same icon size",
		abs(a.glyph.Dx()-b.glyph.Dx()) <= 1 && abs(a.glyph.Dy()-b.glyph.Dy()) <= 1,
		fmt.Sprintf("icons %dx%d and %dx%d", a.glyph.Dx(), a.glyph.Dy(), b.glyph.Dx(), b.glyph.Dy()))
	cxCheck(d, what+" have the same icon colour", colorDiff(a.icon, b.icon) <= 30,
		fmt.Sprintf("icon colours %v and %v (diff %d)", a.icon, b.icon, colorDiff(a.icon, b.icon)))
	cxCheck(d, what+" have the same icon contrast", abs(a.contrast-b.contrast) <= 30,
		fmt.Sprintf("icon contrasts %d and %d", a.contrast, b.contrast))
}

func cxStill(d *desktop, r image.Rectangle) *image.RGBA {
	d.Helper()
	var prev *image.RGBA
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(80 * time.Millisecond) {
		now := d.Grab(r)
		if prev != nil && pixelsDifferent(prev, now) == 0 {
			return now
		}
		prev = now
	}
	return prev
}

func cxHoverInert(d *desktop, region image.Rectangle, p image.Point, what string) bool {
	d.Helper()
	base := cxStill(d, region)
	d.Move(p.X, p.Y)
	after := cxStill(d, region)
	return pixelsDifferent(base, after) == 0
}

func cxContrast(img *image.RGBA, r image.Rectangle) int {
	r = r.Intersect(img.Rect)
	if r.Empty() {
		return 0
	}
	near := r.Inset(-5).Intersect(img.Rect)
	bg := cxMode(img, near)
	most := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := img.RGBAAt(x, y)
			c.A = 255
			most = max(most, colorDiff(c, bg))
		}
	}
	return most
}

func cxButtonStrength(img *image.RGBA, l cxLook, region image.Rectangle) int {
	bg := img.RGBAAt(max(region.Min.X, l.box.Min.X-4), mid(l.box).Y)
	bg = cxMode(img, image.Rect(l.box.Min.X, min(region.Max.Y-1, l.box.Max.Y+4), l.box.Max.X, min(region.Max.Y, l.box.Max.Y+10)))
	return max(colorDiff(l.fill, bg), colorDiff(l.text, bg))
}

type cxFieldLook struct {
	look      cxLook
	cursorBox image.Rectangle
	cursorCol color.RGBA
}

func cxAccentBlue(c color.RGBA) bool {
	return int(c.B) > 140 && int(c.B)-int(c.R) > 40 && int(c.G)-int(c.R) > 15
}

type cxPatch struct {
	box  image.Rectangle
	fill color.RGBA
	n    int
}

// cxColorPatches splits region into connected patches of nearly one colour.
// A filled field is one such patch even when it sits inside another window or card whose colour is different.
func cxColorPatches(img *image.RGBA, region image.Rectangle, tol, minArea int) []cxPatch {
	region = region.Intersect(img.Rect)
	if region.Empty() {
		return nil
	}
	w, h := region.Dx(), region.Dy()
	seen := make([]bool, w*h)
	idx := func(x, y int) int { return (y-region.Min.Y)*w + (x - region.Min.X) }
	dirs := [4]image.Point{{1, 0}, {-1, 0}, {0, 1}, {0, -1}}
	var out []cxPatch
	for y := region.Min.Y; y < region.Max.Y; y++ {
		for x := region.Min.X; x < region.Max.X; x++ {
			if seen[idx(x, y)] {
				continue
			}
			base := img.RGBAAt(x, y)
			seen[idx(x, y)] = true
			stack := []image.Point{image.Pt(x, y)}
			box := image.Rect(x, y, x+1, y+1)
			n := 0
			for len(stack) > 0 {
				p := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				n++
				box = box.Union(image.Rect(p.X, p.Y, p.X+1, p.Y+1))
				for _, dd := range dirs {
					q := p.Add(dd)
					if !q.In(region) || seen[idx(q.X, q.Y)] || colorDiff(img.RGBAAt(q.X, q.Y), base) > tol {
						continue
					}
					seen[idx(q.X, q.Y)] = true
					stack = append(stack, q)
				}
			}
			if n >= minArea {
				out = append(out, cxPatch{box: box, fill: base, n: n})
			}
		}
	}
	return out
}

// cxHintInk reads the faint hint letters inside a field or another region, without OCR.
// Accent blue is left out because that is the cursor, not the hint.
func cxHintInk(img *image.RGBA, region image.Rectangle, fill color.RGBA) (ink image.Rectangle, text color.RGBA, h, strongest int, ok bool) {
	region = region.Intersect(img.Rect)
	if region.Empty() {
		return
	}
	for y := region.Min.Y; y < region.Max.Y; y++ {
		for x := region.Min.X; x < region.Max.X; x++ {
			c := img.RGBAAt(x, y)
			if cxAccentBlue(c) {
				continue
			}
			dd := colorDiff(c, fill)
			if dd <= 20 {
				continue
			}
			ink = ink.Union(image.Rect(x, y, x+1, y+1))
			if dd > strongest {
				strongest, text = dd, c
			}
		}
	}
	if ink.Empty() {
		return image.Rectangle{}, color.RGBA{}, 0, 0, false
	}
	h = cxTextHeight(img, ink, fill)
	return ink, text, h, strongest, true
}

// cxFindField finds an empty field box by appearance: a wide, short patch of one fill colour
// with faint hint letters in it. It takes the widest such patch, so a menu row or dimmed background
// row does not win over the search field.
func cxFindField(img *image.RGBA, region image.Rectangle) (box image.Rectangle, fill color.RGBA, hint image.Rectangle, text color.RGBA, h int, ok bool) {
	region = region.Intersect(img.Rect)
	var best cxPatch
	for _, p := range cxColorPatches(img, region, 4, 300) {
		b := p.box
		if b.Dx() < 120 || b.Dy() < 24 || b.Dy() > 70 {
			continue
		}
		if b.Min.X <= region.Min.X+3 || b.Max.X >= region.Max.X-3 || b.Min.Y <= region.Min.Y+3 || b.Max.Y >= region.Max.Y-3 {
			continue
		}
		inner := b.Inset(min(7, b.Dy()/4)).Intersect(img.Rect)
		ink, tx, hh, strongest, has := cxHintInk(img, inner, p.fill)
		if !has || strongest > 140 {
			continue
		}
		if best.box.Empty() || b.Dx() > best.box.Dx() || (b.Dx() == best.box.Dx() && b.Min.Y < best.box.Min.Y) {
			best, hint, text, h, ok = p, ink, tx, hh, true
		}
	}
	if best.box.Empty() {
		return image.Rectangle{}, color.RGBA{}, image.Rectangle{}, color.RGBA{}, 0, false
	}
	return best.box, best.fill, hint, text, h, true
}

// cxTopHint finds a line of faint letters near the top of a region when the field has no box of its own.
func cxTopHint(img *image.RGBA, region image.Rectangle) (ink image.Rectangle, text color.RGBA, h int, ok bool) {
	region = region.Intersect(img.Rect)
	if region.Empty() {
		return
	}
	top := image.Rect(region.Min.X, region.Min.Y, region.Max.X, min(region.Max.Y, region.Min.Y+120)).Intersect(img.Rect)
	bg := cxMode(img, region)
	var glyphs []image.Rectangle
	for _, c := range cxNonBG(img, top, bg, 6, 3) {
		b := c.box
		if b.Dx() > 20 || b.Dy() > 23 || b.Dy() < 4 || b.Dx() > top.Dx()/2 || b.Dy() > top.Dy()/2 {
			continue
		}
		if cxAccentBlue(cxMode(img, b)) {
			continue
		}
		glyphs = append(glyphs, b)
	}
	sort.Slice(glyphs, func(i, j int) bool {
		if glyphs[i].Min.X != glyphs[j].Min.X {
			return glyphs[i].Min.X < glyphs[j].Min.X
		}
		return glyphs[i].Min.Y < glyphs[j].Min.Y
	})
	var best image.Rectangle
	for i := range glyphs {
		group, last, count := glyphs[i], glyphs[i], 1
		for j := i + 1; j < len(glyphs); j++ {
			g := glyphs[j]
			if abs(mid(g).Y-mid(last).Y) > 6 {
				continue
			}
			if g.Min.X < group.Min.X || g.Min.X-last.Max.X > 14 {
				if g.Min.X-last.Max.X > 14 {
					break
				}
				continue
			}
			group = group.Union(g)
			last = g
			count++
		}
		if count >= 3 && (best.Empty() || group.Dx() > best.Dx()) {
			best = group
		}
	}
	if best.Empty() {
		return image.Rectangle{}, color.RGBA{}, 0, false
	}
	ink, text, h, _, ok = cxHintInk(img, best, bg)
	return ink, text, h, ok
}

func cxFieldAt(d *desktop, region image.Rectangle) cxFieldLook {
	d.Helper()
	base := cxStill(d, region)
	box, _, hint, hintText, hintH, found := cxFindField(base, region)
	var cursorRegion image.Rectangle
	look := cxLook{}
	if found {
		// Click first, so the field is in the same active state in every window.
		d.Click(box.Min.X+min(12, box.Dx()/4), mid(box).Y, left)
		active := cxStill(d, region)
		activeFill := cxMode(active, box)
		look = cxLookFromBox(active, box, activeFill, image.Rectangle{})
		look.ink, look.text, look.inkH = hint, hintText, hintH
		cursorRegion = box.Inset(-4)
	} else {
		// No filled box stands out from the card: locate its faint hint at the top and keep the cursor.
		var ok bool
		hint, hintText, hintH, ok = cxTopHint(base, region)
		if !ok {
			d.fail("a field or its hint", fmt.Sprint(region))
		}
		look = cxLook{fill: cxMode(base, region), ink: hint, text: hintText, inkH: hintH}
		d.Click(mid(hint).X, mid(hint).Y, left)
		cursorRegion = hint.Inset(-30).Intersect(region)
	}
	d.Type("a")
	cursor, ccol, _ := cxCursorUntil(d, cursorRegion)
	return cxFieldLook{look: look, cursorBox: cursor, cursorCol: ccol}
}

func cxCompareFields(d *desktop, what string, a, b cxFieldLook) {
	d.Helper()
	cxCheck(d, what+" the same height", abs(a.look.box.Dy()-b.look.box.Dy()) <= 1,
		fmt.Sprintf("heights %d and %d (%v %v)", a.look.box.Dy(), b.look.box.Dy(), a.look.box, b.look.box))
	cxCheck(d, what+" the same corner", abs(a.look.radius-b.look.radius) <= 2,
		fmt.Sprintf("radii %d and %d", a.look.radius, b.look.radius))
	cxCheck(d, what+" the same fill", colorDiff(a.look.fill, b.look.fill) <= 12,
		fmt.Sprintf("fills %v and %v", a.look.fill, b.look.fill))
	cxCheck(d, what+" the same border", a.look.hasBorder == b.look.hasBorder && (!a.look.hasBorder || colorDiff(a.look.border, b.look.border) <= 12),
		fmt.Sprintf("borders %v (%v) and %v (%v)", a.look.hasBorder, a.look.border, b.look.hasBorder, b.look.border))
	cxCheck(d, what+" the same hint colour", colorDiff(a.look.text, b.look.text) <= 30,
		fmt.Sprintf("hints %v and %v", a.look.text, b.look.text))
	cxCheck(d, what+" the same hint size", abs(a.look.inkH-b.look.inkH) <= 1,
		fmt.Sprintf("hint heights %d and %d", a.look.inkH, b.look.inkH))
	cxCheck(d, what+" the same cursor size", !a.cursorBox.Empty() && !b.cursorBox.Empty() &&
		abs(a.cursorBox.Dx()-b.cursorBox.Dx()) <= 1 && abs(a.cursorBox.Dy()-b.cursorBox.Dy()) <= 1,
		fmt.Sprintf("cursors %v and %v", a.cursorBox, b.cursorBox))
	cxCheck(d, what+" the same cursor colour", colorDiff(a.cursorCol, b.cursorCol) <= 16,
		fmt.Sprintf("cursor colours %v and %v", a.cursorCol, b.cursorCol))
}

func cxRowHoverLook(d *desktop, region image.Rectangle, label string) (image.Rectangle, color.RGBA, color.RGBA, int) {
	d.Helper()
	ink, _ := cxWaitWord(d, region, label)
	cxAway(d)
	base := cxStill(d, region)
	d.Move(mid(ink).X, mid(ink).Y)
	var after *image.RGBA
	var diff image.Rectangle
	for end := time.Now().Add(1500 * time.Millisecond); time.Now().Before(end); time.Sleep(40 * time.Millisecond) {
		after = d.Grab(region)
		diff = cxChangedAt(base, after, mid(ink))
		if !diff.Empty() && diff.Dy() <= 70 && diff.Dx() >= ink.Dx() {
			break
		}
	}
	if diff.Empty() {
		d.fail("a row that lights up under the pointer for "+label, fmt.Sprint(ink))
	}
	fill := cxMode(after, diff)
	text := cxStrongest(after, ink, fill)
	h := cxTextHeight(after, ink, fill)
	return diff, fill, text, h
}

func cxCompareRows(d *desktop, what string, abox image.Rectangle, afill, atext color.RGBA, ah int, bbox image.Rectangle, bfill, btext color.RGBA, bh int) {
	d.Helper()
	cxCheck(d, what+" the same height", abs(abox.Dy()-bbox.Dy()) <= 1,
		fmt.Sprintf("heights %d and %d (%v %v)", abox.Dy(), bbox.Dy(), abox, bbox))
	cxCheck(d, what+" the same hover colour", colorDiff(afill, bfill) <= 12,
		fmt.Sprintf("hover fills %v and %v", afill, bfill))
	cxCheck(d, what+" the same label colour", colorDiff(atext, btext) <= 30,
		fmt.Sprintf("labels %v and %v", atext, btext))
	cxCheck(d, what+" the same label size", abs(ah-bh) <= 1,
		fmt.Sprintf("label heights %d and %d", ah, bh))
}

func cxSliderParts(img *image.RGBA, box image.Rectangle, bg color.RGBA) (trackH, knobH, knobX int, track, knob color.RGBA) {
	colH := func(x int) int {
		n := 0
		for y := box.Min.Y; y < box.Max.Y; y++ {
			if x >= img.Rect.Min.X && x < img.Rect.Max.X && colorDiff(img.RGBAAt(x, y), bg) > 10 {
				n++
			}
		}
		return n
	}
	bestH, bestX := 0, box.Min.X
	for x := box.Min.X; x < box.Max.X; x++ {
		h := colH(x)
		if h > bestH {
			bestH, bestX = h, x
		}
	}
	knobH, knobX = bestH, bestX
	trackH = colH(box.Min.X + 4)
	if trackH == 0 {
		trackH = colH(box.Max.X - 5)
	}
	tx := box.Min.X + 4
	if tx >= img.Rect.Max.X {
		tx = box.Min.X
	}
	track = img.RGBAAt(tx, (box.Min.Y+box.Max.Y)/2)
	knob = img.RGBAAt(knobX, (box.Min.Y+box.Max.Y)/2)
	return
}

func cxToggleParts(img *image.RGBA, box image.Rectangle, bg color.RGBA) (image.Rectangle, color.RGBA, image.Rectangle, color.RGBA) {
	box = box.Intersect(img.Rect)
	if box.Empty() {
		return box, color.RGBA{}, image.Rectangle{}, color.RGBA{}
	}
	trackFill := cxMode(img, box)
	knob := image.Rectangle{}
	for _, c := range cxNonBG(img, box.Inset(2), trackFill, 25, 8) {
		if knob.Empty() || c.box.Dx()*c.box.Dy() > knob.Dx()*knob.Dy() {
			knob = c.box
		}
	}
	kcol := color.RGBA{}
	if !knob.Empty() {
		kcol = cxMode(img, knob)
	}
	return box, trackFill, knob, kcol
}

func cxOpenWithRow(d *desktop, region image.Rectangle) (image.Rectangle, image.Rectangle) {
	d.Helper()
	always, _ := cxWaitWord(d, region, "Always for files")
	rows := image.Rect(region.Min.X, always.Min.Y-360, region.Max.X, always.Min.Y-30)
	ink, _ := cxWaitWord(d, rows, "Open")
	return ink, rows
}
func cxOpeners(d *desktop) {
	d.Helper()
	dir := filepath.Join(d.home, ".local/share/applications")
	d.must(os.MkdirAll(dir, 0o755))
	for _, n := range []string{"opener1", "opener2"} {
		d.write(filepath.Join(dir, n+".desktop"), []byte("[Desktop Entry]\nType=Application\nName=Open "+n+"\nExec=true %f\nMimeType=text/plain;\n"), 0o644)
	}
}

func cxNoWord(d *desktop, region image.Rectangle, label string) {
	d.Helper()
	d.until("the text "+label+" is gone", func() bool {
		words := cxReadWords(d.Grab(region))
		_, ok := cxOne(words, label, region)
		return !ok
	})
}

func cxLookRightOf(d *desktop, region image.Rectangle, left image.Rectangle) (cxLook, bool) {
	d.Helper()
	img := d.Grab(region)
	crop := image.Rect(left.Max.X+1, left.Min.Y-4, min(region.Max.X, left.Max.X+220), left.Max.Y+4)
	if crop.Empty() {
		return cxLook{}, false
	}
	bg := cxMode(img, image.Rect(crop.Min.X, crop.Min.Y, crop.Max.X, crop.Min.Y+2))
	cs := cxNonBG(img, crop, bg, 10, 30)
	var box image.Rectangle
	for _, c := range cs {
		if c.box.Dx() >= 30 && c.box.Dx() <= 180 && c.box.Dy() >= 18 && c.box.Dy() <= 50 && c.box.Min.X > left.Max.X {
			if box.Empty() || c.box.Min.X < box.Min.X {
				box = c.box
			}
		}
	}
	if box.Empty() {
		return cxLook{}, false
	}
	fill := cxMode(img, box)
	l := cxLookFromBox(img, box, fill, image.Rectangle{})
	return l, true
}

func cxButtonWithWord(d *desktop, region image.Rectangle, nearCancel string, label string) (cxLook, []shotWordBox, image.Rectangle) {
	d.Helper()
	cancelInk, words := cxWaitWord(d, region, nearCancel)
	openInk, ok := cxNear(words, label, region, image.Pt(cancelInk.Max.X+60, mid(cancelInk).Y))
	if !ok {
		d.fail("the button "+label+" next to "+nearCancel, fmt.Sprintf("words near %v", cancelInk))
	}
	img := d.Grab(region)
	l, ok := cxLookAt(img, openInk)
	if !ok {
		d.fail("a button around "+label, fmt.Sprint(openInk))
	}
	return l, words, cancelInk
}

func cxTopRightRadius(img *image.RGBA, outer image.Rectangle, target color.RGBA) int {
	if outer.Empty() || outer.Min.Y < img.Rect.Min.Y || outer.Min.Y >= img.Rect.Max.Y {
		return 0
	}
	top := mid(outer).X
	for x := outer.Max.X - 1; x > top; x-- {
		if x < img.Rect.Min.X || x >= img.Rect.Max.X {
			continue
		}
		if colorDiff(img.RGBAAt(x, outer.Min.Y), target) <= 12 {
			return outer.Max.X - 1 - x
		}
	}
	return 0
}

// cxCardFlood reads the rounded card that holds the pixel at seed.
func cxCardFlood(img *image.RGBA, seed image.Point) (outer, inner image.Rectangle, fill, border color.RGBA, hasBorder bool, radius int, ok bool) {
	if !seed.In(img.Rect) {
		return
	}
	fill = img.RGBAAt(seed.X, seed.Y)
	var n int
	inner, n = cxFlood(img, fill, 4, seed)
	if n < 200 {
		return
	}
	outer = inner.Inset(-1)
	cy := mid(outer).Y
	b := img.RGBAAt(outer.Min.X, cy)
	inside := img.RGBAAt(outer.Min.X+1, cy)
	outside := img.RGBAAt(max(0, outer.Min.X-2), cy)
	hasBorder = colorDiff(b, inside) > 10 && colorDiff(b, outside) > 10
	top := cy
	if hasBorder {
		border = b
		top = outer.Min.Y
	} else {
		outer = inner
		border = color.RGBA{}
		top = outer.Min.Y
	}
	target := fill
	if hasBorder {
		target = img.RGBAAt(mid(outer).X, top)
	}
	radius = cxTopRightRadius(img, outer, target)
	ok = true
	return
}

// cxBorderLook is how one control's edge looks against the background outside it.
type cxBorderLook struct {
	has      bool
	col      color.RGBA
	thick    int
	contrast int
}

// cxBoxBorder reads the border just outside the fill box of a card or a tooltip.
// It compares the border with the background beyond it and with the fill inside it.
func cxBoxBorder(img *image.RGBA, inner image.Rectangle, fill color.RGBA) cxBorderLook {
	cy := mid(inner).Y
	best := cxBorderLook{}
	consider := func(side string) {
		edge := inner.Min.X
		if side == "right" {
			edge = inner.Max.X - 1
		}
		if cy < img.Rect.Min.Y || cy >= img.Rect.Max.Y {
			return
		}
		if side == "left" && edge-6 < img.Rect.Min.X {
			return
		}
		if side == "right" && edge+6 >= img.Rect.Max.X {
			return
		}
		at := func(d int) color.RGBA {
			if side == "left" {
				return img.RGBAAt(edge-d, cy)
			}
			return img.RGBAAt(edge+d, cy)
		}
		bg := at(6)
		b := cxBorderLook{}
		var band []color.RGBA
		for d := 1; d <= 4; d++ {
			c := at(d)
			if colorDiff(c, fill) <= 4 || colorDiff(c, bg) <= 6 {
				break
			}
			band = append(band, c)
		}
		b.thick = len(band)
		if b.thick > 0 {
			b.col = band[0]
			bestD := colorDiff(b.col, bg)
			for _, c := range band[1:] {
				if dd := colorDiff(c, bg); dd > bestD {
					b.col, bestD = c, dd
				}
			}
			b.contrast = colorDiff(b.col, bg)
			b.has = b.contrast >= 8
		}
		if b.thick > best.thick || (b.thick == best.thick && b.contrast > best.contrast) {
			best = b
		}
	}
	consider("left")
	consider("right")
	return best
}

func (b cxBorderLook) same(o cxBorderLook) bool {
	if b.has != o.has {
		return false
	}
	if !b.has {
		return true
	}
	return abs(b.thick-o.thick) <= 1 && colorDiff(b.col, o.col) <= 12 && abs(b.contrast-o.contrast) <= 12
}

func cxMenuButton(d *desktop, win image.Rectangle) image.Rectangle {
	d.Helper()
	img := d.Grab(win)
	crop := image.Rect(win.Max.X-80, win.Min.Y+4, win.Max.X-4, win.Min.Y+44).Intersect(img.Rect)
	bg := cxMode(img, crop)
	lit := func(x, y int) bool { return colorDiff(img.RGBAAt(x, y), bg) > 24 }
	var best image.Rectangle
	for x := crop.Min.X; x < crop.Max.X; {
		col := false
		for y := crop.Min.Y; y < crop.Max.Y; y++ {
			if lit(x, y) {
				col = true
				break
			}
		}
		if !col {
			x++
			continue
		}
		start, end, gap := x, x+1, 0
		for x = x + 1; x < crop.Max.X; x++ {
			col = false
			for y := crop.Min.Y; y < crop.Max.Y; y++ {
				if lit(x, y) {
					col = true
					break
				}
			}
			if col {
				end, gap = x+1, 0
				continue
			}
			gap++
			if gap > 3 {
				break
			}
		}
		box := image.Rectangle{}
		for xx := start; xx < end; xx++ {
			for y := crop.Min.Y; y < crop.Max.Y; y++ {
				if lit(xx, y) {
					box = box.Union(image.Rect(xx, y, xx+1, y+1))
				}
			}
		}
		if box.Dx() >= 6 && box.Dx() <= 30 && box.Dy() >= 6 && box.Dy() <= 30 {
			if best.Empty() || box.Max.X > best.Max.X {
				best = box
			}
		}
	}
	if best.Empty() {
		d.fail("a menu button at the top right of the window", fmt.Sprint(crop))
	}
	return best
}

func cxClickMenuButton(d *desktop, win image.Rectangle) {
	d.Helper()
	best := cxMenuButton(d, win)
	d.Click(mid(best).X, mid(best).Y, left)
}

type cxMenuInfo struct {
	outer     image.Rectangle
	fill      color.RGBA
	border    color.RGBA
	hasBorder bool
	radius    int
	rowBox    image.Rectangle
	rowFill   color.RGBA
	rowText   color.RGBA
	rowH      int
	rowRadius int
	markBox   image.Rectangle
	markCol   color.RGBA
	markPix   int
	markCorn  int
	words     []shotWordBox
	img       *image.RGBA
}

func cxReadMenu(d *desktop, all image.Rectangle, first, hover, mark string) cxMenuInfo {
	d.Helper()
	var m cxMenuInfo
	cxAway(d)
	m.img = cxStill(d, all)
	m.words = cxReadWords(m.img)
	firstInk, ok := cxOne(m.words, first, all)
	if !ok {
		d.fail("the menu row "+first, fmt.Sprint(m.words))
	}
	inner, fill, ok := cxFillBox(m.img, firstInk)
	if !ok {
		d.fail("the menu box around "+first, fmt.Sprint(firstInk))
	}
	m.fill = fill
	m.outer = inner.Inset(-1)
	cy := mid(m.outer).Y
	b := m.img.RGBAAt(m.outer.Min.X, cy)
	inside := m.img.RGBAAt(m.outer.Min.X+1, cy)
	outside := m.img.RGBAAt(max(0, m.outer.Min.X-2), cy)
	m.hasBorder = colorDiff(b, inside) > 10 && colorDiff(b, outside) > 10
	if m.hasBorder {
		m.border = b
		target := m.img.RGBAAt(mid(m.outer).X, m.outer.Min.Y)
		m.radius = cxTopRightRadius(m.img, m.outer, target)
	} else {
		m.outer = inner
		m.radius = cxTopRightRadius(m.img, m.outer, fill)
	}
	m.rowBox, m.rowFill, m.rowText, m.rowH = cxRowHoverLook(d, all, hover)
	m.rowRadius = cxRadius(d.Grab(all), m.rowBox, m.rowFill)
	markInk, ok := cxOne(m.words, mark, all)
	if !ok {
		d.fail("the marked menu row "+mark, fmt.Sprint(m.words))
	}
	shift := mid(markInk).Y - mid(m.rowBox).Y
	crop := image.Rect(m.rowBox.Min.X, m.rowBox.Min.Y+shift, markInk.Min.X-2, m.rowBox.Max.Y+shift)
	for _, c := range cxNonBG(m.img, crop, fill, 20, 3) {
		if c.box.Dy() >= 4 && c.box.Dx() >= 4 {
			m.markBox = m.markBox.Union(c.box)
			m.markPix += c.n
		}
	}
	if m.markBox.Empty() {
		d.fail("the mark of the row "+mark, fmt.Sprint(crop))
	}
	m.markCol = cxStrongest(m.img, m.markBox, fill)
	for _, p := range []image.Point{
		{m.markBox.Min.X, m.markBox.Min.Y},
		{m.markBox.Max.X - 1, m.markBox.Min.Y},
		{m.markBox.Min.X, m.markBox.Max.Y - 1},
		{m.markBox.Max.X - 1, m.markBox.Max.Y - 1},
	} {
		if colorDiff(m.img.RGBAAt(p.X, p.Y), fill) > 20 {
			m.markCorn++
		}
	}
	return m
}

func cxMenuSelected(d *desktop, all image.Rectangle, plain *image.RGBA) (image.Rectangle, color.RGBA) {
	d.Helper()
	var box image.Rectangle
	var fill color.RGBA
	d.until("a menu row is chosen with the keys", func() bool {
		now := d.Grab(all)
		for _, c := range cxChanges(plain, now, all, 12) {
			if c.box.Dy() >= 18 && c.box.Dy() <= 45 && c.box.Dx() >= 120 {
				box = c.box
				fill = cxMode(now, c.box)
				return true
			}
		}
		return false
	})
	return box, fill
}

func cxLineIn(box image.Rectangle, ink image.Rectangle) bool {
	return !ink.Empty() && mid(ink).Y >= box.Min.Y && mid(ink).Y < box.Max.Y && mid(ink).X >= box.Min.X && mid(ink).X < box.Max.X
}

func cxRowInk(img *image.RGBA, box image.Rectangle, fill color.RGBA) int {
	best := 0
	x1 := box.Min.X + box.Dx()*3/5
	for y := box.Min.Y + 2; y < box.Max.Y-2; y++ {
		for x := box.Min.X + 3; x < x1; x++ {
			if !image.Pt(x, y).In(img.Rect) {
				continue
			}
			if q := colorDiff(img.RGBAAt(x, y), fill); q > best {
				best = q
			}
		}
	}
	return best
}

// cxFadedBetween tells whether a faded label sits in the menu between two selected rows.
func cxFadedBetween(img *image.RGBA, top, bottom image.Rectangle, fill color.RGBA) bool {
	x0, x1 := top.Min.X+3, top.Min.X+top.Dx()*3/5
	y0, y1 := top.Max.Y+1, bottom.Min.Y-1
	if y1 <= y0 {
		y0, y1 = top.Max.Y+1, bottom.Min.Y-1
	}
	if y1 <= y0 {
		return false
	}
	band, high := 0, 0
	for y := y0; y <= y1; y++ {
		row := 0
		for x := x0; x < x1; x++ {
			if image.Pt(x, y).In(img.Rect) {
				if q := colorDiff(img.RGBAAt(x, y), fill); q > row {
					row = q
				}
			}
		}
		if row > 25 {
			band++
			if row > high {
				high = row
			}
		} else {
			if band >= 5 && high > 0 && high < 130 {
				return true
			}
			band, high = 0, 0
		}
	}
	return band >= 5 && high > 0 && high < 130
}

func cxCompareMenus(d *desktop, a, b cxMenuInfo) {
	d.Helper()
	cxCheck(d, "menus have the same rounded shape", abs(a.radius-b.radius) <= 2,
		fmt.Sprintf("radii %d and %d (%v %v)", a.radius, b.radius, a.outer, b.outer))
	cxCheck(d, "menus have the same box colour", colorDiff(a.fill, b.fill) <= 12,
		fmt.Sprintf("fills %v and %v", a.fill, b.fill))
	cxCheck(d, "menus have the same border", a.hasBorder == b.hasBorder && (!a.hasBorder || colorDiff(a.border, b.border) <= 12),
		fmt.Sprintf("borders %v (%v) and %v (%v)", a.hasBorder, a.border, b.hasBorder, b.border))
	cxCheck(d, "menus have rows of the same height", abs(a.rowBox.Dy()-b.rowBox.Dy()) <= 1,
		fmt.Sprintf("row heights %d and %d (%v %v)", a.rowBox.Dy(), b.rowBox.Dy(), a.rowBox, b.rowBox))
	cxCheck(d, "menus have the same hover colour", colorDiff(a.rowFill, b.rowFill) <= 12,
		fmt.Sprintf("hover fills %v and %v", a.rowFill, b.rowFill))
	cxCheck(d, "menus have the same row corner", abs(a.rowRadius-b.rowRadius) <= 2,
		fmt.Sprintf("row radii %d and %d", a.rowRadius, b.rowRadius))
	cxCheck(d, "menus have the same label colour", colorDiff(a.rowText, b.rowText) <= 30,
		fmt.Sprintf("labels %v and %v", a.rowText, b.rowText))
	cxCheck(d, "menus have the same label size", abs(a.rowH-b.rowH) <= 1,
		fmt.Sprintf("label heights %d and %d", a.rowH, b.rowH))
	cxCheck(d, "menus have marks of the same size",
		abs(a.markBox.Dx()-b.markBox.Dx()) <= 1 && abs(a.markBox.Dy()-b.markBox.Dy()) <= 1,
		fmt.Sprintf("marks %v and %v", a.markBox, b.markBox))
	cxCheck(d, "menus have marks of the same shape", a.markCorn == b.markCorn && a.markPix > 0 && b.markPix > 0,
		fmt.Sprintf("mark corners %d and %d, pixels %d and %d", a.markCorn, b.markCorn, a.markPix, b.markPix))
	cxCheck(d, "menus have marks of the same colour", colorDiff(a.markCol, b.markCol) <= 30,
		fmt.Sprintf("mark colours %v and %v", a.markCol, b.markCol))
}

func cxTooltipLook(d *desktop, all image.Rectangle, label string) (box image.Rectangle, fill, text color.RGBA, inkH, radius int, border cxBorderLook) {
	d.Helper()
	ink, _ := cxWaitWord(d, all, label)
	img := cxStill(d, all)
	seed := image.Pt(ink.Min.X-3, mid(ink).Y)
	if !seed.In(img.Rect) {
		d.fail("the tooltip box around "+label, fmt.Sprint(ink))
	}
	fill = img.RGBAAt(seed.X, seed.Y)
	box, n := cxFlood(img, fill, 4, seed)
	if n < 200 {
		d.fail("the tooltip box around "+label, fmt.Sprintf("flood from %v got %d pixels", seed, n))
	}
	radius = cxTopRightRadius(img, box, fill)
	text = cxStrongest(img, ink, fill)
	inkH = cxTextHeight(img, ink, fill)
	border = cxBoxBorder(img, box, fill)
	return
}

// spec: controls/same
func TestControlsSame(t *testing.T) {
	d := start(t, panel("left", "clock"), dock("probe"), widgets("probe"))
	addFile(d, "thing.xyzzy")
	addFile(d, ".secret")
	cxOpeners(d)
	searchSetup(d)
	addProgram(d, "one", "One program")
	addProgram(d, "two", "Two program")

	d.step("When two Aura windows show buttons of the same kind, both have the same shape, text or icon style and hover look.")
	var settingsRun *cxRun
	var settingsRect image.Rectangle
	settingsRun, settingsRect = cxOpen(d, "aura-settings", "-page", "Notifications")
	tonalA, _ := cxLargestLook(d, settingsRect, "Show one")
	hoverA, diffA := cxLookHover(d, settingsRect, tonalA)
	settingsRun.stop()
	d.until("settings closed", func() bool { return len(d.Windows("aura-settings")) == 0 })

	filesRun, filesRect := cxOpen(d, "aura-files")
	all := cxScreen(d)
	filesBase := d.Grab(all)
	// The menu icon buttons in files and notes have the same look and size.
	filesIcon := cxIconButton(d, filesRect, cxMenuButton(d, filesRect))
	d.Key("Control", "Shift", "n")
	cancelInk, _ := cxWaitWord(d, all, "Cancel")
	img := d.Grab(all)
	tonalB, ok := cxLookAt(img, cancelInk)
	if !ok {
		d.fail("a button around Cancel in files", fmt.Sprint(cancelInk))
	}
	hoverB, diffB := cxLookHover(d, all, tonalB)
	cxSameButton(d, "tonal buttons", tonalA, tonalB, hoverA, hoverB, diffA, diffB)
	cxAway(d)
	d.Key("Escape")
	cxNoWord(d, all, "Cancel")
	_ = filesBase

	// A primary button in files and in notes, and it must stand out from the ordinary button beside it.
	thingInk, _ := cxWaitWord(d, filesRect, "thing.xyzzy")
	d.Click(mid(thingInk).X, mid(thingInk).Y, left)
	d.Key("Return")
	primaryFiles, words, filesCancel := cxButtonWithWord(d, all, "Cancel", "Open")
	hoverPrimaryFiles, diffPrimaryFiles := cxLookHover(d, all, primaryFiles)
	// Ordinary Cancel in the same dialog.
	img = d.Grab(all)
	tonalOpenWith, ok := cxLookAt(img, filesCancel)
	if !ok {
		d.fail("a button around Cancel in open with", fmt.Sprint(filesCancel))
	}
	cxCheck(d, "a primary button looks different from an ordinary one",
		colorDiff(primaryFiles.fill, tonalOpenWith.fill) > 25 || colorDiff(primaryFiles.text, tonalOpenWith.text) > 40,
		fmt.Sprintf("primary fill %v text %v, ordinary fill %v text %v", primaryFiles.fill, primaryFiles.text, tonalOpenWith.fill, tonalOpenWith.text))
	_ = words
	filesRun.stop()
	d.until("files closed", func() bool { return len(d.Windows("aura-files")) == 0 })

	notesRun, notesRect := cxOpen(d, "aura-notes")
	notesIcon := cxIconButton(d, notesRect, cxMenuButton(d, notesRect))
	cxSameIconButton(d, "icon buttons", filesIcon, notesIcon)
	notesAll := cxScreen(d)
	d.Type("hello")
	d.Key("Control", "s")
	notesCancelInk, _ := cxWaitWord(d, notesAll, "Cancel")
	notesImg := d.Grab(notesAll)
	notesCancel, ok := cxLookAt(notesImg, notesCancelInk)
	if !ok {
		d.fail("a button around Cancel in notes", fmt.Sprint(notesCancelInk))
	}
	primaryNotes, ok := cxLookRightOf(d, notesAll, notesCancel.box)
	if !ok {
		d.fail("a button right of Cancel in notes", fmt.Sprint(notesCancel.box))
	}
	hoverPrimaryNotes, diffPrimaryNotes := cxLookHover(d, notesAll, primaryNotes)
	cxSameButton(d, "primary buttons", primaryFiles, primaryNotes, hoverPrimaryFiles, hoverPrimaryNotes, diffPrimaryFiles, diffPrimaryNotes)
	d.Key("Escape")
	cxNoWord(d, notesAll, "Cancel")
	notesRun.stop()
	d.until("notes closed", func() bool { return len(d.Windows("aura-notes")) == 0 })
	d.until("the save dialog closed", func() bool { return len(d.Windows("aura-files")) == 0 })

	d.step("When a button cannot act, it looks faded in every window and does nothing.")
	// Shot: Undo and Redo are faded and inert when there is nothing to take back.
	shotRun := launchShot(d, "-screen")
	ed := waitEditor(d)
	var undoGlyph image.Rectangle
	waitFor(d, "the editor controls", func() (bool, string, bool) {
		b := editorButtons(d, ed)
		if len(b) != 6 {
			return false, fmt.Sprint(b), false
		}
		undoGlyph = b[2]
		return true, "", true
	})
	er := d.Rect(ed)
	picture := image.Rect(er.Min.X+40, er.Min.Y+70, er.Max.X-40, er.Max.Y-40)
	d.Move(mid(picture).X, mid(picture).Y)
	shotImg := cxStill(d, er)
	undoOff := cxContrast(shotImg, undoGlyph)
	d.Move(mid(undoGlyph).X, mid(undoGlyph).Y)
	shotHover := cxStill(d, er)
	shotImg = shotHover
	d.Click(mid(undoGlyph).X, mid(undoGlyph).Y, left)
	shotClick := cxStill(d, er)
	cxCheck(d, "a disabled icon button does nothing", pixelsDifferent(shotImg, shotClick) == 0,
		fmt.Sprintf("%d pixels changed after clicking Undo", pixelsDifferent(shotImg, shotClick)))
	// Draw a line, so Undo becomes enabled and one can tell how faded it was.
	from := image.Pt(er.Min.X+er.Dx()/2-40, mid(picture).Y)
	to := image.Pt(from.X+80, from.Y)
	drag(d, from, to)
	d.Move(mid(picture).X, mid(picture).Y)
	var undoOn int
	d.until("Undo becomes enabled", func() bool {
		undoOn = cxContrast(d.Grab(er), undoGlyph)
		return undoOn > undoOff+20
	})
	shotRun.kill()
	d.until("shot closed", func() bool { return len(d.Windows("aura-shot")) == 0 })

	// Files: Open in the open-with dialog is faded and inert while no program matches.
	filesRun, filesRect = cxOpen(d, "aura-files")
	all = cxScreen(d)
	thingInk, _ = cxWaitWord(d, filesRect, "thing.xyzzy")
	d.Click(mid(thingInk).X, mid(thingInk).Y, left)
	d.Key("Return")
	waitAll := cxScreen(d)
	// Make sure a row is chosen, so the main button can act.
	rowInk, _ := cxOpenWithRow(d, all)
	d.Click(mid(rowInk).X, mid(rowInk).Y, left)
	enabledLook, _, _ := cxButtonWithWord(d, all, "Cancel", "Open")
	enabledStrength := cxButtonStrength(d.Grab(all), enabledLook, all)
	searchInk, _ := cxWaitWord(d, all, "Type to search")
	d.Click(mid(searchInk).X, mid(searchInk).Y, left)
	d.Type("zzzz")
	cxWaitWord(d, all, "No program was found")
	// Its faded label is too faint for OCR; find the filled button next to Cancel by its shape.
	disabledCancelInk, _ := cxWaitWord(d, all, "Cancel")
	disabledCancel, ok := cxLookAt(d.Grab(all), disabledCancelInk)
	if !ok {
		d.fail("the Cancel button beside the faded Open", fmt.Sprint(disabledCancelInk))
	}
	disabledLook, ok := cxLookRightOf(d, all, disabledCancel.box)
	if !ok {
		d.fail("the faded Open button beside Cancel", fmt.Sprint(disabledCancel.box))
	}
	disabledStrength := cxButtonStrength(d.Grab(all), disabledLook, all)
	cxCheck(d, "a button without a program match looks faded",
		disabledStrength > 10 && disabledStrength*10 < enabledStrength*9,
		fmt.Sprintf("strength %d while enabled %d", disabledStrength, enabledStrength))
	d.Move(mid(disabledLook.box).X, mid(disabledLook.box).Y)
	_ = cxStill(d, all)
	d.Click(mid(disabledLook.box).X, mid(disabledLook.box).Y, left)
	stayed := len(cxFindAll(cxReadWords(d.Grab(all)), "Cancel", all)) > 0
	cxCheck(d, "a disabled Open button does nothing", stayed, "the dialog closed")
	d.Key("Escape")
	d.until("no open with dialog is left", func() bool {
		_, ok := cxOne(cxReadWords(d.Grab(all)), "Cancel", all)
		return !ok
	})
	filesRun.stop()
	d.until("files closed", func() bool { return len(d.Windows("aura-files")) == 0 })
	d.step("When a window shows a text field or text area, its box, hint and cursor, where it has them, look as in other windows.")
	settingsRun, settingsRect = cxOpen(d, "aura-settings", "-page", "Notifications")
	fieldSettings := cxFieldAt(d, settingsRect)
	settingsRun.stop()
	d.until("settings closed", func() bool { return len(d.Windows("aura-settings")) == 0 })

	filesRun, filesRect = cxOpen(d, "aura-files")
	all = cxScreen(d)
	thingInk, _ = cxWaitWord(d, filesRect, "thing.xyzzy")
	d.Click(mid(thingInk).X, mid(thingInk).Y, left)
	d.Key("Return")
	cxWaitWord(d, all, "Cancel")
	fieldFiles := cxFieldAt(d, filesRect)
	cxCompareFields(d, "search fields", fieldSettings, fieldFiles)
	d.Key("Escape")
	d.until("open with closed", func() bool {
		words := cxReadWords(d.Grab(all))
		_, ok := cxOne(words, "Cancel", all)
		return !ok
	})
	filesRun.stop()
	d.until("files closed", func() bool { return len(d.Windows("aura-files")) == 0 })

	openSearchShow(d)
	bar := searchBarRect(d)
	fieldRun := cxFieldAt(d, bar)
	cxCompareFields(d, "search fields", fieldSettings, fieldRun)
	cxCompareFields(d, "search fields", fieldFiles, fieldRun)
	d.Key("Escape")
	waitSearchClosed(d)

	notesRun, notesRect = cxOpen(d, "aura-notes")
	notesPic := d.Grab(notesRect)
	notesText := image.Rect(notesRect.Min.X+40, notesRect.Min.Y+60, notesRect.Max.X-40, notesRect.Max.Y-80)
	d.Click(mid(notesText).X, mid(notesText).Y, left)
	d.Type("a")
	notesCursor, notesCursorCol, _ := cxCursorUntil(d, notesRect)
	cxCheck(d, "a text area cursor looks like a field cursor",
		!notesCursor.Empty() && abs(notesCursor.Dx()-fieldSettings.cursorBox.Dx()) <= 1 && abs(notesCursor.Dy()-fieldSettings.cursorBox.Dy()) <= 1,
		fmt.Sprintf("text area cursor %v, field cursor %v", notesCursor, fieldSettings.cursorBox))
	cxCheck(d, "a text area cursor has the field cursor colour", colorDiff(notesCursorCol, fieldSettings.cursorCol) <= 16,
		fmt.Sprintf("text area %v, field %v", notesCursorCol, fieldSettings.cursorCol))
	_ = notesPic
	notesRun.stop()
	d.until("notes closed", func() bool { return len(d.Windows("aura-notes")) == 0 })

	d.step("When a window shows a toggle, a checkbox, a slider or a choice row, it looks and works as every other control of that kind.")
	// Settings: the switch, on and off, and it works.
	settingsRun, settingsRect = cxOpen(d, "aura-settings", "-page", "Notifications")
	all = cxScreen(d)
	onInk, _ := cxWaitWord(d, settingsRect, "Show notifications")
	offInk, _ := cxWaitWord(d, settingsRect, "Do not disturb")
	cxAway(d)
	settingsImg := d.Grab(settingsRect)
	onBox, ok := cxSettingRowToggle(settingsImg, settingsRect, onInk)
	if !ok {
		d.fail("the switch of Show notifications", fmt.Sprint(onInk))
	}
	offBox, ok := cxSettingRowToggle(settingsImg, settingsRect, offInk)
	if !ok {
		d.fail("the switch of Do not disturb", fmt.Sprint(offInk))
	}
	_, _, onKnob, onKnobCol := cxToggleParts(settingsImg, onBox, cxMode(settingsImg, settingsRect))
	_, offFill, offKnob, offKnobCol := cxToggleParts(settingsImg, offBox, cxMode(settingsImg, settingsRect))
	cxCheck(d, "a switch has the same size on and off", abs(onBox.Dx()-offBox.Dx()) <= 1 && abs(onBox.Dy()-offBox.Dy()) <= 1,
		fmt.Sprintf("on %v off %v", onBox, offBox))
	cxCheck(d, "a switch knob has the same size on and off", !onKnob.Empty() && !offKnob.Empty() && abs(onKnob.Dx()-offKnob.Dx()) <= 2 && abs(onKnob.Dy()-offKnob.Dy()) <= 2,
		fmt.Sprintf("knobs %v and %v", onKnob, offKnob))
	_ = onKnobCol
	_ = offKnobCol
	// Clicking the off switch turns it on.
	offCenter := mid(offBox)
	d.Click(offCenter.X, offCenter.Y, left)
	cxAway(d)
	d.until("the switch turns on", func() bool {
		img := d.Grab(settingsRect)
		_, f, k, _ := cxToggleParts(img, offBox, cxMode(img, settingsRect))
		return colorDiff(f, offFill) > 20 && !k.Empty() && k.Min.X > offKnob.Min.X+2
	})
	onAfter := d.Grab(settingsRect)
	_, newFill, newKnob, _ := cxToggleParts(onAfter, offBox, cxMode(onAfter, settingsRect))
	cxCheck(d, "the switch turns on and moves its knob", colorDiff(newFill, offFill) > 20 && !newKnob.Empty() && newKnob.Min.X > offKnob.Min.X+2,
		fmt.Sprintf("fill %v, knob %v was %v", newFill, newKnob, offKnob))
	// Clicking it again turns it back off.
	d.Click(offCenter.X, offCenter.Y, left)
	cxAway(d)
	d.until("the switch turns off again", func() bool {
		img := d.Grab(settingsRect)
		_, f, k, _ := cxToggleParts(img, offBox, cxMode(img, settingsRect))
		return colorDiff(f, offFill) <= 12 && !k.Empty() && k.Min.X <= offKnob.Min.X+2
	})

	// Files: checkbox off and on in the open-with dialog.
	filesRun, filesRect = cxOpen(d, "aura-files")
	all = cxScreen(d)
	thingInk, _ = cxWaitWord(d, filesRect, "thing.xyzzy")
	d.Click(mid(thingInk).X, mid(thingInk).Y, left)
	d.Key("Return")
	alwaysInk, _ := cxWaitWord(d, all, "Always for files")
	cxAway(d)
	filesImg := d.Grab(all)
	crop := image.Rect(alwaysInk.Min.X-42, mid(alwaysInk).Y-18, alwaysInk.Min.X-4, mid(alwaysInk).Y+18)
	bg := cxMode(filesImg, all)
	var cbBox image.Rectangle
	for _, c := range cxNonBG(filesImg, crop, bg, 10, 40) {
		if c.box.Dx() >= 12 && c.box.Dx() <= 30 && c.box.Dy() >= 12 && c.box.Dy() <= 30 {
			cbBox = c.box
			break
		}
	}
	if cbBox.Empty() {
		d.fail("a checkbox before Always for files", fmt.Sprint(crop))
	}
	blueIn := func(img *image.RGBA, b image.Rectangle) int {
		n := 0
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				c := img.RGBAAt(x, y)
				if int(c.B) > 150 && int(c.B)-int(c.R) > 40 {
					n++
				}
			}
		}
		return n
	}
	cbOff := blueIn(filesImg, cbBox)
	d.Click(mid(cbBox).X, mid(cbBox).Y, left)
	cxAway(d)
	d.until("the checkbox gets a mark", func() bool { return blueIn(d.Grab(all), cbBox) > cbOff+10 })
	cbOn := d.Grab(all)
	cbOnBox := image.Rectangle{}
	for _, c := range cxNonBG(cbOn, crop, cxMode(cbOn, all), 10, 40) {
		if c.box.Dx() >= 12 && c.box.Dx() <= 30 && c.box.Dy() >= 12 && c.box.Dy() <= 30 {
			cbOnBox = c.box
			break
		}
	}
	cxCheck(d, "a checkbox keeps its box when marked", !cbOnBox.Empty() && abs(cbOnBox.Dx()-cbBox.Dx()) <= 1 && abs(cbOnBox.Dy()-cbBox.Dy()) <= 1,
		fmt.Sprintf("off %v on %v", cbBox, cbOnBox))
	cxCheck(d, "a checkbox shows its mark when clicked", blueIn(cbOn, cbBox) > cbOff+10,
		fmt.Sprintf("blue pixels %d became %d", cbOff, blueIn(cbOn, cbBox)))
	d.Click(mid(cbBox).X, mid(cbBox).Y, left)
	cxAway(d)
	d.until("the checkbox clears again", func() bool { return blueIn(d.Grab(all), cbBox) <= cbOff+2 })
	d.Key("Escape")
	d.until("open with closed", func() bool {
		_, ok := cxOne(cxReadWords(d.Grab(all)), "Cancel", all)
		return !ok
	})

	// Slider in settings against the slider of the shot editor.
	settingsRun.stop()
	d.until("settings closed", func() bool { return len(d.Windows("aura-settings")) == 0 })
	filesRun.stop()
	d.until("files closed", func() bool { return len(d.Windows("aura-files")) == 0 })
	settingsRun, settingsRect = cxOpen(d, "aura-settings", "-page", "Panel")
	heightInk, _ := cxWaitWord(d, settingsRect, "Height")
	cxAway(d)
	sliderImg := d.Grab(settingsRect)
	sliderCrop := image.Rect(heightInk.Max.X+10, mid(heightInk).Y-26, settingsRect.Max.X-80, mid(heightInk).Y+26)
	var setSlider image.Rectangle
	for _, c := range cxNonBG(sliderImg, sliderCrop, cxMode(sliderImg, settingsRect), 8, 40) {
		if c.box.Dx() >= 80 && c.box.Dx() <= 400 && c.box.Dy() >= 8 && c.box.Dy() <= 30 {
			setSlider = c.box
			break
		}
	}
	if setSlider.Empty() {
		d.fail("the Height slider", fmt.Sprint(sliderCrop))
	}
	setBg := cxMode(sliderImg, settingsRect)
	setTrackH, setKnobH, setKnobX, setTrackCol, setKnobCol := cxSliderParts(sliderImg, setSlider, setBg)
	// Move the knob by clicking near the left of the track.
	d.Click(setSlider.Min.X+setSlider.Dx()/5, mid(setSlider).Y, left)
	cxAway(d)
	var movedSet int
	d.until("the settings slider moves", func() bool {
		_, _, movedSet, _, _ = cxSliderParts(d.Grab(settingsRect), setSlider, setBg)
		return abs(movedSet-setKnobX) > 4
	})

	shotRun = launchShot(d, "-screen")
	ed = waitEditor(d)
	var shotSlider image.Rectangle
	waitFor(d, "the shot slider", func() (bool, string, bool) {
		b := editorButtons(d, ed)
		if len(b) != 6 {
			return false, fmt.Sprint(b), false
		}
		shotSlider = b[1]
		return true, "", true
	})
	er = d.Rect(ed)
	shotSliderBox := image.Rect(shotSlider.Min.X-2, shotSlider.Min.Y-10, shotSlider.Max.X+2, shotSlider.Max.Y+10)
	cxAway(d)
	shotSliderImg := d.Grab(er)
	shotBg := commonColor(shotSliderImg.SubImage(panelBand(d, ed)).(*image.RGBA))
	shotTrackH, shotKnobH, shotKnobX, shotTrackCol, shotKnobCol := cxSliderParts(shotSliderImg, shotSliderBox, shotBg)
	cxCheck(d, "sliders have the same track thickness", abs(setTrackH-shotTrackH) <= 1,
		fmt.Sprintf("settings track %d, shot track %d", setTrackH, shotTrackH))
	cxCheck(d, "sliders have the same knob size", abs(setKnobH-shotKnobH) <= 2,
		fmt.Sprintf("settings knob %d, shot knob %d", setKnobH, shotKnobH))
	cxCheck(d, "sliders have the same filled knob", colorDiff(setKnobCol, shotKnobCol) <= 30,
		fmt.Sprintf("settings knob %v, shot knob %v", setKnobCol, shotKnobCol))
	cxCheck(d, "sliders have the same filled track", colorDiff(setTrackCol, shotTrackCol) <= 30,
		fmt.Sprintf("settings track %v, shot track %v", setTrackCol, shotTrackCol))
	// Clicking the shot slider moves its knob.
	d.Click(shotSliderBox.Min.X+shotSliderBox.Dx()/5, mid(shotSliderBox).Y, left)
	cxAway(d)
	var movedShot int
	d.until("the shot slider moves", func() bool {
		_, _, movedShot, _, _ = cxSliderParts(d.Grab(er), shotSliderBox, shotBg)
		return abs(movedShot-shotKnobX) > 4
	})
	shotRun.kill()
	d.until("shot closed", func() bool { return len(d.Windows("aura-shot")) == 0 })
	// Put the settings slider back where it was.
	d.Click(setKnobX, mid(setSlider).Y, left)
	cxAway(d)
	d.until("the settings slider goes back", func() bool {
		_, _, back, _, _ := cxSliderParts(d.Grab(settingsRect), setSlider, setBg)
		return abs(back-setKnobX) <= 3
	})
	settingsRun.stop()
	d.until("settings closed", func() bool { return len(d.Windows("aura-settings")) == 0 })

	// Choice rows in the open-with dialog and in the search bar.
	filesRun, filesRect = cxOpen(d, "aura-files")
	all = cxScreen(d)
	thingInk, _ = cxWaitWord(d, filesRect, "thing.xyzzy")
	d.Click(mid(thingInk).X, mid(thingInk).Y, left)
	d.Key("Return")
	rowInk2, rowsRegion := cxOpenWithRow(d, all)
	fileRowBox, fileRowFill, fileRowText, fileRowH := cxRowHoverLook(d, rowsRegion, "Open")
	_ = rowInk2
	d.Key("Escape")
	d.until("open with closed", func() bool {
		_, ok := cxOne(cxReadWords(d.Grab(all)), "Cancel", all)
		return !ok
	})
	filesRun.stop()
	d.until("files closed", func() bool { return len(d.Windows("aura-files")) == 0 })

	openSearchShow(d)
	d.Type("program")
	waitAll = cxScreen(d)
	runInk, _ := cxWaitWord(d, waitAll, "Two program")
	runRowBox, runRowFill, runRowText, runRowH := cxRowHoverLook(d, waitAll, "Two program")
	cxCompareRows(d, "choice rows", fileRowBox, fileRowFill, fileRowText, fileRowH, runRowBox, runRowFill, runRowText, runRowH)
	// Clicking the second row starts that program at once, as a choice does.
	d.Click(mid(runInk).X, mid(runInk).Y, left)
	if got := nextSearchLine(d, "ran", "a click on a choice row starts what it names"); got != "two" {
		d.fail("the second row starts two", got)
	}
	waitSearchClosed(d)

	d.step("When a menu opens in any Aura window, its box, rows, marks, hover and keys work the same.")
	filesRun, filesRect = cxOpen(d, "aura-files")
	all = cxScreen(d)
	cxNoWord(d, filesRect, "secret")
	cxClickMenuButton(d, filesRect)
	cxWaitWord(d, all, "Show hidden files")
	filesMenu := cxReadMenu(d, all, "Show hidden files", "Show hidden files", "Folders first")
	cxAway(d)
	filesPlain := cxStill(d, all)
	words = cxReadWords(filesPlain)
	showInk, _ := cxOne(words, "Show hidden files", all)
	foldersInk, _ := cxOne(words, "Folders first", all)
	d.Key("Down")
	sel, selFill := cxMenuSelected(d, all, filesPlain)
	cxCheck(d, "Down chooses the first row of a menu", cxLineIn(sel, showInk), fmt.Sprintf("chose %v, row is %v", sel, showInk))
	cxCheck(d, "a menu row chosen by key looks like a hovered row", abs(sel.Dy()-filesMenu.rowBox.Dy()) <= 1 && colorDiff(selFill, filesMenu.rowFill) <= 12,
		fmt.Sprintf("chosen %v %v, hover %v %v", sel, selFill, filesMenu.rowBox, filesMenu.rowFill))
	d.Key("Tab")
	sel, _ = cxMenuSelected(d, all, filesPlain)
	cxCheck(d, "Tab chooses the next row of a menu", cxLineIn(sel, foldersInk), fmt.Sprintf("chose %v, row is %v", sel, foldersInk))
	d.Key("Up")
	sel, _ = cxMenuSelected(d, all, filesPlain)
	cxCheck(d, "Up chooses the row above in a menu", cxLineIn(sel, showInk), fmt.Sprintf("chose %v, row is %v", sel, showInk))
	d.Key("Return")
	// Enter runs Show hidden files; the menu may stay open, so close it before reading the list.
	if _, still := cxOne(cxReadWords(d.Grab(filesRect)), "Show hidden files", filesRect); still {
		d.Key("Escape")
	}
	_, words = cxWaitWord(d, filesRect, "secret")
	_, menuLeft := cxOne(words, "Show hidden files", filesRect)
	cxCheck(d, "Enter runs the chosen row and the menu goes away", !menuLeft, "Show hidden files is still there")
	filesRun.stop()
	d.until("files closed", func() bool { return len(d.Windows("aura-files")) == 0 })

	notesRun, notesRect = cxOpen(d, "aura-notes")
	all = cxScreen(d)
	cxClickMenuButton(d, notesRect)
	cxWaitWord(d, all, "Word wrap")
	notesMenu := cxReadMenu(d, all, "Word wrap", "Word wrap", "Word wrap")
	cxCompareMenus(d, filesMenu, notesMenu)
	cxAway(d)
	notesPlain := cxStill(d, all)
	words = cxReadWords(notesPlain)
	openInk, _ := cxOne(words, "Open...", all)
	if openInk.Empty() {
		openInk, _ = cxOne(words, "Open", all)
	}
	rowFill := notesMenu.fill
	d.Key("Down")
	sel, selFill = cxMenuSelected(d, all, notesPlain)
	cxCheck(d, "Down chooses the first enabled row of a menu", cxLineIn(sel, openInk), fmt.Sprintf("chose %v, row is %v", sel, openInk))
	cxCheck(d, "a menu row chosen by key looks like a hovered row", abs(sel.Dy()-notesMenu.rowBox.Dy()) <= 1 && colorDiff(selFill, notesMenu.rowFill) <= 12,
		fmt.Sprintf("chosen %v %v, hover %v %v", sel, selFill, notesMenu.rowBox, notesMenu.rowFill))
	fadedSkipped := false
	badSelect := false
	upFrom := image.Rectangle{}
	upTo := image.Rectangle{}
	prevSel := sel
	for step := 0; step < 12; step++ {
		d.Key("Tab")
		next, _ := cxMenuSelected(d, all, notesPlain)
		if next.Min.Y <= prevSel.Min.Y {
			break
		}
		if cxRowInk(notesPlain, next, rowFill) <= 130 {
			badSelect = true
			break
		}
		if cxFadedBetween(notesPlain, prevSel, next, rowFill) {
			fadedSkipped = true
			upFrom, upTo = prevSel, next
			break
		}
		prevSel = next
	}
	cxCheck(d, "Tab skips a faded row of a menu", fadedSkipped && !badSelect,
		fmt.Sprintf("faded skipped %v, chose faded %v, last chosen %v", fadedSkipped, badSelect, prevSel))
	if fadedSkipped {
		d.Key("Up")
		up, _ := cxMenuSelected(d, all, notesPlain)
		cxCheck(d, "Up goes back over the enabled rows of a menu",
			abs(up.Min.Y-upFrom.Min.Y) <= 2 && cxRowInk(notesPlain, up, rowFill) > 130,
			fmt.Sprintf("chose %v, expected the enabled row %v after %v", up, upFrom, upTo))
	} else {
		cxCheck(d, "Up goes back over the enabled rows of a menu", false, "no skipped faded row to go back over")
	}
	d.Key("Escape")
	d.until("Escape closes the menu", func() bool {
		_, ok := cxOne(cxReadWords(d.Grab(all)), "Word wrap", all)
		return !ok
	})
	notesRun.stop()
	d.until("notes closed", func() bool { return len(d.Windows("aura-notes")) == 0 })

	d.step("When a window shows a card, a tooltip or a progress bar, its shape, border and colours are those of every other such control.")
	// Cards: the run bar and the colour picker sheet.
	openSearchShow(d)
	all = cxScreen(d)
	barRect := searchBarRect(d)
	cxAway(d)
	runImg := d.Grab(all)
	runOuter, runInner, runFill, runBorder, runHasBorder, runRadius, ok := cxCardFlood(runImg, image.Pt(barRect.Min.X+12, barRect.Max.Y-12))
	if !ok {
		d.fail("the run bar card", fmt.Sprint(barRect))
	}
	runEdge := cxBoxBorder(runImg, runInner, runFill)
	d.Key("Escape")
	waitSearchClosed(d)

	shotRun = launchShot(d, "-screen")
	ed = waitEditor(d)
	b := editorButtons(d, ed)
	d.Click(mid(b[0]).X, mid(b[0]).Y, left)
	sw := waitPickerOpen(d, ed)
	cxAway(d)
	pickerImg := d.Grab(all)
	pickOuter, _, pickFill, pickBorder, pickHasBorder, pickRadius, ok := cxCardFlood(pickerImg, image.Pt(sw.Min.X-6, mid(sw).Y))
	if !ok {
		d.fail("the colour picker card", fmt.Sprint(sw))
	}
	cxCheck(d, "cards have the same rounded shape", abs(runRadius-pickRadius) <= 2,
		fmt.Sprintf("radii %d (%v) and %d (%v)", runRadius, runOuter, pickRadius, pickOuter))
	cxCheck(d, "cards have the same fill", colorDiff(runFill, pickFill) <= 5,
		fmt.Sprintf("fills %v and %v", runFill, pickFill))
	cxCheck(d, "cards have the same border", runHasBorder == pickHasBorder && (!runHasBorder || colorDiff(runBorder, pickBorder) <= 12),
		fmt.Sprintf("borders %v (%v) and %v (%v)", runHasBorder, runBorder, pickHasBorder, pickBorder))
	d.Key("Escape")
	waitPickerGone(d, ed)
	shotRun.kill()
	d.until("shot closed", func() bool { return len(d.Windows("aura-shot")) == 0 })

	// Tooltips: the dock and the panel clock.
	dr := d.Rect(d.Windows("aura-dock")[0])
	red := colorBounds(d.Grab(dr), color.RGBA{255, 0, 0, 255}, 16)
	d.Move(mid(red).X, mid(red).Y)
	dockBox, dockFill, dockText, dockInkH, dockRadius, dockEdge := cxTooltipLook(d, all, "Tip for red")
	clockText := d.word(time.Now().Format("Mon 2 Jan"))
	clockText.point()
	panelBox, panelFill, panelText, panelInkH, panelRadius, panelEdge := cxTooltipLook(d, all, time.Now().Format("Monday"))
	cxCheck(d, "tooltips have the same height", abs(dockBox.Dy()-panelBox.Dy()) <= 1,
		fmt.Sprintf("heights %d and %d (%v %v)", dockBox.Dy(), panelBox.Dy(), dockBox, panelBox))
	cxCheck(d, "tooltips have the same rounded shape", abs(dockRadius-panelRadius) <= 2,
		fmt.Sprintf("radii %d and %d", dockRadius, panelRadius))
	cxCheck(d, "tooltips have the same fill", colorDiff(dockFill, panelFill) <= 12,
		fmt.Sprintf("fills %v and %v", dockFill, panelFill))
	cxCheck(d, "tooltips have the same text colour", colorDiff(dockText, panelText) <= 30,
		fmt.Sprintf("text colours %v and %v", dockText, panelText))
	cxCheck(d, "tooltips have the same text size", abs(dockInkH-panelInkH) <= 1,
		fmt.Sprintf("text heights %d and %d", dockInkH, panelInkH))
	cxCheck(d, "tooltips have the same border", dockEdge.same(panelEdge),
		fmt.Sprintf("borders %+v and %+v", dockEdge, panelEdge))
	cxCheck(d, "tooltip borders match a card's border", runEdge.same(dockEdge) && runEdge.same(panelEdge),
		fmt.Sprintf("card border %+v, dock tooltip %+v, panel tooltip %+v", runEdge, dockEdge, panelEdge))
	d.Move(640, 400)

	// Progress bars: the same bar at a quarter and at half.
	cxAway(d)
	id := cxNotify(d, "Progress title", "Body text here", map[string]dbus.Variant{"value": dbus.MakeVariant(int32(25))}, []string{"default", "Open"}, 8000)
	card := cxNotifyCard(d)
	var p25, p50 float64
	var h25, h50 int
	var fill25, track25, fill50, track50 color.RGBA
	var ok25, ok50 bool
	d.until("the progress bar at a quarter", func() bool {
		p25, h25, fill25, track25, ok25 = cxProgress(d.Grab(all), card)
		return ok25
	})
	cxCloseNotify(id)
	d.until("notify gone", func() bool { return len(d.Windows("aura-notify")) == 0 })
	id = cxNotify(d, "Progress title", "Body text here", map[string]dbus.Variant{"value": dbus.MakeVariant(int32(50))}, []string{"default", "Open"}, 8000)
	card = cxNotifyCard(d)
	d.until("the progress bar at half", func() bool {
		p50, h50, fill50, track50, ok50 = cxProgress(d.Grab(all), card)
		return ok50
	})
	cxCheck(d, "progress bars have the same thickness", h25 == h50 && h25 > 0, fmt.Sprintf("heights %d and %d", h25, h50))
	cxCheck(d, "progress bars have the same colours", colorDiff(fill25, fill50) <= 12 && colorDiff(track25, track50) <= 12,
		fmt.Sprintf("fills %v/%v tracks %v/%v", fill25, fill50, track25, track50))
	cxCheck(d, "progress bars grow with the value", p25 > 0.15 && p25 < 0.35 && p50 > 0.40 && p50 < 0.60 && p50 > p25*1.6 && p50 < p25*2.4,
		fmt.Sprintf("fractions %.3f and %.3f", p25, p50))
	cxCloseNotify(id)
	d.until("notify gone", func() bool { return len(d.Windows("aura-notify")) == 0 })

	// A progress bar in the files window while a large copy is running.
	bigPath := filepath.Join(d.home, "big.bin")
	bigFile, err := os.Create(bigPath)
	d.must(err)
	chunk := make([]byte, 1<<20)
	for i := range chunk {
		chunk[i] = byte(i)
	}
	for i := 0; i < 1024; i++ {
		_, err = bigFile.Write(chunk)
		d.must(err)
	}
	d.must(bigFile.Close())
	filesRun, filesRect = cxOpen(d, "aura-files")
	all = cxScreen(d)
	bigInk, _ := cxWaitWord(d, all, "big.bin")
	d.Click(mid(bigInk).X, mid(bigInk).Y, left)
	d.Key("Control", "c")
	d.Key("Control", "v")
	var pf float64
	var hf int
	var fillF, trackF color.RGBA
	var okF bool
	d.until("the progress bar in files", func() bool {
		pf, hf, fillF, trackF, okF = cxFilesProgress(d, all, filesRect)
		return okF && pf > 0.01
	})
	cxCheck(d, "progress bars in files and a notification have the same thickness", hf == h25 && hf > 0,
		fmt.Sprintf("heights %d in files and %d in a notification", hf, h25))
	cxCheck(d, "progress bars in files and a notification have the same colours",
		colorDiff(fillF, fill25) <= 12 && colorDiff(trackF, track25) <= 12,
		fmt.Sprintf("files fill %v track %v, notification fill %v track %v", fillF, trackF, fill25, track25))
	filesRun.stop()
	d.until("files closed", func() bool { return len(d.Windows("aura-files")) == 0 })
	os.Remove(bigPath)
	os.Remove(filepath.Join(d.home, "big (2).bin"))

}

func cxLargeDiff(a, b *image.RGBA, r image.Rectangle) int {
	r = r.Intersect(a.Rect).Intersect(b.Rect)
	return pixelsDifferent(a.SubImage(r).(*image.RGBA), b.SubImage(r).(*image.RGBA))
}

// Light helpers for controls/light.

func cxPixDiff(c color.RGBA, bg color.RGBA) int {
	d := int(c.R) - int(bg.R)
	if g := int(c.G) - int(bg.G); g > d {
		d = g
	}
	if b := int(c.B) - int(bg.B); b > d {
		d = b
	}
	if d < 0 {
		d = 0
	}
	return d
}

func cxPeaks(p []int) int {
	if len(p) < 12 {
		return 0
	}
	sm := make([]int, len(p))
	for i := range p {
		a, b, c, d := p[i], p[i], p[i], p[i]
		if i > 0 {
			a = p[i-1]
		}
		if i > 1 {
			d = p[i-2]
		}
		if i+1 < len(p) {
			c = p[i+1]
		}
		sm[i] = (a + b + c + d) / 4
	}
	mx := 0
	for _, v := range sm {
		if v > mx {
			mx = v
		}
	}
	if mx < 15 {
		return 0
	}
	var idx []int
	for i := 3; i < len(sm)-3; i++ {
		if sm[i] >= sm[i-1] && sm[i] >= sm[i-2] && sm[i] >= sm[i+1] && sm[i] >= sm[i+2] && sm[i]*10 >= mx*3 {
			if len(idx) > 0 && i-idx[len(idx)-1] < 6 {
				idx[len(idx)-1] = i
			} else {
				idx = append(idx, i)
			}
		}
	}
	return len(idx)
}

type cxSideStat struct {
	rimSum, bandSum float64
	nRim, nBand     int
	peaks           int
	prof            []int
	rim, band       float64
}

func cxSideShape(img *image.RGBA, r image.Rectangle, bg color.RGBA, corner int, side string) cxSideStat {
	var st cxSideStat
	sample := func(x, y int) color.RGBA {
		if !image.Pt(x, y).In(img.Rect) {
			return bg
		}
		return img.RGBAAt(x, y)
	}
	add := func(edge func(int) color.RGBA) {
		st.rimSum += float64(cxPixDiff(edge(1), bg))
		st.nRim++
		for dd := 4; dd <= 16; dd++ {
			st.bandSum += float64(cxPixDiff(edge(dd), bg))
			st.nBand++
		}
		v := 0
		for dd := 18; dd <= 24; dd++ {
			v += cxPixDiff(edge(dd), bg)
		}
		st.prof = append(st.prof, v)
	}
	switch side {
	case "L":
		for y := r.Min.Y + corner; y < r.Max.Y-corner; y += 2 {
			yy := y
			add(func(dd int) color.RGBA { return sample(r.Min.X-dd, yy) })
		}
	case "R":
		for y := r.Min.Y + corner; y < r.Max.Y-corner; y += 2 {
			yy := y
			add(func(dd int) color.RGBA { return sample(r.Max.X+dd, yy) })
		}
	case "T":
		for x := r.Min.X + corner; x < r.Max.X-corner; x += 2 {
			xx := x
			add(func(dd int) color.RGBA { return sample(xx, r.Min.Y-dd) })
		}
	case "B":
		for x := r.Min.X + corner; x < r.Max.X-corner; x += 2 {
			xx := x
			add(func(dd int) color.RGBA { return sample(xx, r.Max.Y+dd) })
		}
	}
	if st.nRim > 0 {
		st.rim = st.rimSum / float64(st.nRim)
	}
	if st.nBand > 0 {
		st.band = st.bandSum / float64(st.nBand)
	}
	st.peaks = cxPeaks(st.prof)
	return st
}

func cxLightShape(img *image.RGBA, r image.Rectangle, bg color.RGBA, corner int, sides ...string) (ratio float64, peaks int, rim float64) {
	var rs, bs float64
	var nr, nb int
	for _, side := range sides {
		st := cxSideShape(img, r, bg, corner, side)
		rs += st.rimSum
		bs += st.bandSum
		nr += st.nRim
		nb += st.nBand
		peaks += st.peaks
	}
	if nr > 0 {
		rim = rs / float64(nr)
	}
	if nb > 0 && rim > 0 {
		ratio = (bs / float64(nb)) / rim
	}
	return
}

func cxAround(r, screen image.Rectangle) image.Rectangle {
	return image.Rect(
		max(screen.Min.X, r.Min.X-100), max(screen.Min.Y, r.Min.Y-100),
		min(screen.Max.X, r.Max.X+100), min(screen.Max.Y, r.Max.Y+100))
}

func cxLightExtent(img *image.RGBA, r image.Rectangle, bg color.RGBA, corner int) int {
	sample := func(x, y int) color.RGBA {
		if !image.Pt(x, y).In(img.Rect) {
			return bg
		}
		return img.RGBAAt(x, y)
	}
	// Rim brightness on the left and bottom sides gives the scale for the tail.
	var rimSum float64
	n := 0
	for y := r.Min.Y + corner; y < r.Max.Y-corner; y += 2 {
		rimSum += float64(cxPixDiff(sample(r.Min.X-1, y), bg))
		n++
	}
	for x := r.Min.X + corner; x < r.Max.X-corner; x += 2 {
		rimSum += float64(cxPixDiff(sample(x, r.Max.Y+1), bg))
		n++
	}
	if n == 0 || rimSum == 0 {
		return 0
	}
	thr := rimSum / float64(n) * 0.04
	if thr < 1 {
		thr = 1
	}
	best := 0
	for y := r.Min.Y + corner; y < r.Max.Y-corner; y++ {
		for dd := 1; dd <= 90; dd++ {
			if float64(cxPixDiff(sample(r.Min.X-dd, y), bg)) >= thr && dd > best {
				best = dd
			}
		}
	}
	for x := r.Min.X + corner; x < r.Max.X-corner; x++ {
		for dd := 1; dd <= 90; dd++ {
			if float64(cxPixDiff(sample(x, r.Max.Y+dd), bg)) >= thr && dd > best {
				best = dd
			}
		}
	}
	return best
}

func cxSamePixels(a, b *image.RGBA) bool {
	if a.Rect != b.Rect || len(a.Pix) != len(b.Pix) {
		return false
	}
	for i := range a.Pix {
		if a.Pix[i] != b.Pix[i] {
			return false
		}
	}
	return true
}

type cxMotion struct {
	changes int
	median  int
	span    float64
}

func cxLightMotion(d *desktop, strip image.Rectangle, bg color.RGBA) cxMotion {
	var m cxMotion
	t0 := time.Now()
	var prev *image.RGBA
	var times []int64
	var vals []float64
	for time.Since(t0) < 1200*time.Millisecond {
		img := d.Grab(strip)
		sum, n := 0, 0
		for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
			for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
				sum += cxPixDiff(img.RGBAAt(x, y), bg)
				n++
			}
		}
		if n > 0 {
			vals = append(vals, float64(sum)/float64(n))
		}
		if prev != nil && !cxSamePixels(prev, img) {
			times = append(times, time.Since(t0).Milliseconds())
		}
		prev = img
		time.Sleep(12 * time.Millisecond)
	}
	m.changes = len(times)
	if len(times) > 1 {
		ivs := make([]int, 0, len(times)-1)
		for i := 1; i < len(times); i++ {
			ivs = append(ivs, int(times[i]-times[i-1]))
		}
		sort.Ints(ivs)
		m.median = ivs[len(ivs)/2]
	}
	if len(vals) > 0 {
		minv, maxv, sum := vals[0], vals[0], 0.0
		for _, v := range vals {
			if v < minv {
				minv = v
			}
			if v > maxv {
				maxv = v
			}
			sum += v
		}
		avg := sum / float64(len(vals))
		if avg < 1 {
			avg = 1
		}
		m.span = (maxv - minv) / avg
	}
	return m
}

func cxChosenRect(d *desktop, w xproto.Window) image.Rectangle {
	r := d.Rect(w)
	fe := d.X.Prop32(w, "_NET_FRAME_EXTENTS")
	if len(fe) == 4 {
		r = image.Rect(r.Min.X-int(fe[0]), r.Min.Y-int(fe[2]),
			r.Max.X+int(fe[1]), r.Max.Y+int(fe[3]))
	}
	return r
}

func cxNotifyWithLight(d *desktop, timeout int32) (uint32, image.Rectangle) {
	d.Helper()
	id := cxNotify(d, "Light title", "Light body", nil, nil, timeout)
	d.until("a notification shows with its light", func() bool {
		return len(d.Windows("aura-notify")) >= 2
	})
	return id, cxNotifyCard(d)
}

func cxCloseNotifyAndWait(d *desktop, id uint32) {
	d.Helper()
	cxCloseNotify(id)
	d.until("the notification is gone", func() bool { return len(d.Windows("aura-notify")) == 0 })
}

func cxLaunchChoice(d *desktop, wall color.RGBA) *shotRun {
	d.Helper()
	d.Move(100, 700)
	run := launchShot(d)
	d.until("the screenshot choice shows", func() bool {
		if len(d.Windows("aura-shot")) == 0 {
			return false
		}
		p := d.Grab(image.Rect(4, 780, 5, 781)).RGBAAt(4, 780)
		return colorDiff(p, wall) > 3
	})
	return run
}

func cxCloseChoice(d *desktop, run *shotRun) {
	d.Helper()
	run.kill()
	d.Key("Escape")
	d.until("the screenshot choice is gone", func() bool { return len(d.Windows("aura-shot")) == 0 })
}

func cxWaitShotLight(d *desktop, chosen image.Rectangle, bg color.RGBA) {
	d.Helper()
	d.until("the light around the chosen window shows", func() bool {
		img := d.Grab(image.Rect(mid(chosen).X-4, chosen.Max.Y+2, mid(chosen).X+4, chosen.Max.Y+16))
		return cxPixDiff(img.RGBAAt(mid(chosen).X, chosen.Max.Y+8), bg) > 4
	})
}

func cxLightSamples(d *desktop, r image.Rectangle, bg color.RGBA, corner int, screen image.Rectangle, sides []string, n int) (ratio float64, peaks int) {
	d.Helper()
	var rs []float64
	var ps []int
	for i := 0; i < n; i++ {
		img := d.Grab(cxAround(r, screen))
		a, p, _ := cxLightShape(img, r, bg, corner, sides...)
		if a > 0 {
			rs = append(rs, a)
		}
		ps = append(ps, p)
		if i+1 < n {
			time.Sleep(160 * time.Millisecond)
		}
	}
	if len(rs) > 0 {
		sort.Float64s(rs)
		ratio = rs[len(rs)/2]
	}
	if len(ps) > 0 {
		sort.Ints(ps)
		peaks = ps[len(ps)/2]
	}
	return
}

func cxMaxExtent(d *desktop, r image.Rectangle, bg color.RGBA, corner int, screen image.Rectangle, n int) int {
	d.Helper()
	best := 0
	for i := 0; i < n; i++ {
		img := d.Grab(cxAround(r, screen))
		if e := cxLightExtent(img, r, bg, corner); e > best {
			best = e
		}
		if i+1 < n {
			time.Sleep(140 * time.Millisecond)
		}
	}
	return best
}

func cxWait(d *desktop, timeout time.Duration, ok func() bool) bool {
	d.Helper()
	for end := time.Now().Add(timeout); ; time.Sleep(50 * time.Millisecond) {
		if ok() {
			return true
		}
		if time.Now().After(end) {
			return false
		}
	}
}

func cxNotifyCards(d *desktop, n int) []image.Rectangle {
	d.Helper()
	d.until("the notification cards and their lights", func() bool {
		return len(d.Windows("aura-notify")) >= 2*n
	})
	var rects []image.Rectangle
	minArea := 0
	for _, w := range d.Windows("aura-notify") {
		r := d.Rect(w)
		if r.Empty() {
			continue
		}
		rects = append(rects, r)
		a := r.Dx() * r.Dy()
		if minArea == 0 || a < minArea {
			minArea = a
		}
	}
	var cards []image.Rectangle
	for _, r := range rects {
		if r.Dx()*r.Dy() < 2*minArea {
			cards = append(cards, r)
		}
	}
	sort.Slice(cards, func(i, j int) bool { return cards[i].Min.Y < cards[j].Min.Y })
	return cards
}

// spec: controls/light
func TestWindowLight(t *testing.T) {
	d := start(t)
	startCompositor(d)
	d.setConfig("theme", "aura_look", "accent")
	d.setConfig("theme", "aura_shape", "cloud")
	d.setConfig("notify", "aura", "true")
	scr := cxScreen(d)
	wall := d.Grab(image.Rect(4, 780, 5, 781)).RGBAAt(4, 780)

	s := &screen{T: t, x: d.X}
	w, _, _ := d.X.Normal("test", "green", image.Pt(300, 220), image.Pt(50, 50), nil, 0)
	xproto.MapWindow(d.X.Conn, w)
	d.X.Sync()
	s.until("the test window is active", s.isActive(w))
	paintGreen(d, w)
	d.until("the test window is green", func() bool {
		r := d.Rect(w)
		c := d.Grab(r).RGBAAt(mid(r).X, mid(r).Y)
		return int(c.G) > 100 && int(c.G) > int(c.R)+30
	})
	gr := d.Rect(w)
	chosen := cxChosenRect(d, w)

	// Shape of the light around a notification and around the screenshot choice, in both shapes.
	d.step("When the theme says cloud, the light around a window is clouds; when it says rays, it is rays.")
	checkShape := func(what, shape string, ratio float64, peaks int) {
		if shape == "cloud" {
			cxCheck(d, what+" is a cloud in "+shape, ratio > 0.55,
				fmt.Sprintf("band-to-rim %.2f, beams %d, want continuous band without rays", ratio, peaks))
		} else {
			cxCheck(d, what+" is rays in "+shape, ratio < 0.50 && peaks >= 4,
				fmt.Sprintf("band-to-rim %.2f, beams %d, want dark gaps and a bright rim", ratio, peaks))
		}
	}
	for _, shape := range []string{"cloud", "rays"} {
		d.setConfig("theme", "aura_shape", shape)
		id, card := cxNotifyWithLight(d, 15000)
		d.until("the notification light is visible", func() bool {
			return cxLightExtent(d.Grab(cxAround(card, scr)), card, wall, 16) > 12
		})
		ratio, peaks := cxLightSamples(d, card, wall, 16, scr, []string{"L", "B"}, 4)
		checkShape("the light of a notification", shape, ratio, peaks)
		cxCloseNotifyAndWait(d, id)

		run := cxLaunchChoice(d, wall)
		d.Move(mid(gr).X, mid(gr).Y)
		bgDark := d.Grab(image.Rect(4, 780, 5, 781)).RGBAAt(4, 780)
		cxWaitShotLight(d, chosen, bgDark)
		ratio, peaks = cxLightSamples(d, chosen, bgDark, 8, scr, []string{"L", "B"}, 4)
		checkShape("the light of the screenshot choice", shape, ratio, peaks)
		cxCloseChoice(d, run)
	}

	// Reach and motion of notification and screenshot choice.
	d.step("When a notification or the choice of a screenshot shows, the light around it has the same reach and motion.")
	for _, shape := range []string{"cloud", "rays"} {
		d.setConfig("theme", "aura_shape", shape)
		id, card := cxNotifyWithLight(d, 15000)
		bg := wall
		d.until("the notification light reaches out", func() bool {
			return cxLightExtent(d.Grab(cxAround(card, scr)), card, bg, 16) > 15
		})
		extN := cxMaxExtent(d, card, bg, 16, scr, 5)
		motN := cxLightMotion(d, image.Rect(mid(card).X-14, card.Max.Y+6, mid(card).X+14, card.Max.Y+16), bg)
		cxCloseNotifyAndWait(d, id)

		run := cxLaunchChoice(d, wall)
		bgDark := d.Grab(image.Rect(4, 780, 5, 781)).RGBAAt(4, 780)
		d.Move(mid(gr).X, mid(gr).Y)
		cxWaitShotLight(d, chosen, bgDark)
		extS := cxMaxExtent(d, chosen, bgDark, 8, scr, 5)
		motS := cxLightMotion(d, image.Rect(mid(chosen).X-14, chosen.Max.Y+6, mid(chosen).X+14, chosen.Max.Y+16), bgDark)
		cxCloseChoice(d, run)

		cxCheck(d, "a notification and the screenshot choice have the same reach in "+shape,
			abs(extN-extS) <= 3, fmt.Sprintf("reach %d px and %d px", extN, extS))
		sameMotion := motN.changes >= 8 && motS.changes >= 8 &&
			abs(motN.median-motS.median) <= 15 &&
			motN.span > 0.02 && motS.span > 0.02 &&
			float64(motN.changes)/float64(max(1, motS.changes)) > 0.6 &&
			float64(motN.changes)/float64(max(1, motS.changes)) < 1.7
		cxCheck(d, "a notification and the screenshot choice move alike in "+shape, sameMotion,
			fmt.Sprintf("notify changes %d median %d ms span %.2f; shot changes %d median %d ms span %.2f",
				motN.changes, motN.median, motN.span, motS.changes, motS.median, motS.span))
	}

	// A window touching the edge of the screen.
	d.step("When a lit window touches an edge of the screen, the light stays on the screen and fills the inside of the window.")
	d.setConfig("theme", "aura_shape", "cloud")
	d.X.Move(w, image.Rect(0, 250, 300, 470))
	d.X.Sync()
	var edgeChosen image.Rectangle
	d.until("the test window touches the edge of the screen", func() bool {
		edgeChosen = cxChosenRect(d, w)
		return edgeChosen.Min.X <= 0
	})
	edgeGr := d.Rect(w)
	run := cxLaunchChoice(d, wall)
	bgDark := d.Grab(image.Rect(4, 780, 5, 781)).RGBAAt(4, 780)
	region := image.Rect(0, max(0, edgeChosen.Min.Y-20), min(scr.Max.X, edgeChosen.Max.X+80), min(scr.Max.Y, edgeChosen.Max.Y+80))
	edgeBase := d.Grab(region)
	d.Move(mid(edgeGr).X, mid(edgeGr).Y)
	cxWaitShotLight(d, edgeChosen, bgDark)
	edgeLit := d.Grab(region)
	row := mid(edgeGr).Y
	depthLeft, depthRight := 0, 0
	for x := edgeChosen.Min.X; x < edgeChosen.Min.X+120; x++ {
		if colorDiff(edgeLit.RGBAAt(x, row), edgeBase.RGBAAt(x, row)) > 12 {
			depthLeft = x - edgeChosen.Min.X + 1
		}
	}
	for x := edgeChosen.Max.X - 1; x > edgeChosen.Max.X-120; x-- {
		if colorDiff(edgeLit.RGBAAt(x, row), edgeBase.RGBAAt(x, row)) > 12 {
			depthRight = edgeChosen.Max.X - x
		}
	}
	edgeBright := colorDiff(edgeLit.RGBAAt(edgeChosen.Min.X+2, row), edgeBase.RGBAAt(edgeChosen.Min.X+2, row))
	outsideRight := colorDiff(edgeLit.RGBAAt(edgeChosen.Max.X+8, row), edgeBase.RGBAAt(edgeChosen.Max.X+8, row))
	cxCheck(d, "the light fills the inside of a window at the edge of the screen",
		depthLeft >= 30 && depthLeft > depthRight+8 && edgeBright > 20,
		fmt.Sprintf("lit depth %d px at the edge vs %d px inside the far side, edge brightness %d", depthLeft, depthRight, edgeBright))
	cxCheck(d, "the light stays on the screen around a window at the edge of the screen",
		outsideRight > 4, fmt.Sprintf("brightness %d outside the far side of the window", outsideRight))
	cxCloseChoice(d, run)
	// Put the window back where it was.
	d.X.Move(w, image.Rect(chosen.Min.X, chosen.Min.Y, chosen.Min.X+gr.Dx(), chosen.Min.Y+gr.Dy()))
	d.X.Sync()
	d.until("the test window is back in place", func() bool {
		r := cxChosenRect(d, w)
		return abs(r.Min.X-chosen.Min.X) <= 2 && abs(r.Min.Y-chosen.Min.Y) <= 2
	})
	gr = d.Rect(w)
	chosen = cxChosenRect(d, w)

	// Two open notifications and an open choice follow a theme change.
	d.step("When the theme changes, the light around every open lit window changes with it.")
	d.setConfig("theme", "aura_shape", "cloud")
	id1 := cxNotify(d, "Light one", "First body", nil, nil, 20000)
	id2 := cxNotify(d, "Light two", "Second body", nil, nil, 20000)
	cards := cxNotifyCards(d, 2)
	if len(cards) < 2 {
		d.fail("two notification cards", fmt.Sprint(cards))
	}
	top, bottom := cards[0], cards[len(cards)-1]
	beforeTop, pkTop := cxLightSamples(d, top, wall, 16, scr, []string{"T"}, 4)
	beforeBottom, pkBottom := cxLightSamples(d, bottom, wall, 16, scr, []string{"B"}, 4)
	d.setConfig("theme", "aura_shape", "rays")
	changed := cxWait(d, 3*time.Second, func() bool {
		img := d.Grab(scr)
		a, pa, _ := cxLightShape(img, top, wall, 16, "T")
		b, pb, _ := cxLightShape(img, bottom, wall, 16, "B")
		return a > 0 && b > 0 && a < 0.50 && b < 0.50 && pa >= 5 && pb >= 5
	})
	afterTop, apkTop := cxLightSamples(d, top, wall, 16, scr, []string{"T"}, 3)
	afterBottom, apkBottom := cxLightSamples(d, bottom, wall, 16, scr, []string{"B"}, 3)
	cxCheck(d, "an open notification light changes from clouds to rays with the theme",
		changed && beforeTop > 0.55 && afterTop < 0.50 && apkTop >= 5 && afterTop < beforeTop-0.08,
		fmt.Sprintf("band-to-rim %.2f -> %.2f, beams %d -> %d", beforeTop, afterTop, pkTop, apkTop))
	cxCheck(d, "every open notification light changes with the theme",
		changed && beforeBottom > 0.55 && afterBottom < 0.50 && apkBottom >= 5 && afterBottom < beforeBottom-0.08,
		fmt.Sprintf("band-to-rim %.2f -> %.2f, beams %d -> %d", beforeBottom, afterBottom, pkBottom, apkBottom))
	cxCloseNotify(id1)
	cxCloseNotify(id2)
	d.until("the notifications are gone", func() bool { return len(d.Windows("aura-notify")) == 0 })

	// The choice of a screenshot that is open also follows the theme.
	d.setConfig("theme", "aura_shape", "cloud")
	run = cxLaunchChoice(d, wall)
	bgDark = d.Grab(image.Rect(4, 780, 5, 781)).RGBAAt(4, 780)
	d.Move(mid(gr).X, mid(gr).Y)
	cxWaitShotLight(d, chosen, bgDark)
	shotBefore, spkBefore := cxLightSamples(d, chosen, bgDark, 8, scr, []string{"L", "B"}, 3)
	d.setConfig("theme", "aura_shape", "rays")
	shotChanged := cxWait(d, 3*time.Second, func() bool {
		a, p, _ := cxLightShape(d.Grab(cxAround(chosen, scr)), chosen, bgDark, 8, "L", "B")
		return a > 0 && a < 0.50 && p >= 5
	})
	shotAfter, spkAfter := cxLightSamples(d, chosen, bgDark, 8, scr, []string{"L", "B"}, 3)
	cxCheck(d, "an open screenshot choice light changes with the theme",
		shotChanged && shotBefore > 0.55 && shotAfter < 0.50 && spkAfter >= 5 && shotAfter < shotBefore-0.08,
		fmt.Sprintf("band-to-rim %.2f -> %.2f, beams %d -> %d", shotBefore, shotAfter, spkBefore, spkAfter))
	cxCloseChoice(d, run)

	// Notification light off.
	d.step("When the light of notifications is off, no notification has a light.")
	d.setConfig("theme", "aura_shape", "cloud")
	d.setConfig("notify", "aura", "false")
	id := cxNotify(d, "Light off", "No light here", nil, nil, 10000)
	d.until("the notification without a light shows", func() bool {
		return len(d.Windows("aura-notify")) > 0
	})
	card := cxNotifyCard(d)
	// Give a wrong light a moment to appear, then check the card stands alone.
	time.Sleep(300 * time.Millisecond)
	nwin := len(d.Windows("aura-notify"))
	img := d.Grab(cxAround(card, scr))
	lightPix := 0
	for y := card.Min.Y + 16; y < card.Max.Y-16; y++ {
		for dd := 2; dd <= 20; dd++ {
			x := card.Min.X - dd
			if cxPixDiff(img.RGBAAt(x, y), wall) > 5 {
				lightPix++
			}
		}
	}
	cxCheck(d, "a notification has no light when the notification light is off",
		nwin == 1 && lightPix == 0, fmt.Sprintf("%d windows, %d lit pixels beside the card", nwin, lightPix))
	cxCloseNotifyAndWait(d, id)
	d.setConfig("notify", "aura", "true")
}
