package main

import (
	"image"
	"image/color"
	"slices"
	"strconv"
	"strings"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const (
	winW, winH = 860, 600
	navW       = 190
	rowH       = 54
	itemH      = 38
	margin     = 24
	textPx     = 15
	helpPx     = 12
	valueW     = 260
)

// row is one line of the page. Rows of a list have an index.
type row struct {
	*option
	index int  // in a list, or -1
	add   bool // the field that adds to a list
	h     int
}

// spot is a place that reacts to a click. All of them are made again with every picture.
type spot struct {
	image.Rectangle
	do func()
}

type window struct {
	x          *ui.X
	win        xproto.Window
	gc         xproto.Gcontext
	size       image.Point
	theme      conf.Theme
	bold, thin *ui.Fonts

	pages  []page
	page   int
	rows   []row
	sel    int
	scroll int
	spots  []spot
	hover  int

	field   *ui.Field // the value being edited in the row sel
	record  bool      // the next keys become the hotkey
	matches []*apps.App
	failure string
	icons   map[string]*image.RGBA
}

func newWindow(x *ui.X, start string) (*window, error) {
	w := &window{x: x, pages: pages(), size: image.Pt(winW, winH), hover: -1, icons: map[string]*image.RGBA{}}
	if err := w.loadTheme(); err != nil {
		return nil, err
	}
	w.win, w.gc = x.Window("aura-settings", false, xproto.EventMaskExposure|xproto.EventMaskButtonPress|
		xproto.EventMaskPointerMotion|xproto.EventMaskKeyPress|xproto.EventMaskStructureNotify|xproto.EventMaskLeaveWindow)
	x.SetStr(w.win, "_NET_WM_NAME", "UTF8_STRING", "Aura settings")
	x.SetStr(w.win, "WM_NAME", "STRING", "Aura settings")
	x.SetType(w.win, "NORMAL")
	x.Set32(w.win, "WM_PROTOCOLS", xproto.AtomAtom, uint32(x.Atom("WM_DELETE_WINDOW")))
	s := x.PointerScreen()
	at := s.Min.Add(s.Size().Sub(w.size).Div(2))
	x.Move(w.win, image.Rectangle{Min: at, Max: at.Add(w.size)})
	hints := make([]uint32, 18)
	hints[0] = 1<<2 | 1<<3 | 1<<4 // position, size and the smallest size
	hints[1], hints[2], hints[3], hints[4], hints[5], hints[6] = uint32(at.X), uint32(at.Y), winW, winH, 640, 360
	x.Set32(w.win, "WM_NORMAL_HINTS", xproto.AtomWmSizeHints, hints...)
	for i, p := range w.pages {
		if strings.EqualFold(p.name, start) {
			w.page = i
		}
	}
	w.build()
	xproto.MapWindow(x.Conn, w.win)
	return w, nil
}

func (w *window) loadTheme() error {
	t, err := conf.LoadTheme()
	if err != nil {
		return err
	}
	if w.bold == nil || t.Font != w.theme.Font {
		w.bold, w.thin = ui.OpenFonts(t.Font, true), ui.OpenFonts(t.Font, false)
	}
	t.Background.A = 0xff
	w.theme = t
	return nil
}

// build makes the rows of the page from the files.
func (w *window) build() {
	w.rows = nil
	for i := range w.pages[w.page].options {
		o := &w.pages[w.page].options[i]
		if o.kind == list {
			for n := range o.all() {
				w.rows = append(w.rows, row{option: o, index: n, h: itemH})
			}
			w.rows = append(w.rows, row{option: o, index: -1, add: true, h: rowH})
			continue
		}
		w.rows = append(w.rows, row{option: o, index: -1, h: rowH})
	}
	w.sel = min(w.sel, len(w.rows)-1)
	if w.rows[w.sel].kind == heading {
		w.sel++
	}
}

func (w *window) open(page int) {
	w.leave()
	w.page, w.sel, w.scroll, w.failure = page, 0, 0, ""
	w.build()
}

func (w *window) save(o *option, vals ...string) {
	w.failure = ""
	if err := o.set(vals...); err != nil {
		w.failure = err.Error()
	}
	if o.file == "theme" {
		if err := w.loadTheme(); err != nil {
			w.failure = err.Error()
		}
	}
	w.build()
}

// --- editing ---

func (w *window) edit(i int) {
	w.leave()
	w.sel = i
	f := ui.Field{}
	if r := w.rows[i]; !r.add {
		f = ui.NewField(r.get())
	}
	w.field = &f
	w.match()
}

// leave ends editing and keeps the value if it is a good one.
func (w *window) leave() {
	w.record = false
	if w.field == nil {
		return
	}
	r, v := w.rows[w.sel], strings.TrimSpace(w.field.String())
	w.field, w.matches = nil, nil
	if r.add || v == r.get() {
		return
	}
	if err := r.valid(v); err != nil {
		w.failure = r.label + ": " + err.Error()
		return
	}
	w.save(r.option, v)
}

func (w *window) addItem(o *option, v string) {
	if v = strings.TrimSpace(v); v == "" {
		return
	}
	if err := o.valid(v); err != nil {
		w.failure = v + ": " + err.Error()
		return
	}
	w.field, w.matches = nil, nil
	w.save(o, append(o.all(), v)...)
}

// match finds programs for what is typed into the field of the dock's list.
func (w *window) match() {
	w.matches = nil
	r := w.rows[w.sel]
	if !r.add || r.key != "item" {
		return
	}
	q := strings.ToLower(strings.TrimSpace(w.field.String()))
	have := r.all()
	for _, id := range widgets {
		if !slices.Contains(have, id) && strings.Contains(id, q) {
			w.matches = append(w.matches, &apps.App{ID: id, Local: id + " (widget)"})
		}
	}
	for _, a := range apps.All() {
		if !slices.Contains(have, a.ID) && (strings.Contains(strings.ToLower(a.Local), q) || strings.Contains(strings.ToLower(a.Name), q) || strings.Contains(strings.ToLower(a.ID), q)) {
			w.matches = append(w.matches, a)
		}
	}
	w.matches = w.matches[:min(6, len(w.matches))]
}

// step changes a value: to the next one, or to the one before.
func (w *window) step(r row, by int) {
	switch r.kind {
	case toggle:
		on, _ := strconv.ParseBool(r.get())
		w.save(r.option, strconv.FormatBool(!on))
	case number:
		n, _ := strconv.Atoi(r.get())
		w.save(r.option, strconv.Itoa(max(r.low, min(r.high, n+by*r.step))))
	case pick:
		i, n := r.current(), len(r.choices)
		id, _, _ := strings.Cut(r.choices[(i+by+n)%n], "|")
		w.save(r.option, id)
	case list:
		if all := r.all(); r.index >= 0 && r.index < len(all) && r.index+by >= 0 && r.index+by < len(all) {
			all[r.index], all[r.index+by] = all[r.index+by], all[r.index]
			w.save(r.option, all...)
			w.sel += by
		}
	}
}

// current is the place of the value among the choices. A value of the user's own becomes one of them.
func (o *option) current() int {
	v := o.get()
	i := slices.IndexFunc(o.choices, func(c string) bool { id, _, _ := strings.Cut(c, "|"); return id == v })
	if i < 0 {
		o.choices = append(o.choices, v)
		i = len(o.choices) - 1
	}
	return i
}

func (w *window) remove(r row) {
	if all := r.all(); r.index >= 0 && r.index < len(all) {
		w.save(r.option, slices.Delete(all, r.index, r.index+1)...)
	}
}

func (w *window) activate(i int) {
	r := w.rows[i]
	switch {
	case r.kind == hotkey:
		w.leave()
		w.sel, w.record = i, true
	case r.kind == text, r.kind == colour, r.add:
		w.edit(i)
	case r.kind != list:
		w.leave()
		w.sel = i
		w.step(r, 1)
	}
}

// --- drawing ---

func dim(c color.NRGBA, a uint8) color.NRGBA { c.A = a; return c }

func (w *window) spot(r image.Rectangle, do func()) bool {
	w.spots = append(w.spots, spot{r, do})
	return len(w.spots)-1 == w.hover
}

func (w *window) button(img *image.RGBA, r image.Rectangle, label string, do func()) {
	c := dim(w.theme.Highlight, w.theme.Highlight.A/2)
	if w.spot(r, do) {
		c = w.theme.Highlight
	}
	ui.RoundRect(img, r, 6, c)
	w.bold.Center(img, label, (r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2, textPx, r.Dx(), w.theme.Text)
}

func (w *window) height() (h int) {
	for _, r := range w.rows {
		h += r.h
	}
	return h + len(w.matches)*itemH
}

// view is the part of the window where the rows are.
func (w *window) view() image.Rectangle { return image.Rect(navW, 64, w.size.X, w.size.Y-36) }

func (w *window) draw() {
	img := image.NewRGBA(image.Rectangle{Max: w.size})
	ui.RoundRect(img, img.Rect, 0, w.theme.Background)
	w.spots = w.spots[:0]
	v := w.view()
	w.scroll = max(0, min(w.scroll, w.height()-v.Dy()))

	part := img.SubImage(v).(*image.RGBA)
	y := v.Min.Y - w.scroll
	for i, r := range w.rows {
		at := image.Rect(v.Min.X+margin, y, v.Max.X-margin, y+r.h)
		w.drawRow(part, i, r, at)
		y += r.h
		if i == w.sel {
			for _, a := range w.matches {
				m := image.Rect(at.Max.X-valueW, y, at.Max.X, y+itemH-4)
				w.button(part, m, w.thin.Clip(a.Local, textPx, valueW-20), func() { w.addItem(r.option, a.ID) })
				y += itemH
			}
		}
	}
	if h := w.height(); h > v.Dy() {
		long := v.Dy() * v.Dy() / h
		top := v.Min.Y + w.scroll*(v.Dy()-long)/(h-v.Dy())
		ui.RoundRect(img, image.Rect(v.Max.X-8, top, v.Max.X-4, top+long), 2, w.theme.Highlight)
	}
	// Spots that have scrolled out of sight must not react.
	w.spots = slices.Clone(w.spots)
	for i := range w.spots {
		w.spots[i].Rectangle = w.spots[i].Intersect(v)
	}

	ui.RoundRect(img, image.Rect(0, 0, navW, w.size.Y), 0, dim(w.theme.Highlight, w.theme.Highlight.A/4))
	for i, p := range w.pages {
		r := image.Rect(10, 14+i*42, navW-10, 14+i*42+38)
		hover := w.spot(r, func() { w.open(i) })
		if i == w.page {
			ui.RoundRect(img, r, 8, w.theme.Highlight)
		} else if hover {
			ui.RoundRect(img, r, 8, dim(w.theme.Highlight, w.theme.Highlight.A/2))
		}
		w.thin.Left(img, p.name, r.Min.X+14, (r.Min.Y+r.Max.Y)/2, textPx, w.theme.Text)
	}
	w.bold.Left(img, w.pages[w.page].name, navW+margin, 34, 22, w.theme.Text)
	if w.failure != "" {
		w.thin.Left(img, w.thin.Clip(w.failure, 13, v.Dx()-2*margin), navW+margin, w.size.Y-18, 13, color.NRGBA{R: 0xff, G: 0x7b, B: 0x72, A: 0xff})
	}
	w.x.Put(w.win, w.gc, img)
}

func (w *window) drawRow(img *image.RGBA, i int, r row, at image.Rectangle) {
	mid := (at.Min.Y + at.Max.Y) / 2
	if r.kind == heading {
		w.bold.Left(img, r.label, at.Min.X, mid+6, textPx, w.theme.Accent)
		return
	}
	if i == w.sel {
		ui.RoundRect(img, image.Rect(at.Min.X-12, mid-10, at.Min.X-9, mid+10), 1.5, w.theme.Accent)
	}
	if r.kind == list && !r.add {
		w.drawItem(img, i, r, at)
		return
	}
	room := at.Dx() - valueW - 16
	if r.help == "" {
		w.thin.Left(img, w.thin.Clip(r.label, textPx, room), at.Min.X, mid, textPx, w.theme.Text)
	} else {
		w.thin.Left(img, w.thin.Clip(r.label, textPx, room), at.Min.X, mid-9, textPx, w.theme.Text)
		w.thin.Left(img, w.thin.Clip(r.help, helpPx, room), at.Min.X, mid+10, helpPx, dim(w.theme.Text, 0x90))
	}
	box := image.Rect(at.Max.X-valueW, mid-17, at.Max.X, mid+17)
	choose := func(by int) func() { return func() { w.leave(); w.sel = i; w.step(w.rows[i], by) } }
	switch r.kind {
	case toggle:
		on, _ := strconv.ParseBool(r.get())
		sw := image.Rect(box.Max.X-46, mid-13, box.Max.X, mid+13)
		w.spot(at, func() { w.activate(i) })
		c, x := w.theme.Highlight, sw.Min.X+13
		if on {
			c, x = w.theme.Accent, sw.Max.X-13
		}
		ui.RoundRect(img, sw, 13, c)
		ui.RoundRect(img, image.Rect(x-10, mid-10, x+10, mid+10), 10, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	case number, pick:
		label := r.get()
		less, more := "−", "+"
		if r.kind == pick {
			c := r.choices[r.current()]
			if _, name, ok := strings.Cut(c, "|"); ok {
				label = name
			} else {
				label = c
			}
			less, more = "‹", "›"
		}
		w.button(img, image.Rect(box.Min.X, box.Min.Y, box.Min.X+34, box.Max.Y), less, choose(-1))
		w.button(img, image.Rect(box.Max.X-34, box.Min.Y, box.Max.X, box.Max.Y), more, choose(1))
		w.thin.Center(img, w.thin.Clip(label, textPx, valueW-80), (box.Min.X+box.Max.X)/2, mid, textPx, valueW-76, w.theme.Text)
	default:
		w.spot(box, func() {
			if w.field == nil || w.sel != i {
				w.activate(i)
			}
		})
		ui.RoundRect(img, box, 6, dim(w.theme.Highlight, w.theme.Highlight.A/2))
		in := image.Rect(box.Min.X+10, box.Min.Y, box.Max.X-10, box.Max.Y)
		if r.kind == colour {
			v := r.get()
			if w.field != nil && w.sel == i {
				v = strings.TrimSpace(w.field.String())
			}
			if c, err := conf.ParseColor(v); err == nil {
				sq := image.Rect(box.Max.X-30, mid-11, box.Max.X-8, mid+11)
				ui.RoundRect(img, sq.Inset(-1), 5, dim(w.theme.Text, 0x60))
				ui.RoundRect(img, sq, 4, c)
			}
			in.Max.X -= 28
		}
		switch {
		case w.field != nil && w.sel == i:
			w.field.Draw(img, w.thin, in, textPx, w.theme.Text, w.theme.Accent)
		case w.record && w.sel == i:
			w.thin.Left(img, "Press the keys…", in.Min.X, mid, textPx, w.theme.Accent)
		case r.add:
			hint := "Type to add"
			if r.key == "item" {
				hint = "Type to search"
			}
			w.thin.Left(img, hint, in.Min.X, mid, textPx, dim(w.theme.Text, 0x70))
		default:
			w.thin.Left(img, w.thin.Clip(r.get(), textPx, in.Dx()), in.Min.X, mid, textPx, w.theme.Text)
		}
	}
}

// drawItem draws a line of a list, with buttons to move and remove it.
func (w *window) drawItem(img *image.RGBA, i int, r row, at image.Rectangle) {
	all, mid := r.all(), (at.Min.Y+at.Max.Y)/2
	if r.index >= len(all) {
		return
	}
	name, x := all[r.index], at.Min.X
	if r.key == "item" {
		icon, label := w.appIcon(name)
		if icon != nil {
			ui.DrawIcon(img, icon, image.Rect(x, mid-12, x+24, mid+12))
		}
		name, x = label, x+34
	}
	w.thin.Left(img, w.thin.Clip(name, textPx, at.Max.X-x-120), x, mid, textPx, w.theme.Text)
	small := func(k int, label string, do func()) {
		w.button(img, image.Rect(at.Max.X-34*k+4, mid-15, at.Max.X-34*(k-1), mid+15), label, func() { w.leave(); w.sel = i; do() })
	}
	small(3, "↑", func() { w.step(r, -1) })
	small(2, "↓", func() { w.step(r, 1) })
	small(1, "×", func() { w.remove(r) })
}

func (w *window) appIcon(id string) (*image.RGBA, string) {
	if slices.Contains(widgets, id) {
		return nil, id + " (widget)"
	}
	a := apps.Find(id)
	if a == nil {
		return nil, id + " (not installed)"
	}
	if w.icons[id] == nil {
		if w.icons[id] = ui.LoadIcon(apps.FindIcon(a.Icon, w.theme.IconTheme, 24), 24); w.icons[id] == nil {
			w.icons[id] = ui.LetterIcon(w.bold, a.Local, 24)
		}
	}
	return w.icons[id], a.Local
}

// --- input ---

// keepSeen scrolls so that the chosen row is visible.
func (w *window) keepSeen() {
	y := 0
	for _, r := range w.rows[:w.sel] {
		y += r.h
	}
	h := w.rows[w.sel].h + len(w.matches)*itemH
	w.scroll = max(min(w.scroll, y), y+h-w.view().Dy())
}

func (w *window) moveSel(by int) {
	w.leave()
	for i := w.sel + by; i >= 0 && i < len(w.rows); i += by {
		if w.rows[i].kind != heading {
			w.sel = i
			break
		}
	}
}

func (w *window) key(e xproto.KeyPressEvent) bool {
	k := w.x.Key(e)
	r := w.rows[w.sel]
	switch {
	case w.record:
		if k.Sym == ui.KeyEscape {
			w.record = false
			break
		}
		if k.Sym >= 0xffe1 && k.Sym <= 0xffee || k.Sym == 0 || k.Sym >= 0xfe00 && k.Sym < 0xff00 {
			return true // Shift and the like: the key itself comes next
		}
		sym := k.Sym
		if k.Other != 0 && k.Other < 0x7f && sym > 0x7f && k.Text == 0 {
			sym = uint32(k.Other) // a letter in the other layout
		}
		name := ui.HotkeyName(e.State, sym)
		if err := r.valid(name); name == "" || err != nil {
			w.failure = "This cannot be a hotkey: use Super, Ctrl or Alt with another key"
			break
		}
		w.record = false
		w.save(r.option, name)
	case w.field != nil:
		switch k.Sym {
		case ui.KeyEscape:
			w.field, w.matches = nil, nil
		case ui.KeyReturn:
			if r.add {
				v := w.field.String()
				if len(w.matches) > 0 && r.key == "item" {
					v = w.matches[0].ID
				}
				w.addItem(r.option, v)
			} else {
				w.leave()
			}
		case ui.KeyTab, ui.KeyDown:
			w.moveSel(1)
		case ui.KeyUp:
			w.moveSel(-1)
		default:
			if w.field.Press(w.x, w.win, k, e.Time) {
				w.match()
			}
		}
	case k.Sym == ui.KeyEscape, k.Ctrl && k.Code == 24, k.Ctrl && k.Code == 25: // Ctrl+Q and Ctrl+W
		return false
	case k.Sym == ui.KeyDown, k.Sym == ui.KeyTab && !k.Shift:
		w.moveSel(1)
	case k.Sym == ui.KeyUp, k.Sym == ui.KeyTab:
		w.moveSel(-1)
	case k.Sym == ui.KeyPageDown:
		w.open((w.page + 1) % len(w.pages))
	case k.Sym == ui.KeyPageUp:
		w.open((w.page + len(w.pages) - 1) % len(w.pages))
	case k.Sym == ui.KeyLeft && r.kind != text && r.kind != colour && r.kind != hotkey && !r.add:
		w.step(r, -1)
	case k.Sym == ui.KeyRight && r.kind != text && r.kind != colour && r.kind != hotkey && !r.add:
		w.step(r, 1)
	case k.Sym == ui.KeyDelete && r.kind == list && !r.add:
		w.remove(r)
	case k.Sym == ui.KeyReturn, k.Text == ' ':
		w.activate(w.sel)
	default:
		return true
	}
	w.keepSeen()
	w.draw()
	return true
}

func (w *window) spotAt(x, y int16) int {
	return slices.IndexFunc(w.spots, func(s spot) bool { return (image.Point{X: int(x), Y: int(y)}).In(s.Rectangle) })
}

// handle reports whether the window stays open.
func (w *window) handle(ev xgb.Event) bool {
	switch e := ev.(type) {
	case xproto.ExposeEvent:
		if e.Count == 0 {
			w.draw()
		}
	case xproto.ConfigureNotifyEvent:
		if s := image.Pt(int(e.Width), int(e.Height)); s != w.size {
			w.size = s
			w.draw()
		}
	case xproto.KeyPressEvent:
		return w.key(e)
	case xproto.ButtonPressEvent:
		switch e.Detail {
		case 1:
			w.failure = ""
			if i := w.spotAt(e.EventX, e.EventY); i >= 0 {
				w.spots[i].do()
			} else {
				w.leave()
			}
		case 4:
			w.scroll -= rowH
		case 5:
			w.scroll += rowH
		default:
			return true
		}
		w.draw()
	case xproto.MotionNotifyEvent:
		if i := w.spotAt(e.EventX, e.EventY); i != w.hover {
			w.hover = i
			w.draw()
		}
	case xproto.LeaveNotifyEvent:
		if w.hover >= 0 {
			w.hover = -1
			w.draw()
		}
	case xproto.SelectionNotifyEvent:
		if w.field != nil && e.Property != 0 {
			w.field.Paste(w.x, w.win)
			w.match()
			w.draw()
		}
	case xproto.ClientMessageEvent:
		if e.Type == w.x.Atom("WM_PROTOCOLS") && e.Data.Data32[0] == uint32(w.x.Atom("WM_DELETE_WINDOW")) {
			w.leave()
			return false
		}
	}
	return true
}
