package settings

import (
	"image"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/notice"
	"github.com/unra73d/x11-aura-go/internal/screens"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const (
	winW, winH = 940, 680
	navW       = 210
	navRowH    = 42
	navTop     = 62
	navFoot    = 10
	headH      = 64
	pageW      = 780 // the page is not wider than this
	margin     = 24
	rowH       = 58
	itemH      = 48
	valueW     = 260
)

// row is one line of the page. Rows of a list have an index.
type row struct {
	*option
	index int  // in a list, or -1
	add   bool // the buttons below a list
	h     int
}

type window struct {
	clip *ui.Clipboard // what was copied from here
	x    *ui.X
	win  xproto.Window
	gc   xproto.Gcontext
	size image.Point
	*ui.Paint
	real conf.Theme // with the transparency, which this window does not have

	posts chan func()
	dirty bool

	pages     []page
	page      int
	rows      []row
	places    []image.Rectangle // of the rows, as they were drawn
	controls  []image.Rectangle // of their values
	sel       int
	over      int // the row under the pointer, or -1
	scroll    int
	navScroll int
	search    ui.Field
	other     ui.Field // the same keys in the other keyboard layout

	popup   popup
	control image.Rectangle // what the popup belongs to
	mouse   image.Point
	holding func(at image.Point, done bool) // follows the pointer while the button is down

	slide   *option // the slider that is being moved, and its number
	slideTo int
	dragged *option // the list with an item that is being moved
	from    int
	dragY   int
	moving  int // the monitor on the map that is being moved, plus one
	movedBy image.Point

	said    string
	bad     bool
	saidEnd *time.Timer

	icons  map[string]*image.RGBA
	fonts  map[string]*ui.Fonts
	thumbs *thumbs
	trial  *trial
}

func newWindow(x *ui.X, start string) (*window, error) {
	t := &trial{x: x}
	w := &window{x: x, trial: t, pages: pages(t), size: image.Pt(winW, winH), over: -1, posts: make(chan func(), 64),
		icons: map[string]*image.RGBA{}, fonts: map[string]*ui.Fonts{}, thumbs: &thumbs{done: map[string]*image.RGBA{}},
		saidEnd: time.NewTimer(time.Hour)}
	w.saidEnd.Stop()
	if err := w.loadTheme(); err != nil {
		log.Print(err)
	}
	w.win, w.gc = x.Window("aura-settings", false, xproto.EventMaskExposure|xproto.EventMaskButtonPress|xproto.EventMaskButtonRelease|
		xproto.EventMaskPointerMotion|xproto.EventMaskKeyPress|xproto.EventMaskStructureNotify|xproto.EventMaskLeaveWindow)
	x.SetStr(w.win, "_NET_WM_NAME", "UTF8_STRING", "Aura settings")
	x.SetStr(w.win, "WM_NAME", "STRING", "Aura settings")
	x.SetType(w.win, "NORMAL")
	x.Solid(w.win, w.Background)
	x.SetIcon(w.win, ui.LoadIcon(apps.FindIcon("aura-settings", "", 48), 48))
	x.Set32(w.win, "WM_PROTOCOLS", xproto.AtomAtom, uint32(x.Atom("WM_DELETE_WINDOW")))
	s := x.PointerScreen()
	w.size = image.Pt(min(winW, s.Dx()-40), min(winH, s.Dy()-60))
	at := s.Min.Add(s.Size().Sub(w.size).Div(2))
	x.Move(w.win, image.Rectangle{Min: at, Max: at.Add(w.size)})
	hints := make([]uint32, 18)
	hints[0] = 1<<2 | 1<<3 | 1<<4 // position, size and the smallest size
	hints[1], hints[2], hints[3], hints[4], hints[5], hints[6] = uint32(at.X), uint32(at.Y), uint32(w.size.X), uint32(w.size.Y), 700, 420
	x.Set32(w.win, "WM_NORMAL_HINTS", xproto.AtomWmSizeHints, hints...)
	w.open(w.find(start))
	x.Claim(selection, w.win)
	xproto.MapWindow(x.Conn, w.win)
	return w, nil
}

// comeBack shows the window to someone who has started the settings again.
func (w *window) comeBack() {
	if page := string(w.x.Prop(w.win, wanted, 64)); page != "" {
		w.closePopup()
		w.open(w.find(page))
		w.dirty = true
	}
	w.x.Ask(w.win, "_NET_ACTIVE_WINDOW", 2) // also when it is minimized, or on another desktop
}

// find returns the page with a name, or the first one.
func (w *window) find(name string) int {
	return max(0, slices.IndexFunc(w.pages, func(p page) bool { return strings.EqualFold(p.name, name) }))
}

func (w *window) loadTheme() error {
	t, err := conf.LoadTheme() // usable with an error too, which is returned after it is applied
	w.real = t
	if t.IconTheme != "" && w.Paint != nil && t.IconTheme != w.IconTheme {
		w.icons = map[string]*image.RGBA{}
		apps.ForgetIcons()
	}
	t.Background.A = 0xff
	if w.Paint == nil || t.Font != w.Font {
		w.Paint = ui.NewPaint(t)
	}
	w.Paint.Hold = w.hold
	w.Theme = t
	w.x.Solid(w.win, t.Background)
	return err
}

func (w *window) icon(name, label string, size int) *image.RGBA {
	key := name + "\x00" + label + "\x00" + strconv.Itoa(size)
	img, ok := w.icons[key]
	if !ok {
		if name != "" {
			img = ui.LoadIcon(apps.FindIcon(name, w.IconTheme, size), size)
		}
		if img == nil && label != "" {
			img = ui.LetterIcon(w.Bold, label, size)
		}
		w.icons[key] = img
	}
	return img
}

func (w *window) font(path string) *ui.Fonts {
	if w.fonts[path] == nil {
		if len(w.fonts) > 40 {
			clear(w.fonts)
		}
		w.fonts[path] = ui.OpenFonts(path, false)
	}
	return w.fonts[path]
}

// --- the rows ---

func (o *option) rows(w int) (l []row) {
	switch o.kind {
	case heading:
		return []row{{option: o, index: -1, h: 50}}
	case presets:
		return []row{{option: o, index: -1, h: (len(themes)+presetCols(w)-1)/presetCols(w)*(presetH+12) + 4}}
	case monitors:
		return []row{{option: o, index: -1, h: 230}}
	case list:
		for n := range o.all() {
			l = append(l, row{option: o, index: n, h: itemH})
		}
		return append(l, row{option: o, index: -1, add: true, h: 56})
	}
	return []row{{option: o, index: -1, h: rowH}}
}

const presetW, presetH = 172, 76

func presetCols(w int) int { return max(1, (w+12)/(presetW+12)) }

func (p *page) read() []option {
	if p.fresh != nil {
		p.options = p.fresh()
	}
	return p.options
}

// build makes the rows from the files: of the page, or of everything that fits the search.
func (w *window) build() {
	w.rows = nil
	width := w.pageRect().Dx()
	w.dirty = true
	if q := strings.ToLower(strings.TrimSpace(w.search.String())); q != "" {
		w.rows = w.results(q, width)
		if other := strings.ToLower(strings.TrimSpace(w.other.String())); len(w.rows) == 0 && other != "" {
			w.rows = w.results(other, width)
		}
	} else {
		options := w.pages[w.page].read()
		for i := range options {
			w.rows = append(w.rows, options[i].rows(width)...)
		}
	}
	w.sel = max(0, min(w.sel, len(w.rows)-1))
	if len(w.rows) > 0 && !w.rows[w.sel].reacts() {
		for i := range w.rows {
			if w.rows[i].reacts() {
				w.sel = i
				break
			}
		}
	}
}

func (r row) reacts() bool { return r.kind != heading && r.kind != presets && r.kind != monitors }

// results finds options by their names and explanations, on all pages.
func (w *window) results(q string, width int) (list []row) {
	has := func(texts ...string) bool {
		return slices.ContainsFunc(texts, func(s string) bool { return strings.Contains(strings.ToLower(s), q) })
	}
	for i := range w.pages {
		p := &w.pages[i]
		options, section, titled := p.read(), "", false
		for k := range options {
			o := &options[k]
			if o.kind == heading {
				section = o.label
				continue
			}
			fits := has(o.label, o.help, section, p.name)
			for _, a := range o.add {
				fits = fits || has(a.label)
			}
			if !fits {
				continue
			}
			if !titled {
				titled = true
				list = append(list, row{option: &option{kind: heading, label: p.name}, index: -1, h: 50})
			}
			list = append(list, o.rows(width)...)
		}
	}
	return list
}

func (w *window) open(page int) {
	w.closePopup()
	w.search, w.other = ui.Field{}, ui.Field{}
	w.page, w.sel, w.scroll = page, 0, 0
	if w.pages[page].name == "Screens" {
		screens.Probe(w.x)
	}
	w.build()
	w.keepNavSeen()
}

// --- what the window says ---

func (w *window) tell(s string, bad bool) {
	w.said, w.bad, w.dirty = s, bad, true
	w.saidEnd.Reset(5 * time.Second)
}

func (w *window) say(s string)  { w.tell(s, false) }
func (w *window) fail(s string) { w.tell(s, true) }

// report shows an error, if there is one, and reads the files again.
func (w *window) report(err error) {
	if err != nil {
		w.fail(err.Error())
	}
	if err := w.loadTheme(); err != nil {
		w.fail(err.Error())
	}
	w.build()
}

func (w *window) save(o *option, vals ...string) {
	if o.kind != list {
		if err := o.valid(vals[0]); err != nil {
			w.fail(o.label + ": " + err.Error())
			return
		}
	}
	w.report(o.set(vals...))
	if o.file == "theme" {
		w.forgetThumbs()
	}
}

func testNotification(w *window) {
	_, err := notice.Show(notice.Note{Icon: "aura-settings", Title: "This is a notification",
		Body: "It goes away by itself, or with a click.", Timeout: notice.Default})
	if err != nil {
		w.fail(err.Error())
	}
}

// --- changing values ---

// hold calls f with the pointer until the button is up.
func (w *window) hold(f func(at image.Point, done bool)) {
	w.holding = f
	f(w.mouse, false)
}

// step changes a value: to the next one, or to the one before.
func (w *window) step(r row, by int) {
	switch r.kind {
	case toggle:
		on, _ := strconv.ParseBool(r.get())
		w.save(r.option, strconv.FormatBool(!on))
	case number:
		n, _ := strconv.Atoi(r.get())
		w.save(r.option, strconv.Itoa(r.after(n, by)))
	case pick:
		i, n := r.current(), len(r.choices)
		id, _ := choiceName(r.choices[(i+by+n)%n])
		w.save(r.option, id)
	case list:
		if r.index >= 0 && r.key != "hotkeys" {
			w.moveItem(r.option, r.index, r.index+by)
		}
	}
}

func (w *window) moveItem(o *option, from, to int) {
	l := o.all()
	if from < 0 || from >= len(l) || to < 0 || to >= len(l) || from == to {
		return
	}
	v := l[from]
	l = slices.Insert(slices.Delete(l, from, from+1), to, v)
	w.sel += to - from
	w.save(o, l...)
}

func (w *window) removeItem(r row) {
	if l := r.all(); r.index >= 0 && r.index < len(l) {
		w.save(r.option, slices.Delete(l, r.index, r.index+1)...)
	}
}

// activate does what a click on the row or Enter does.
func (w *window) activate(i int) {
	if i < 0 || i >= len(w.rows) {
		return
	}
	r := w.rows[i]
	w.sel, w.control = i, image.Rectangle{}
	if i < len(w.controls) {
		w.control = w.controls[i]
	}
	switch r.kind {
	case toggle:
		w.step(r, 1)
	case pick:
		if w.segments(r.option) != nil {
			w.step(r, 1)
			return
		}
		var l []choice
		r.current()
		for _, c := range r.choices {
			id, name := choiceName(c)
			l = append(l, choice{id: id, label: name})
		}
		w.popup = newMenu("", l, func(w *window, c choice) { w.save(r.option, c.id) }).under(w.control, r.get())
	case chooser, button:
		r.open(w)
	case colour:
		w.popup = newPalette(w, r.option, w.control)
	case hotkey:
		w.record(r.label, r.get(), func(w *window, v string) { w.save(r.option, v) })
	case list:
		switch {
		case r.add:
			r.option.add[0].do(w, r.option)
		case r.key == "hotkeys":
			was := r.all()[r.index]
			cmd := sessionKeys()[was]
			w.record(commandName(cmd), was, func(w *window, v string) { w.setKey(was, v, cmd) })
		case r.activate != nil:
			w.control = w.places[i]
			r.activate(w, r)
		}
	}
	w.dirty = true
}

func (w *window) record(title, was string, done func(*window, string)) {
	r := &recorder{title: title, was: was, done: done}
	w.popup = r
	r.start(w)
}

// --- input ---

// keepSeen scrolls so that the chosen row is visible.
func (w *window) keepSeen() {
	y := 0
	for i, r := range w.rows {
		if i == w.sel {
			w.scroll = max(min(w.scroll, y-10), y+r.h-w.view().Dy()+10)
			return
		}
		y += r.h
	}
}

func (w *window) moveSel(by int) {
	for i := w.sel + by; i >= 0 && i < len(w.rows); i += by {
		if w.rows[i].reacts() {
			w.sel = i
			w.keepSeen()
			return
		}
	}
	if by < 0 {
		w.scroll = 0
	}
}

// key reports whether the window stays open.
func (w *window) key(e xproto.KeyPressEvent) bool {
	k := w.x.Key(e)
	alt := e.State&xproto.ModMask1 != 0
	w.dirty = true
	if p := w.popup; p != nil {
		p.key(w, k, e)
		return true
	}
	var r row
	if len(w.rows) > 0 {
		r = w.rows[w.sel]
	} else {
		r.option = &option{kind: heading}
	}
	switch {
	case k.Sym == ui.KeyEscape && len(w.search.Text) > 0:
		w.open(w.page)
	case k.Sym == ui.KeyEscape, k.Ctrl && k.Code == 24, k.Ctrl && k.Code == 25: // Ctrl+Q and Ctrl+W
		return false
	case alt && (k.Sym == ui.KeyUp || k.Sym == ui.KeyDown) && r.kind == list && !r.add:
		w.step(r, map[uint32]int{ui.KeyUp: -1, ui.KeyDown: 1}[k.Sym])
		w.keepSeen()
	case k.Sym == ui.KeyDown, k.Sym == ui.KeyTab && !k.Shift && !k.Ctrl:
		w.moveSel(1)
	case k.Sym == ui.KeyUp, k.Sym == ui.KeyTab && !k.Ctrl:
		w.moveSel(-1)
	case k.Sym == ui.KeyPageDown, k.Sym == ui.KeyTab && !k.Shift:
		w.open((w.page + 1) % len(w.pages))
	case k.Sym == ui.KeyPageUp, k.Sym == ui.KeyTab:
		w.open((w.page + len(w.pages) - 1) % len(w.pages))
	case k.Sym == ui.KeyLeft && r.kind != list && !k.Ctrl:
		w.step(r, -1)
	case k.Sym == ui.KeyRight && r.kind != list && !k.Ctrl:
		w.step(r, 1)
	case k.Sym == ui.KeyDelete && r.kind == list && !r.add:
		w.removeItem(r)
	case k.Sym == ui.KeyReturn, k.Text == ' ' && len(w.search.Text) == 0:
		w.activate(w.sel)
	default: // typing searches
		before := w.search.String()
		if w.search.Press(w.x, w.win, k, e.Time) {
			if k.Code != 55 || !k.Ctrl {
				k.Text = k.Other
				w.other.Press(w.x, w.win, k, e.Time)
			}
		}
		if w.search.String() != before {
			w.sel, w.scroll = 0, 0
			w.build()
		}
	}
	return true
}

// handle reports whether the window stays open.
func (w *window) handle(ev xgb.Event) bool {
	if w.clip != nil && w.clip.Handle(ev) {
		return true
	}
	switch e := ev.(type) {
	case xproto.ExposeEvent:
		w.dirty = true
	case xproto.ConfigureNotifyEvent:
		if s := image.Pt(int(e.Width), int(e.Height)); s != w.size {
			w.size = s
			w.build()
		}
	case xproto.KeyPressEvent:
		return w.key(e)
	case xproto.ButtonPressEvent:
		w.mouse, w.dirty = image.Pt(int(e.EventX), int(e.EventY)), true
		switch e.Detail {
		case 1:
			w.said = ""
			w.Click(e.EventX, e.EventY)
		case 4, 5:
			by := int(e.Detail)*2 - 9
			if s, ok := w.popup.(scroller); ok {
				s.wheel(w, by*3)
			} else if w.popup == nil {
				if w.overNav(w.mouse) {
					w.scrollNav(by * 60)
				} else {
					w.scroll += by * 60
				}
			}
		}
	case xproto.ButtonReleaseEvent:
		if f := w.holding; f != nil && e.Detail == 1 {
			w.holding, w.dirty = nil, true
			f(image.Pt(int(e.EventX), int(e.EventY)), true)
		}
	case xproto.MotionNotifyEvent:
		w.mouse = image.Pt(int(e.EventX), int(e.EventY))
		if w.holding != nil {
			w.holding(w.mouse, false)
			w.dirty = true
			break
		}
		over := slices.IndexFunc(w.places, func(r image.Rectangle) bool { return w.mouse.In(r) && w.mouse.In(w.view()) })
		if w.Point(e.EventX, e.EventY) || over != w.over {
			w.over, w.dirty = over, true
		}
	case xproto.LeaveNotifyEvent:
		if w.holding == nil && (w.Leave() || w.over >= 0) {
			w.over, w.dirty = -1, true
		}
	case xproto.SelectionNotifyEvent:
		if e.Property == 0 {
			break
		}
		w.dirty = true
		if p, ok := w.popup.(paster); ok {
			p.paste(w)
		} else if w.popup == nil {
			w.search.Paste(w.x, w.win)
			w.build()
		}
	case xproto.MappingNotifyEvent:
		if w.pages[w.page].name == "Keyboard" && w.popup == nil {
			w.build()
		}
	case xproto.ClientMessageEvent:
		if e.Type == w.x.Atom("WM_PROTOCOLS") && e.Data.Data32[0] == uint32(w.x.Atom("WM_DELETE_WINDOW")) {
			return false
		}
	}
	return true
}

// second runs every second while a new arrangement of the monitors is on trial.
func (w *window) second() {
	if time.Now().After(w.trial.end) {
		w.report(w.trial.back())
	}
	w.dirty = true
}
