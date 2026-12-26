package main

import (
	"image"
	"image/color"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/screens"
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

type window struct {
	x    *ui.X
	win  xproto.Window
	gc   xproto.Gcontext
	size image.Point
	*ui.Paint

	pages  []page
	page   int
	rows   []row
	sel    int
	scroll int

	field   *ui.Field // the value being edited in the row sel
	record  bool      // the next keys become the hotkey
	matches []*apps.App
	failure string
	icons   map[string]*image.RGBA
	trial   *trial
}

func newWindow(x *ui.X, start string) (*window, error) {
	t := &trial{x: x}
	w := &window{x: x, trial: t, pages: pages(t), size: image.Pt(winW, winH), icons: map[string]*image.RGBA{}}
	if err := w.loadTheme(); err != nil {
		return nil, err
	}
	w.win, w.gc = x.Window("aura-settings", false, xproto.EventMaskExposure|xproto.EventMaskButtonPress|
		xproto.EventMaskPointerMotion|xproto.EventMaskKeyPress|xproto.EventMaskStructureNotify|xproto.EventMaskLeaveWindow)
	x.SetStr(w.win, "_NET_WM_NAME", "UTF8_STRING", "Aura settings")
	x.SetStr(w.win, "WM_NAME", "STRING", "Aura settings")
	x.SetType(w.win, "NORMAL")
	x.SetIcon(w.win, ui.LoadIcon(apps.FindIcon("aura-settings", "", 48), 48))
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
			w.open(i)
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
	t.Background.A = 0xff
	if w.Paint == nil || t.Font != w.Font {
		w.Paint = ui.NewPaint(t)
	}
	w.Theme = t
	return nil
}

// build makes the rows of the page from the files.
func (w *window) build() {
	w.rows = nil
	if p := &w.pages[w.page]; p.fresh != nil {
		p.options = p.fresh()
	}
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
	if w.rows[w.sel].kind == heading && w.sel < len(w.rows)-1 {
		w.sel++
	}
}

func (w *window) open(page int) {
	w.leave()
	w.page, w.sel, w.scroll, w.failure = page, 0, 0, ""
	if w.pages[page].fresh != nil {
		screens.Probe(w.x)
	}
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

func (w *window) height() (h int) {
	for _, r := range w.rows {
		h += r.h
	}
	return h + len(w.matches)*itemH
}

// view is the part of the window where the rows are.
func (w *window) view() image.Rectangle { return image.Rect(navW, 64, w.size.X, w.size.Y-36) }

func (w *window) draw() {
	img := w.Begin(w.size)
	ui.RoundRect(img, img.Rect, 0, w.Background)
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
				w.Button(part, m, w.Thin.Clip(a.Local, textPx, valueW-20), func() { w.addItem(r.option, a.ID) })
				y += itemH
			}
		}
	}
	if h := w.height(); h > v.Dy() {
		long := v.Dy() * v.Dy() / h
		top := v.Min.Y + w.scroll*(v.Dy()-long)/(h-v.Dy())
		ui.RoundRect(img, image.Rect(v.Max.X-8, top, v.Max.X-4, top+long), 2, w.Highlight)
	}
	w.ClipSpots(0, v)

	ui.RoundRect(img, image.Rect(0, 0, navW, w.size.Y), 0, ui.Fade(w.Highlight, w.Highlight.A/4))
	for i, p := range w.pages {
		r := image.Rect(10, 14+i*42, navW-10, 14+i*42+38)
		hover := w.Spot(r, func() { w.open(i) })
		if i == w.page {
			ui.RoundRect(img, r, 8, w.Highlight)
		} else if hover {
			ui.RoundRect(img, r, 8, ui.Fade(w.Highlight, w.Highlight.A/2))
		}
		w.Thin.Left(img, p.name, r.Min.X+14, (r.Min.Y+r.Max.Y)/2, textPx, w.Text)
	}
	w.Bold.Left(img, w.pages[w.page].name, navW+margin, 34, 22, w.Text)
	if w.failure != "" {
		w.Thin.Left(img, w.Thin.Clip(w.failure, 13, v.Dx()-2*margin), navW+margin, w.size.Y-18, 13, ui.Red)
	}
	w.drawTrial(img)
	w.x.Put(w.win, w.gc, img)
}

func (w *window) drawRow(img *image.RGBA, i int, r row, at image.Rectangle) {
	mid := (at.Min.Y + at.Max.Y) / 2
	if r.kind == heading {
		w.Bold.Left(img, r.label, at.Min.X, mid+6, textPx, w.Accent)
		return
	}
	if i == w.sel {
		ui.RoundRect(img, image.Rect(at.Min.X-12, mid-10, at.Min.X-9, mid+10), 1.5, w.Accent)
	}
	if r.kind == list && !r.add {
		w.drawItem(img, i, r, at)
		return
	}
	room := at.Dx() - valueW - 16
	if r.help == "" {
		w.Thin.Left(img, w.Thin.Clip(r.label, textPx, room), at.Min.X, mid, textPx, w.Text)
	} else {
		w.Thin.Left(img, w.Thin.Clip(r.label, textPx, room), at.Min.X, mid-9, textPx, w.Text)
		w.Thin.Left(img, w.Thin.Clip(r.help, helpPx, room), at.Min.X, mid+10, helpPx, ui.Fade(w.Text, 0x90))
	}
	box := image.Rect(at.Max.X-valueW, mid-17, at.Max.X, mid+17)
	choose := func(by int) func() { return func() { w.leave(); w.sel = i; w.step(w.rows[i], by) } }
	switch r.kind {
	case toggle:
		on, _ := strconv.ParseBool(r.get())
		sw := image.Rect(box.Max.X-46, mid-13, box.Max.X, mid+13)
		w.Spot(at, func() { w.activate(i) })
		c, x := w.Highlight, sw.Min.X+13
		if on {
			c, x = w.Accent, sw.Max.X-13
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
		w.Button(img, image.Rect(box.Min.X, box.Min.Y, box.Min.X+34, box.Max.Y), less, choose(-1))
		w.Button(img, image.Rect(box.Max.X-34, box.Min.Y, box.Max.X, box.Max.Y), more, choose(1))
		w.Thin.Center(img, w.Thin.Clip(label, textPx, valueW-80), (box.Min.X+box.Max.X)/2, mid, textPx, valueW-76, w.Text)
	default:
		w.Spot(box, func() {
			if w.field == nil || w.sel != i {
				w.activate(i)
			}
		})
		ui.RoundRect(img, box, 6, ui.Fade(w.Highlight, w.Highlight.A/2))
		in := image.Rect(box.Min.X+10, box.Min.Y, box.Max.X-10, box.Max.Y)
		if r.kind == colour {
			v := r.get()
			if w.field != nil && w.sel == i {
				v = strings.TrimSpace(w.field.String())
			}
			if c, err := conf.ParseColor(v); err == nil {
				sq := image.Rect(box.Max.X-30, mid-11, box.Max.X-8, mid+11)
				ui.RoundRect(img, sq.Inset(-1), 5, ui.Fade(w.Text, 0x60))
				ui.RoundRect(img, sq, 4, c)
			}
			in.Max.X -= 28
		}
		switch {
		case w.field != nil && w.sel == i:
			w.field.Draw(img, w.Thin, in, textPx, w.Text, w.Accent)
		case w.record && w.sel == i:
			w.Thin.Left(img, "Press the keys…", in.Min.X, mid, textPx, w.Accent)
		case r.add:
			hint := "Type to add"
			if r.key == "item" {
				hint = "Type to search"
			}
			w.Thin.Left(img, hint, in.Min.X, mid, textPx, ui.Fade(w.Text, 0x70))
		default:
			w.Thin.Left(img, w.Thin.Clip(r.get(), textPx, in.Dx()), in.Min.X, mid, textPx, w.Text)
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
	w.Thin.Left(img, w.Thin.Clip(name, textPx, at.Max.X-x-120), x, mid, textPx, w.Text)
	small := func(k int, label string, do func()) {
		w.Button(img, image.Rect(at.Max.X-34*k+4, mid-15, at.Max.X-34*(k-1), mid+15), label, func() { w.leave(); w.sel = i; do() })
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
		if w.icons[id] = ui.LoadIcon(apps.FindIcon(a.Icon, w.IconTheme, 24), 24); w.icons[id] == nil {
			w.icons[id] = ui.LetterIcon(w.Bold, a.Local, 24)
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
			if !w.Click(e.EventX, e.EventY) {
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
		if w.Point(e.EventX, e.EventY) {
			w.draw()
		}
	case xproto.LeaveNotifyEvent:
		if w.Leave() {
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

// tick runs every second while a new arrangement of the monitors is on trial.
func (w *window) tick() {
	if time.Now().After(w.trial.end) {
		if err := w.trial.back(); err != nil {
			w.failure = err.Error()
		}
		w.build()
	}
	w.draw()
}
