package view

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"path/filepath"
	"strings"
	"time"

	"github.com/unra73d/x11-aura-go/internal/pic"
	"github.com/unra73d/x11-aura-go/internal/pix"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"golang.org/x/image/draw"
)

// The window has two layers, and the light is between them: below is the picture, above are the controls.

func (w *window) draw() {
	if !w.redraw || w.size.X < 1 || w.size.Y < 1 {
		return
	}
	r := w.place()
	if w.newBelow || w.below == nil || w.below.Rect.Max != w.size {
		w.drawBelow(r)
	}
	w.drawAbove()
	w.redraw, w.newBelow = false, false
	w.x.Put(w.win, w.gc, w.compose(image.Rectangle{Max: w.size}, r))
}

// dark is the colour around the picture.
func (w *window) dark() color.RGBA {
	b := w.Background
	return color.RGBA{R: b.R / 2, G: b.G / 2, B: b.B / 2, A: 0xff}
}

func (w *window) drawBelow(r image.Rectangle) {
	if w.below == nil || w.below.Rect.Max != w.size {
		w.below = image.NewRGBA(image.Rectangle{Max: w.size})
	}
	draw.Draw(w.below, w.below.Rect, image.NewUniform(w.dark()), image.Point{}, draw.Src)
	if w.pic == nil {
		return
	}
	if !w.pic.Opaque {
		checker(w.below, r)
	}
	w.pic.Draw(w.below, r)
}

// checker shows where a picture is transparent.
func checker(img *image.RGBA, r image.Rectangle) {
	const size = 10
	in := r.Intersect(img.Rect)
	for y := in.Min.Y; y < in.Max.Y; y++ {
		for x := in.Min.X; x < in.Max.X; {
			next := min(in.Max.X, x+size-(x-r.Min.X)%size)
			v := uint8(0x3a)
			if ((x-r.Min.X)/size+(y-r.Min.Y)/size)%2 == 0 {
				v = 0x46
			}
			pix.Fill(img.Pix[img.PixOffset(x, y):][:4*(next-x)], color.NRGBA{R: v, G: v, B: v, A: 255})
			x = next
		}
	}
}

// around are the places where the light can be.
func (w *window) around(r image.Rectangle) (list []image.Rectangle) {
	if w.pic == nil {
		return nil
	}
	o := r.Inset(-reach)
	for _, s := range []image.Rectangle{
		image.Rect(o.Min.X, o.Min.Y, o.Max.X, r.Min.Y), image.Rect(o.Min.X, r.Max.Y, o.Max.X, o.Max.Y),
		image.Rect(o.Min.X, r.Min.Y, r.Min.X, r.Max.Y), image.Rect(r.Max.X, r.Min.Y, o.Max.X, r.Max.Y),
	} {
		if s = s.Intersect(image.Rectangle{Max: w.size}); !s.Empty() {
			list = append(list, s)
		}
	}
	return list
}

// compose makes a part of the window from the layers.
func (w *window) compose(part, r image.Rectangle) *image.RGBA {
	img := image.NewRGBA(part)
	draw.Draw(img, part, w.below, part.Min, draw.Src)
	if w.pic != nil {
		w.ring.Size = r.Size()
		w.ring.Set(w.phase, .9, glow*min(1, float64(time.Since(w.born))/float64(dawn)))
		for _, s := range w.around(r) {
			if s = s.Intersect(part); !s.Empty() {
				w.ring.Draw(img.SubImage(s).(*image.RGBA), r.Min)
			}
		}
	}
	pix.Draw(img, part, w.above, part.Min)
	return img
}

// tick moves the light. Nothing wakes up when it rests.
func (w *window) tick() {
	now := time.Now()
	w.phase += min(.2, now.Sub(w.last).Seconds()) * calm
	w.last = now
	if w.said != "" && now.After(w.saidUntil) {
		w.said, w.redraw = "", true
	}
	if w.full && !w.bare && now.Sub(w.seen) > idle {
		w.bare, w.redraw = true, true
	}
	if now.Sub(w.seen) < awake {
		w.beat.Reset(pulse)
	}
	if w.redraw || w.above == nil || w.below == nil {
		return // all of it comes
	}
	r := w.place()
	for _, s := range w.around(r) {
		w.x.PutAt(w.win, w.gc, w.compose(s, r), s.Min)
	}
}

// --- the controls ---

const (
	iconBack  = `<path d="M15 5l-7 7 7 7"/>`
	iconNext  = `<path d="M9 5l7 7-7 7"/>`
	iconLess  = `<path d="M5 12h14"/>`
	iconMore  = `<path d="M5 12h14M12 5v14"/>`
	iconFit   = `<path d="M4 9V4h5M15 4h5v5M20 15v5h-5M9 20H4v-5"/><path d="M9 9h6v6H9z"/>`
	iconTurn  = `<path d="M19 12a7 7 0 1 1-2.5-5.4L19 9M19 4v5h-5"/>`
	iconCopy  = `<path d="M9 9h11v11H9zM5 15H4V4h11v1"/>`
	iconTrash = `<path d="M4 7h16M9 7V4h6v3M6 7l1 13h10l1-13M10 11v5M14 11v5"/>`
	iconFull  = `<path d="M14 4h6v6M20 4l-7 7M10 20H4v-6M4 20l7-7"/>`
)

func (w *window) icon(img *image.RGBA, path string, at image.Point, size int, c color.NRGBA) {
	svg := fmt.Sprintf(`<svg viewBox="0 0 24 24" fill="none" stroke="#%02x%02x%02x" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">%s</svg>`, c.R, c.G, c.B, path)
	if i, err := ui.DrawSVG(strings.NewReader(svg), size); err == nil {
		p := at.Sub(image.Pt(size/2, size/2))
		pix.Draw(img, i.Rect.Add(p), i, image.Point{})
	}
}

func (w *window) drawAbove() {
	img := w.Begin(w.size)
	w.above = img
	if w.pic == nil && w.err != "" {
		s := w.stage()
		lines := w.Thin.Wrap(w.err, 15, max(100, s.Dx()-160), 4)
		for i, l := range lines {
			w.Thin.Center(img, l, (s.Min.X+s.Max.X)/2, (s.Min.Y+s.Max.Y)/2+(2*i-len(lines)+1)*11, 15, s.Dx(), ui.Fade(w.Text, 0xc0))
		}
	}
	if !w.bare {
		w.drawHead(img)
		w.drawStrip(img)
		if len(w.list) > 1 {
			s := w.stage()
			y := (s.Min.Y + s.Max.Y) / 2
			w.arrow(img, image.Pt(38, y), iconBack, func() { w.move(-1) })
			w.arrow(img, image.Pt(w.size.X-38, y), iconNext, func() { w.move(1) })
		}
	}
	if w.said != "" {
		n := w.Bold.Width(w.said, 14) + 36
		y := w.size.Y - stripH - 34
		r := image.Rect((w.size.X-n)/2, y-18, (w.size.X+n)/2, y+18)
		ui.Bordered(img, r, 18, ui.Fade(w.Background, 0xf0), w.Text)
		w.Bold.Center(img, w.said, w.size.X/2, y, 14, n, w.Text)
	}
}

func (w *window) arrow(img *image.RGBA, at image.Point, icon string, do func()) {
	r := image.Rectangle{Min: at, Max: at}.Inset(-24)
	c, ink := ui.Fade(w.Background, 0x90), ui.Fade(w.Text, 0xff)
	if w.Spot(r, do) {
		c = ui.Fade(w.Background, 0xf0)
		ink = ui.Bright(w.Text)
	}
	ui.Bordered(img, r, 24, c, w.Text)
	w.icon(img, icon, at, 26, ink)
}

func (w *window) drawHead(img *image.RGBA) {
	ui.RoundRect(img, image.Rect(0, 0, w.size.X, headH), 0, ui.Fade(w.Background, 0xc8))
	x := w.size.X - 12
	for _, b := range []struct {
		icon string
		do   func()
	}{
		{iconFull, w.fullScreen}, {iconTrash, w.trash}, {iconCopy, w.copy}, {iconTurn, func() { w.turn(true) }},
		{iconFit, func() { w.whole(w.center()) }}, {iconMore, func() { w.zoomTo(w.zoom*1.2, w.center()) }}, {iconLess, func() { w.zoomTo(w.zoom/1.2, w.center()) }},
	} {
		r := image.Rect(x-34, 7, x, 41)
		if w.Spot(r, b.do) {
			ui.RoundRect(img, r, 8, w.Highlight)
		}
		w.icon(img, b.icon, image.Pt(x-17, 24), 20, w.Text)
		x -= 38
	}
	info := w.info()
	x -= 12 + w.Thin.Width(info, 13)
	w.Thin.Left(img, info, x, headH/2, 13, ui.Fade(w.Text, 0xa0))
	if len(w.list) > 0 {
		w.Bold.Left(img, w.Bold.Clip(filepath.Base(w.list[w.cur]), 15, x-32), 16, headH/2, 15, w.Text)
	}
}

func (w *window) drawStrip(img *image.RGBA) {
	area := image.Rect(0, w.size.Y-stripH, w.size.X, w.size.Y)
	ui.RoundRect(img, area, 0, ui.Fade(w.Background, 0xc8))
	const cell = thumb + gap
	n := len(w.list)
	from := -(w.size.X - n*cell) / 2 // all of them in the middle, if there is room
	if n*cell > w.size.X {
		want := w.cur*cell + cell/2 - w.size.X/2
		most := n*cell - w.size.X
		from = min(max(want+w.slide, 0), most)
		w.slide = from - min(max(want, 0), most)
	}
	y := area.Min.Y + (stripH-thumb)/2
	for i := max(0, from/cell); i < n && i*cell-from < w.size.X; i++ {
		r := image.Rect(0, 0, thumb, thumb).Add(image.Pt(i*cell-from+gap/2, y))
		hover := w.Spot(r.Inset(-gap/2), func() {
			w.ahead = 1
			if i < w.cur {
				w.ahead = -1
			}
			w.show(i)
		})
		t, known := w.thumbs[w.list[i]]
		if !known {
			w.make(w.list[i])
		}
		if i == w.cur {
			ui.RoundRect(img, r.Inset(-3), 10, w.Text)
			ui.RoundRect(img, r, 8, color.NRGBA(w.dark()))
		} else {
			ui.RoundRect(img, r, 8, w.Highlight)
		}
		if t == nil {
			continue
		}
		pix.Draw(img, r, t, image.Point{})
		if i != w.cur && !hover {
			ui.RoundRect(img, r, 8, ui.Fade(color.NRGBA(w.dark()), 0x48))
		}
	}
}

// make reads a small picture for the strip. The next ones are asked for when it is drawn again.
func (w *window) make(path string) {
	if w.making >= 4 {
		return
	}
	w.making++
	w.thumbs[path] = nil
	go func() {
		t, err := pic.Thumb(path, thumb)
		if err == nil {
			round(t, 8)
		}
		w.posts <- func() {
			w.making--
			w.thumbs[path], w.redraw = t, true
		}
	}()
}

// round takes away the corners.
func round(img *image.RGBA, rad float64) {
	n := float64(img.Rect.Dx())
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			dx := max(rad-float64(x)-.5, float64(x)+.5-n+rad)
			dy := max(rad-float64(y)-.5, float64(y)+.5-n+rad)
			if dx <= 0 || dy <= 0 {
				continue
			}
			keep := min(1, max(0, rad+.5-math.Hypot(dx, dy)))
			p := img.Pix[img.PixOffset(x, y):][:4]
			for i := range p {
				p[i] = uint8(float64(p[i]) * keep)
			}
		}
	}
}
