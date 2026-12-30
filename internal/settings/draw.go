package settings

import (
	"image"
	"image/color"
	"strconv"

	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"github.com/unra73d/x11-aura-go/internal/widget"
)

// view is the part of the window where the rows are.
func (w *window) view() image.Rectangle { return image.Rect(navW, headH, w.size.X, w.size.Y) }

// pageRect is where the rows go from left to right.
func (w *window) pageRect() image.Rectangle {
	v := w.view()
	width := min(pageW, v.Dx()-2*margin)
	x := v.Min.X + (v.Dx()-width)/2
	return image.Rect(x, v.Min.Y, x+width, v.Max.Y)
}

func (w *window) height() (h int) {
	for _, r := range w.rows {
		h += r.h
	}
	return h + 24
}

func (w *window) draw() {
	w.dirty = false
	img := w.Begin(w.size)
	ui.RoundRect(img, img.Rect, 0, w.Background)
	v, p := w.view(), w.pageRect()
	end := v.Max.Y
	if w.trial.before != "" {
		end -= 70
	}
	w.scroll = max(0, min(w.scroll, w.height()-(end-v.Min.Y)))

	part := img.SubImage(v).(*image.RGBA)
	w.places, w.controls = make([]image.Rectangle, len(w.rows)), make([]image.Rectangle, len(w.rows))
	y := v.Min.Y - w.scroll
	inCard := false
	for i, r := range w.rows {
		at := image.Rect(p.Min.X, y, p.Max.X, y+r.h)
		w.places[i] = at
		y += r.h
		if card := r.reacts(); card && !inCard {
			h := 0
			for _, n := range w.rows[i:] {
				if !n.reacts() {
					break
				}
				h += n.h
			}
			ui.RoundRect(part, image.Rect(at.Min.X, at.Min.Y, at.Max.X, at.Min.Y+h), 12, ui.Fade(w.Text, 0x0c))
		}
		if at.Overlaps(v) {
			w.drawRow(part, i, r, at, inCard && r.reacts())
		}
		inCard = r.reacts()
	}
	if w.dragged != nil {
		w.drawDragged(part)
	}
	if len(w.rows) == 0 {
		w.Thin.Left(img, "Nothing was found", p.Min.X, v.Min.Y+30, textPx, ui.Fade(w.Text, 0x90))
	}
	w.ClipSpots(0, v)
	if h := w.height(); h > v.Dy() {
		w.bar(img, image.Rect(v.Max.X-8, v.Min.Y+4, v.Max.X-4, end-4), w.scroll, end-v.Min.Y, h)
	}

	title := w.pages[w.page].name
	if len(w.search.Text) > 0 {
		title = "Search"
	}
	w.Bold.Left(img, title, p.Min.X, 36, 22, w.Text)
	w.drawNav(img)
	w.drawTrial(img)
	if w.popup != nil {
		w.ClipSpots(0, image.Rectangle{}) // what is behind does not react
		w.popup.draw(w, img)
	}
	w.drawSaid(img)
	w.x.Put(w.win, w.gc, img)
}

// navView is the part of the sidebar where the pages are.
func (w *window) navView() image.Rectangle {
	h := max(0, w.size.Y-navTop-navFoot)
	return image.Rect(0, navTop, navW, navTop+h)
}

func (w *window) navHeight() int { return len(w.pages) * navRowH }

// navRow is where page i is drawn, as the sidebar is scrolled now.
func (w *window) navRow(i int) image.Rectangle {
	y := navTop - w.navScroll + i*navRowH
	return image.Rect(12, y, navW-12, y+navRowH-3)
}

func (w *window) clampNav() {
	w.navScroll = max(0, min(w.navScroll, w.navHeight()-w.navView().Dy()))
}

func (w *window) scrollNav(by int) {
	w.navScroll += by
	w.clampNav()
}

// keepNavSeen scrolls the sidebar so that the chosen page is visible.
func (w *window) keepNavSeen() {
	v := w.navView()
	y, h := w.page*navRowH, navRowH-3
	margin := min(10, max(0, (v.Dy()-h)/2))
	w.navScroll = max(min(w.navScroll, y-margin), y+h-v.Dy()+margin)
	w.clampNav()
}

func (w *window) overNav(p image.Point) bool {
	return p.In(image.Rect(0, 0, navW, w.size.Y))
}

func (w *window) drawNav(img *image.RGBA) {
	ui.RoundRect(img, image.Rect(0, 0, navW, w.size.Y), 0, ui.Fade(w.Text, 0x0c))
	w.drawField(img, image.Rect(12, 14, navW-12, 50), &w.search, "Search")
	v := w.navView()
	w.clampNav()
	part := img.SubImage(v).(*image.RGBA)
	from := w.Count()
	for i, p := range w.pages {
		r := w.navRow(i)
		if !r.Overlaps(v) {
			continue
		}
		hover := w.Spot(r, func() { w.open(i) })
		if i == w.page && len(w.search.Text) == 0 {
			ui.RoundRect(part, r, 8, w.Highlight)
			ui.RoundRect(part, image.Rect(r.Min.X, r.Min.Y+9, r.Min.X+3, r.Max.Y-9), 1.5, w.Accent)
		} else if hover {
			ui.RoundRect(part, r, 8, ui.Fade(w.Highlight, w.Highlight.A/2))
		}
		w.Thin.Left(part, p.name, r.Min.X+16, (r.Min.Y+r.Max.Y)/2, textPx, w.Text)
	}
	w.ClipSpots(from, v)
	if h := w.navHeight(); v.Dy() > 0 && h > v.Dy() {
		w.bar(img, image.Rect(navW-8, v.Min.Y+4, navW-4, v.Max.Y-4), w.navScroll, v.Dy(), h)
	}
}

// drawSaid shows the last message at the bottom.
func (w *window) drawSaid(img *image.RGBA) {
	if w.said == "" {
		return
	}
	text := w.Thin.Clip(w.said, 14, w.size.X-120)
	width := w.Thin.Width(text, 14) + 40
	y := w.size.Y - 60
	if w.trial.before != "" {
		y -= 66
	}
	r := image.Rect((w.size.X-width)/2, y, (w.size.X+width)/2, y+40)
	line, c := ui.Fade(w.Text, 0x60), w.Text
	if w.bad {
		line, c = ui.Red, ui.Red
	}
	ui.RoundRect(img, r.Inset(-1), 21, line)
	ui.RoundRect(img, r, 20, mixed(w.Background, w.Text, 0x14))
	w.Thin.Left(img, text, r.Min.X+20, y+20, 14, c)
}

func (w *window) drawField(img *image.RGBA, r image.Rectangle, f *ui.Field, hint string) {
	ui.RoundRect(img, r, 8, ui.Fade(w.Highlight, w.Highlight.A/2))
	in := image.Rect(r.Min.X+12, r.Min.Y, r.Max.X-10, r.Max.Y)
	cursor := w.Accent
	if len(f.Text) == 0 && hint != "" {
		w.Thin.Left(img, hint, in.Min.X+6, (r.Min.Y+r.Max.Y)/2, 14, ui.Fade(w.Text, 0x80))
		if f == &w.search { // it is not what the keys are for
			cursor.A = 0
		}
	}
	f.Draw(img, w.Thin, in, textPx, w.Text, cursor)
}

func (w *window) drawRow(img *image.RGBA, i int, r row, at image.Rectangle, line bool) {
	mid := (at.Min.Y + at.Max.Y) / 2
	dim := ui.Fade(w.Text, 0x90)
	switch r.kind {
	case heading:
		w.Bold.Left(img, r.label, at.Min.X+4, at.Max.Y-16, textPx, w.Text)
		if r.help != "" {
			w.Thin.Left(img, r.help, at.Min.X+16+w.Bold.Width(r.label, textPx), at.Max.Y-16, helpPx, dim)
		}
		return
	case presets:
		cols := presetCols(at.Dx())
		width := (at.Dx() - (cols-1)*12) / cols
		for k, p := range themes {
			b := image.Rect(0, 0, width, presetH).Add(at.Min.Add(image.Pt(k%cols*(width+12), 4+k/cols*(presetH+12))))
			w.drawPreset(img, p, b, func() { w.report(p.use()) })
		}
		return
	case monitors:
		w.drawMonitors(img, image.Rect(at.Min.X, at.Min.Y+4, at.Max.X, at.Max.Y-6))
		return
	}
	if line {
		ui.RoundRect(img, image.Rect(at.Min.X+18, at.Min.Y, at.Max.X-18, at.Min.Y+1), 0, ui.Fade(w.Text, 0x10))
	}
	if i == w.sel {
		ui.RoundRect(img, image.Rect(at.Min.X+5, mid-10, at.Min.X+8, mid+10), 1.5, w.Accent)
	}
	in := image.Rect(at.Min.X+18, at.Min.Y, at.Max.X-18, at.Max.Y)
	if r.kind == list {
		w.drawList(img, i, r, in)
		return
	}
	box := image.Rect(in.Max.X-valueW, mid-17, in.Max.X, mid+17)
	w.controls[i] = box
	w.drawValue(img, i, r, at, &box)
	w.controls[i] = box
	room := box.Min.X - in.Min.X - 20
	if r.changed() {
		room -= 50
	}
	if r.help == "" {
		w.Thin.Left(img, w.Thin.Clip(r.label, textPx, room), in.Min.X, mid, textPx, w.Text)
	} else {
		w.Thin.Left(img, w.Thin.Clip(r.label, textPx, room), in.Min.X, mid-10, textPx, w.Text)
		w.Thin.Left(img, w.Thin.Clip(r.help, helpPx, room), in.Min.X, mid+11, helpPx, dim)
	}
	if (i == w.over || i == w.sel) && w.dragged == nil && r.changed() {
		width := w.Thin.Width("Reset", helpPx) + 16
		b := image.Rect(box.Min.X-width-8, mid-12, box.Min.X-8, mid+12)
		c := dim
		if w.Spot(b, func() { w.sel = i; w.save(r.option, r.value) }) {
			c = w.Text
			ui.RoundRect(img, b, 12, ui.Fade(w.Highlight, w.Highlight.A/2))
		}
		w.Thin.Left(img, "Reset", b.Min.X+8, mid, helpPx, c)
	}
}

// drawValue draws the control of a row into the right side of box, and makes box as small as the control.
func (w *window) drawValue(img *image.RGBA, i int, r row, at image.Rectangle, box *image.Rectangle) {
	mid := (box.Min.Y + box.Max.Y) / 2
	act := func() { w.activate(i) }
	ground := func(r image.Rectangle, on bool) {
		c := ui.Fade(w.Highlight, w.Highlight.A/2)
		if on {
			c = w.Highlight
		}
		ui.RoundRect(img, r, 8, c)
	}
	switch r.kind {
	case toggle:
		on, _ := strconv.ParseBool(r.get())
		w.Spot(at, act)
		sw := image.Rect(box.Max.X-46, mid-13, box.Max.X, mid+13)
		c, x := w.Highlight, sw.Min.X+13
		if on {
			c, x = w.Accent, sw.Max.X-13
		}
		ui.RoundRect(img, sw, 13, c)
		knob := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
		if on && light(w.Accent) {
			knob = color.NRGBA{R: 0x20, G: 0x20, B: 0x20, A: 255}
		}
		ui.RoundRect(img, image.Rect(x-10, mid-10, x+10, mid+10), 10, knob)
		*box = sw
	case number:
		n, _ := strconv.Atoi(r.get())
		if w.slide != nil && w.slide.label == r.label && w.slide.key == r.key {
			n = w.slideTo
		}
		track := image.Rect(box.Min.X+10, mid-3, box.Max.X-84, mid+3)
		w.Spot(image.Rect(track.Min.X-10, mid-16, track.Max.X+10, mid+16), func() {
			w.sel = i
			w.hold(func(to image.Point, done bool) {
				w.slide, w.slideTo = r.option, r.at(float64(to.X-track.Min.X)/float64(track.Dx()))
				if done {
					w.slide = nil
					if v := strconv.Itoa(w.slideTo); v != r.get() {
						w.save(r.option, v)
					}
				}
			})
		})
		x := track.Min.X + int(r.share(n)*float64(track.Dx()))
		ui.RoundRect(img, track, 3, w.Highlight)
		ui.RoundRect(img, image.Rect(track.Min.X, track.Min.Y, max(x, track.Min.X+6), track.Max.Y), 3, w.Accent)
		ui.RoundRect(img, image.Rect(x-9, mid-9, x+9, mid+9), 9, mixed(w.Background, color.NRGBA{A: 255}, 0x80))
		ui.RoundRect(img, image.Rect(x-8, mid-8, x+8, mid+8), 8, ui.Fade(w.Text, 0xff))
		text := r.number(n)
		w.Thin.Left(img, text, box.Max.X-w.Thin.Width(text, 14), mid, 14, w.Text)
	case pick:
		if parts := w.segments(r.option); parts != nil {
			now := r.current()
			total := 0
			for _, p := range parts {
				total += p
			}
			b := image.Rect(box.Max.X-total-6, box.Min.Y, box.Max.X, box.Max.Y)
			ground(b, false)
			x := b.Min.X + 3
			for k, p := range parts {
				id, name := choiceName(r.choices[k])
				s := image.Rect(x, b.Min.Y+3, x+p, b.Max.Y-3)
				hover := w.Spot(s, func() {
					if w.sel = i; id != r.get() {
						w.save(r.option, id)
					}
				})
				c := ui.Fade(w.Text, 0xb0)
				if k == now {
					ui.RoundRect(img, s, 6, ui.Fade(w.Accent, 0xff))
					c = ink(w.Accent)
				} else if hover {
					ui.RoundRect(img, s, 6, ui.Fade(w.Highlight, w.Highlight.A/2))
				}
				w.Thin.Center(img, name, (s.Min.X+s.Max.X)/2, mid, 14, p-6, c)
				x += p
			}
			*box = b
			return
		}
		fallthrough
	case chooser:
		b := *box
		if r.kind == pick {
			b.Min.X += 40
		}
		ground(b, w.Spot(b, act))
		x := b.Min.X + 14
		if v := r.get(); r.key == "wallpaper" && v != "" {
			if t := w.thumb(conf.Expand(v)); t != nil {
				small := image.Rect(b.Min.X+4, b.Min.Y+4, b.Min.X+4+42, b.Max.Y-4)
				drawFitted(img, t, small)
				x = small.Max.X + 10
			}
		}
		f := w.Thin
		if r.key == "font" && r.get() != "" {
			f = w.font(conf.Expand(r.get()))
		}
		f.Left(img, f.Clip(r.text(), 14, b.Max.X-x-30), x, mid, 14, w.Text)
		w.chevron(img, b.Max.X-18, mid)
		*box = b
	case colour:
		b := image.Rect(box.Max.X-124, box.Min.Y, box.Max.X, box.Max.Y)
		ground(b, w.Spot(b, act))
		if c, err := conf.ParseColor(r.get()); err == nil {
			if c.A < 255 {
				text := percent((int(c.A)*100 + 127) / 255)
				w.Thin.Left(img, text, b.Min.X-10-w.Thin.Width(text, 13), mid, 13, ui.Fade(w.Text, 0x90))
				box.Min.X = b.Min.X - 50
			} else {
				box.Min.X = b.Min.X
			}
			sq := image.Rect(b.Min.X+7, mid-11, b.Min.X+29, mid+11)
			ui.RoundRect(img, sq.Inset(-1), 6, ui.Fade(w.Text, 0x70))
			ui.RoundRect(img, sq, 5, ui.Fade(c, 255))
			w.Thin.Left(img, hexColour(ui.Fade(c, 255)), b.Min.X+40, mid, 14, w.Text)
		}
	case hotkey:
		width := w.Thin.Width(r.text(), 14) + 28
		b := image.Rect(box.Max.X-width, box.Min.Y, box.Max.X, box.Max.Y)
		ground(b, w.Spot(b, act))
		w.Thin.Center(img, r.text(), (b.Min.X+b.Max.X)/2, mid, 14, width, w.Text)
		*box = b
	case button:
		width := w.Bold.Width(r.value, textPx) + 32
		b := image.Rect(box.Max.X-width, box.Min.Y, box.Max.X, box.Max.Y)
		w.Button(img, b, r.value, act)
		*box = b
	}
}

// light reports whether dark text can be read better on a colour.
func light(c color.NRGBA) bool { return 299*int(c.R)+587*int(c.G)+114*int(c.B) > 150000 }

func ink(c color.NRGBA) color.NRGBA {
	if light(c) {
		return color.NRGBA{R: 0x14, G: 0x14, B: 0x14, A: 255}
	}
	return color.NRGBA{R: 255, G: 255, B: 255, A: 255}
}

func drawFitted(img, src *image.RGBA, r image.Rectangle) {
	small := image.NewRGBA(image.Rectangle{Max: r.Size()})
	s := src.Rect.Size()
	for y := range r.Dy() {
		for x := range r.Dx() {
			small.SetRGBA(x, y, src.RGBAAt(x*s.X/r.Dx(), y*s.Y/r.Dy()))
		}
	}
	ui.DrawIcon(img, small, r)
}

func (w *window) chevron(img *image.RGBA, x, mid int) {
	for i := range 9 {
		y := mid - 2 + min(i, 8-i)
		ui.RoundRect(img, image.Rect(x+i-4, y, x+i-2, y+2), 1, ui.Fade(w.Text, 0xb0))
	}
}

// segments gives the widths of buttons side by side, or nil if a pick has too many choices for that.
func (w *window) segments(o *option) (widths []int) {
	o.current()
	total := 0
	for _, c := range o.choices {
		_, name := choiceName(c)
		n := w.Thin.Width(name, 14) + 24
		widths = append(widths, n)
		total += n
	}
	if len(o.choices) > 4 || total > valueW+40 {
		return nil
	}
	return widths
}

// --- lists ---

// item is how a line of a list looks.
func (w *window) item(o *option, v string) (label, icon, keys string) {
	switch o.key {
	case "item", "left", "center", "right":
		if w, ok := widget.Info(v); ok {
			return w.Name, w.Icon, ""
		}
		if o.key == "item" {
			if a := apps.Find(v); a != nil {
				return a.Local, a.Icon, ""
			}
		}
		return v + " (not installed)", "", ""
	case "hotkeys":
		name, icon := describe(sessionKeys()[v])
		return name, icon, keysText(v)
	case "autostart":
		name, icon := describe(v)
		return name, icon, ""
	}
	if o.name != nil {
		return o.name(v), "", v
	}
	return v, "", ""
}

func (w *window) drawList(img *image.RGBA, i int, r row, in image.Rectangle) {
	mid := (in.Min.Y + in.Max.Y) / 2
	if r.add {
		x := in.Min.X
		for _, a := range r.option.add {
			width := w.Thin.Width(a.label, 14) + 44
			b := image.Rect(x, mid-17, x+width, mid+17)
			c := ui.Fade(w.Highlight, w.Highlight.A/2)
			if w.Spot(b, func() { w.sel = i; a.do(w, r.option) }) {
				c = w.Highlight
			}
			ui.RoundRect(img, b, 8, c)
			ui.RoundRect(img, image.Rect(x+13, mid-1, x+23, mid+1), 0, w.Accent)
			ui.RoundRect(img, image.Rect(x+17, mid-5, x+19, mid+5), 0, w.Accent)
			w.Thin.Left(img, a.label, x+32, mid, 14, w.Text)
			x += width + 10
		}
		return
	}
	all := r.all()
	if r.index >= len(all) {
		return
	}
	if w.dragged != nil && w.dragged.key == r.key {
		// The others make room for the one that is moved.
		to := w.dropAt(r.option)
		n := r.index
		switch {
		case n == w.from:
			ui.RoundRect(img, in.Add(image.Pt(0, (to-w.from)*itemH)).Inset(4), 8, ui.Fade(w.Highlight, w.Highlight.A/3))
			return
		case n > w.from && n <= to:
			in, mid = in.Sub(image.Pt(0, itemH)), mid-itemH
		case n < w.from && n >= to:
			in, mid = in.Add(image.Pt(0, itemH)), mid+itemH
		}
	}
	w.drawItem(img, i, r, all[r.index], in, mid)
}

func (w *window) drawItem(img *image.RGBA, i int, r row, v string, in image.Rectangle, mid int) {
	label, icon, keys := w.item(r.option, v)
	x := in.Min.X
	if r.key != "hotkeys" {
		w.Spot(image.Rect(in.Min.X, in.Min.Y, in.Max.X-40, in.Max.Y), func() {
			w.sel = i
			start := w.mouse
			w.hold(func(at image.Point, done bool) {
				if w.dragged == nil && abs(at.Y-start.Y) < 6 {
					return
				}
				w.dragged, w.from, w.dragY = r.option, r.index, at.Y-start.Y
				if done {
					to := w.dropAt(r.option)
					w.dragged = nil
					w.moveItem(r.option, r.index, to)
				}
			})
		})
		for k := range 6 { // a handle
			ui.RoundRect(img, image.Rect(x+k%2*6, mid-7+k/2*6, x+k%2*6+2, mid-5+k/2*6), 1, ui.Fade(w.Text, 0x70))
		}
		x += 22
	}
	if r.key != "layout" {
		if img2 := w.icon(icon, label, 28); img2 != nil {
			ui.DrawIcon(img, img2, image.Rect(x, mid-14, x+28, mid+14))
		}
		x += 40
	}
	b := image.Rect(in.Max.X-30, mid-15, in.Max.X, mid+15)
	c := ui.Fade(w.Text, 0x80)
	if w.Spot(b, func() { w.sel = i; w.removeItem(r) }) {
		c = ui.Red
		ui.RoundRect(img, b, 8, ui.Fade(w.Highlight, w.Highlight.A/2))
	}
	cx, cy := (b.Min.X+b.Max.X)/2, mid
	for k := -5; k <= 5; k++ {
		ui.RoundRect(img, image.Rect(cx+k-1, cy+k-1, cx+k+1, cy+k+1), 1, c)
		ui.RoundRect(img, image.Rect(cx+k-1, cy-k-1, cx+k+1, cy-k+1), 1, c)
	}
	right := b.Min.X - 10
	if keys != "" {
		width := w.Thin.Width(keys, 14) + 28
		k := image.Rect(right-width, mid-16, right, mid+16)
		if r.key == "hotkeys" {
			c := ui.Fade(w.Highlight, w.Highlight.A/2)
			if w.Spot(k, func() { w.activate(i) }) {
				c = w.Highlight
			}
			ui.RoundRect(img, k, 8, c)
			w.Thin.Center(img, keys, (k.Min.X+k.Max.X)/2, mid, 14, width, w.Text)
		} else {
			w.Thin.Center(img, keys, (k.Min.X+k.Max.X)/2, mid, 12, width, ui.Fade(w.Text, 0x90))
		}
		right = k.Min.X - 10
	}
	w.Thin.Left(img, w.Thin.Clip(label, textPx, right-x), x, mid, textPx, w.Text)
}

// dropAt is the place in the list where the dragged item would go.
func (w *window) dropAt(o *option) int {
	by := w.dragY + itemH/2
	if by < 0 {
		by -= itemH - 1
	}
	return max(0, min(len(o.all())-1, w.from+by/itemH))
}

// drawDragged draws the item under the pointer, above the others.
func (w *window) drawDragged(img *image.RGBA) {
	for i, r := range w.rows {
		if r.option.key != w.dragged.key || r.index != w.from || r.kind != list {
			continue
		}
		at := w.places[i].Add(image.Pt(0, w.dragY))
		ui.RoundRect(img, at.Inset(1), 10, ui.Fade(w.Accent, 0xff))
		ui.RoundRect(img, at.Inset(2), 9, mixed(w.Background, w.Text, 0x20))
		in := image.Rect(at.Min.X+18, at.Min.Y, at.Max.X-18, at.Max.Y)
		w.drawItem(img, i, r, r.all()[r.index], in, (in.Min.Y+in.Max.Y)/2)
	}
}
