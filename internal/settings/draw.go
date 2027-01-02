package settings

import (
	"image"
	"image/color"
	"strconv"

	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/keyboard"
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
			w.Card(part, image.Rect(at.Min.X, at.Min.Y, at.Max.X, at.Min.Y+h), ui.CardStyle{Fill: ui.Fade(w.Text, 0x0c)})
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
		w.LabelIn(img, image.Rect(p.Min.X, v.Min.Y+18, p.Max.X, v.Min.Y+42), "Nothing was found", ui.Body, ui.Left, ui.Fade(w.Text, 0x90))
	}
	w.ClipSpots(0, v)
	if h := w.height(); h > v.Dy() {
		w.ScrollBar(img, image.Rect(v.Max.X-8, v.Min.Y+4, v.Max.X-4, end-4), w.scroll, end-v.Min.Y, h)
	}

	title := w.pages[w.page].name
	if len(w.search.Text) > 0 {
		title = "Search"
	}
	w.LabelIn(img, image.Rect(p.Min.X, 24, p.Max.X, 48), title, ui.Title, ui.Left, ui.Fade(w.Text, 0xff))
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
	w.FieldBox(img, image.Rect(12, 15, navW-12, 15+ui.ControlHeight), &w.search, "Search", len(w.search.Text) > 0, nil)
	v := w.navView()
	w.clampNav()
	part := img.SubImage(v).(*image.RGBA)
	from := w.Count()
	for i, p := range w.pages {
		r := w.navRow(i)
		if !r.Overlaps(v) {
			continue
		}
		on := i == w.page && len(w.search.Text) == 0
		w.Choice(part, r, ui.ChoiceItem{Label: p.name, Selected: on, Bar: on}, func() { w.open(i) })
	}
	w.ClipSpots(from, v)
	if h := w.navHeight(); v.Dy() > 0 && h > v.Dy() {
		w.ScrollBar(img, image.Rect(navW-8, v.Min.Y+4, navW-4, v.Max.Y-4), w.navScroll, v.Dy(), h)
	}
}

// drawSaid shows the last message at the bottom.
func (w *window) drawSaid(img *image.RGBA) {
	if w.said == "" {
		return
	}
	text := w.ClipText(w.said, ui.Body, w.size.X-120)
	width := w.TextWidth(text, ui.Body) + 40
	y := w.size.Y - 60
	if w.trial.before != "" {
		y -= 66
	}
	r := image.Rect((w.size.X-width)/2, y, (w.size.X+width)/2, y+40)
	c := w.Text
	st := ui.CardStyle{Fill: ui.Mixed(w.Background, w.Text, 0x14), Border: true}
	if w.bad {
		c, st.BorderColor = ui.Red, ui.Red
	}
	w.Card(img, r, st)
	w.LabelIn(img, image.Rect(r.Min.X+20, r.Min.Y, r.Max.X-20, r.Max.Y), text, ui.Body, ui.Center, c)
}

func (w *window) drawRow(img *image.RGBA, i int, r row, at image.Rectangle, line bool) {
	mid := (at.Min.Y + at.Max.Y) / 2
	switch r.kind {
	case heading:
		lw := w.TextWidth(r.label, ui.Title)
		w.LabelIn(img, image.Rect(at.Min.X+4, at.Max.Y-26, at.Min.X+4+lw, at.Max.Y-6), r.label, ui.Title, ui.Left, color.NRGBA{})
		if r.help != "" {
			x := at.Min.X + 16 + lw
			w.LabelIn(img, image.Rect(x, at.Max.Y-26, at.Max.X-18, at.Max.Y-6), r.help, ui.Hint, ui.Left, color.NRGBA{})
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
		w.RowMark(img, at, w.Accent)
	}
	in := image.Rect(at.Min.X+18, at.Min.Y, at.Max.X-18, at.Max.Y)
	if r.kind == list {
		w.drawList(img, i, r, in)
		return
	}
	box := image.Rect(in.Max.X-valueW, mid-ui.ControlHeight/2, in.Max.X, mid+ui.ControlHeight/2)
	w.controls[i] = box
	w.drawValue(img, i, r, at, &box)
	w.controls[i] = box
	room := box.Min.X - in.Min.X - 20
	resetW := w.ButtonWidth("Reset", ui.Quiet)
	if r.changed() {
		room -= resetW + 8
	}
	if r.help == "" {
		w.LabelIn(img, image.Rect(in.Min.X, in.Min.Y, in.Min.X+room, in.Max.Y), w.ClipText(r.label, ui.Body, room), ui.Body, ui.Left, color.NRGBA{})
	} else {
		w.LabelIn(img, image.Rect(in.Min.X, mid-22, in.Min.X+room, mid+2), w.ClipText(r.label, ui.Body, room), ui.Body, ui.Left, color.NRGBA{})
		w.LabelIn(img, image.Rect(in.Min.X, mid, in.Min.X+room, mid+22), w.ClipText(r.help, ui.Hint, room), ui.Hint, ui.Left, color.NRGBA{})
	}
	if (i == w.over || i == w.sel) && w.dragged == nil && r.changed() {
		b := image.Rect(box.Min.X-resetW-8, mid-ui.ButtonHeight/2, box.Min.X-8, mid+ui.ButtonHeight/2)
		w.ButtonAs(img, b, "Reset", ui.ButtonStyle{Kind: ui.Quiet}, func() { w.sel = i; w.save(r.option, r.value) })
	}
}

// drawValue draws the control of a row into the right side of box, and makes box as small as the control.
func (w *window) drawValue(img *image.RGBA, i int, r row, at image.Rectangle, box *image.Rectangle) {
	mid := (box.Min.Y + box.Max.Y) / 2
	act := func() { w.activate(i) }
	switch r.kind {
	case toggle:
		on, _ := strconv.ParseBool(r.get())
		w.Spot(at, act)
		sw := image.Rect(box.Max.X-ui.ToggleWidth, mid-ui.ToggleHeight/2, box.Max.X, mid+ui.ToggleHeight/2)
		w.Toggle(img, sw, on, true, act)
		*box = sw
	case number:
		n, _ := strconv.Atoi(r.get())
		if w.slide != nil && w.slide.label == r.label && w.slide.key == r.key {
			n = w.slideTo
		}
		sr := image.Rect(box.Min.X+10-ui.SliderPad, mid-ui.SliderHeight/2, box.Max.X-84+ui.SliderPad, mid+ui.SliderHeight/2)
		var stops []float64
		for _, s := range r.stops {
			stops = append(stops, r.share(s))
		}
		w.Slider(img, sr, r.share(n), stops, true, func(share float64, done bool) {
			w.sel = i
			w.slide, w.slideTo = r.option, r.at(share)
			if done {
				w.slide = nil
				if v := strconv.Itoa(w.slideTo); v != r.get() {
					w.save(r.option, v)
				}
			}
		})
		text := r.number(n)
		w.LabelIn(img, image.Rect(box.Max.X-84, box.Min.Y, box.Max.X, box.Max.Y), text, ui.Body, ui.Right, color.NRGBA{})
	case pick:
		if parts := w.segments(r.option); parts != nil {
			now := r.current()
			total := 0
			for _, p := range parts {
				total += p
			}
			b := image.Rect(box.Max.X-total, mid-ui.ChipHeight/2, box.Max.X, mid+ui.ChipHeight/2)
			x := b.Min.X
			for k, p := range parts {
				id, name := choiceName(r.choices[k])
				s := image.Rect(x, b.Min.Y, x+p, b.Max.Y)
				on := k == now
				w.ButtonAs(img, s, name, ui.ButtonStyle{Kind: ui.Chip, On: on}, func() {
					w.sel = i
					if id != r.get() {
						w.save(r.option, id)
					}
				})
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
		w.Button(img, b, "", act)
		x := b.Min.X + 14
		if v := r.get(); r.key == "wallpaper" && v != "" {
			if t := w.thumb(conf.Expand(v)); t != nil {
				small := image.Rect(b.Min.X+4, b.Min.Y+4, b.Min.X+4+42, b.Max.Y-4)
				drawFitted(img, t, small)
				x = small.Max.X + 10
			}
		}
		var f *ui.Fonts
		if r.key == "font" && r.get() != "" {
			f = w.font(conf.Expand(r.get()))
		}
		w.LabelFont(img, image.Rect(x, b.Min.Y, b.Max.X-30, b.Max.Y), r.text(), f, ui.Body, ui.Left, color.NRGBA{})
		w.chevron(img, b.Max.X-18, mid)
		*box = b
	case colour:
		b := image.Rect(box.Max.X-124, box.Min.Y, box.Max.X, box.Max.Y)
		w.Button(img, b, "", act)
		if c, err := conf.ParseColor(r.get()); err == nil {
			if c.A < 255 {
				text := percent((int(c.A)*100 + 127) / 255)
				w.LabelIn(img, image.Rect(b.Min.X-110, mid-12, b.Min.X-10, mid+12), text, ui.Small, ui.Right, ui.Fade(w.Text, 0x90))
				box.Min.X = b.Min.X - 50
			} else {
				box.Min.X = b.Min.X
			}
			sq := image.Rect(b.Min.X+7, mid-11, b.Min.X+29, mid+11)
			ui.RoundRect(img, sq.Inset(-1), 6, ui.Fade(w.Text, 0x70))
			ui.RoundRect(img, sq, 5, ui.Fade(c, 255))
			w.LabelIn(img, image.Rect(b.Min.X+40, b.Min.Y, b.Max.X, b.Max.Y), ui.HexColour(ui.Fade(c, 255)), ui.Body, ui.Left, color.NRGBA{})
		}
	case hotkey:
		width := w.ButtonWidth(r.text(), ui.Tonal)
		b := image.Rect(box.Max.X-width, mid-ui.ButtonHeight/2, box.Max.X, mid+ui.ButtonHeight/2)
		w.Button(img, b, r.text(), act)
		*box = b
	case button:
		width := w.ButtonWidth(r.value, ui.Tonal)
		b := image.Rect(box.Max.X-width, mid-ui.ButtonHeight/2, box.Max.X, mid+ui.ButtonHeight/2)
		w.Button(img, b, r.value, act)
		*box = b
	}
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
		n := w.ButtonWidth(name, ui.Chip)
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
		if w, ok := widget.Info(v); ok && w.Place == widget.PlaceBar {
			return w.Name, "", ""
		}
		if o.key == "item" {
			if a := apps.Find(v); a != nil {
				return a.Local, a.Icon, ""
			}
		}
		return v + " (not installed)", "", ""
	case "hotkeys":
		name, icon := describe(sessionKeys()[v])
		return name, icon, keyboard.KeysText(v)
	case "autostart":
		name, icon := describe(v)
		return name, icon, ""
	}
	if o.name != nil {
		return o.name(v), "", ""
	}
	return v, "", ""
}

func (w *window) drawList(img *image.RGBA, i int, r row, in image.Rectangle) {
	mid := (in.Min.Y + in.Max.Y) / 2
	if r.add {
		x := in.Min.X
		for _, a := range r.option.add {
			width := w.ButtonWidth(a.label, ui.Tonal)
			b := image.Rect(x, mid-ui.ButtonHeight/2, x+width, mid+ui.ButtonHeight/2)
			w.Button(img, b, a.label, func() { w.sel = i; a.do(w, r.option) })
			x += width + 10
		}
		return
	}
	all := r.all()
	if r.index >= len(all) {
		return
	}
	if w.dragged != nil && w.dragged == r.option {
		// The others make room for the one that is moved.
		to := w.dropAt(r.option)
		n := r.index
		switch {
		case n == w.from:
			w.Card(img, in.Add(image.Pt(0, (to-w.from)*itemH)).Inset(4), ui.CardStyle{Fill: ui.Fade(w.Highlight, w.Highlight.A/3)})
			return
		case n > w.from && n <= to:
			in, mid = in.Sub(image.Pt(0, itemH)), mid-itemH
		case n < w.from && n >= to:
			in, mid = in.Add(image.Pt(0, itemH)), mid+itemH
		}
	}
	w.drawItem(img, i, r, all[r.index], in, mid)
}

const iconRemove = `<path d="M6 6l12 12M18 6L6 18"/>`

func (w *window) drawItem(img *image.RGBA, i int, r row, v string, in image.Rectangle, mid int) {
	label, icon, keys := w.item(r.option, v)
	x := in.Min.X
	if r.key != "hotkeys" {
		w.Spot(image.Rect(in.Min.X, in.Min.Y, in.Max.X-40, in.Max.Y), func() {
			w.sel = i
			start := w.mouse
			w.hold(func(at image.Point, done bool) {
				if w.dragged == nil && abs(at.Y-start.Y) < 6 {
					if done && r.activate != nil {
						w.activate(i)
					}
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
	if !r.noIcon {
		if img2 := w.icon(icon, label, 28); img2 != nil {
			ui.DrawIcon(img, img2, image.Rect(x, mid-14, x+28, mid+14))
		}
		x += 40
	}
	b := image.Rect(in.Max.X-ui.IconButtonSize, mid-ui.IconButtonSize/2, in.Max.X, mid+ui.IconButtonSize/2)
	w.IconButton(img, b, iconRemove, ui.IconButtonStyle{Color: ui.Fade(w.Text, 0x80), Hover: ui.Red}, func() {
		w.sel = i
		w.removeItem(r)
	})
	right := b.Min.X - 10
	if keys != "" {
		if r.key == "hotkeys" {
			width := w.ButtonWidth(keys, ui.Tonal)
			k := image.Rect(right-width, mid-ui.ButtonHeight/2, right, mid+ui.ButtonHeight/2)
			w.Button(img, k, keys, func() { w.activate(i) })
			right = k.Min.X - 10
		} else {
			width := w.TextWidth(keys, ui.Hint)
			k := image.Rect(right-width, mid-12, right, mid+12)
			w.LabelIn(img, k, keys, ui.Hint, ui.Left, color.NRGBA{})
			right = k.Min.X - 10
		}
	}
	w.LabelIn(img, image.Rect(x, mid-12, right, mid+12), w.ClipText(label, ui.Body, right-x), ui.Body, ui.Left, color.NRGBA{})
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
		if r.option != w.dragged || r.index != w.from || r.kind != list {
			continue
		}
		at := w.places[i].Add(image.Pt(0, w.dragY))
		w.Card(img, at.Inset(2), ui.CardStyle{Fill: ui.Mixed(w.Background, w.Text, 0x20), Accent: ui.Fade(w.Accent, 0xff)})
		in := image.Rect(at.Min.X+18, at.Min.Y, at.Max.X-18, at.Max.Y)
		w.drawItem(img, i, r, r.all()[r.index], in, (in.Min.Y+in.Max.Y)/2)
	}
}
