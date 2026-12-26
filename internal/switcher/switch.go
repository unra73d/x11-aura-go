package switcher

import (
	"cmp"
	"image"
	"log"
	"runtime/debug"
	"slices"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const (
	cellW, cellH = 148, 124
	iconPx       = 64
	namePx       = 13
	titlePx      = 16
	pad          = 14
	titleH       = 40

	allMods = xproto.ModMaskShift | xproto.ModMaskControl | xproto.ModMask1 | xproto.ModMask4
)

// entry is a window in the list.
type entry struct {
	win         xproto.Window
	name, title string // of the program, and of the window
	icon        *image.RGBA
	hidden      bool // minimized
}

type switcher struct {
	x   *ui.X
	cfg *Config
	win xproto.Window
	gc  xproto.Gcontext

	bold, thin *ui.Fonts
	mods       uint16
	code       xproto.Keycode
	recent     []xproto.Window // the last used one first

	open   bool
	sticky bool // Enter chooses, and not letting go of the keys
	list   []*entry
	at     int
	rect   image.Rectangle
	cols   int
	rows   int // that fit on the screen
	top    int // the first visible row
}

func newSwitcher(x *ui.X) *switcher {
	s := &switcher{x: x}
	s.win, s.gc = x.Window("aura-switch", true, xproto.EventMaskExposure)
	x.SetType(s.win, "DIALOG")
	xproto.ChangeWindowAttributes(x.Conn, x.Root, xproto.CwEventMask, []uint32{xproto.EventMaskPropertyChange})
	for _, v := range slices.Backward(x.Prop32(x.Root, "_NET_CLIENT_LIST_STACKING")) {
		s.recent = append(s.recent, xproto.Window(v))
	}
	s.used()
	return s
}

func (s *switcher) apply(cfg *Config) {
	s.close()
	s.cfg = cfg
	s.bold, s.thin = ui.OpenFonts(cfg.Font, true), ui.OpenFonts(cfg.Font, false)
	s.grab()
}

func (s *switcher) grab() {
	var mods uint16
	var code xproto.Keycode
	if s.cfg.Key != "none" {
		m, sym, _ := ui.ParseHotkey(s.cfg.Key)
		mods, code = m, s.x.Code(sym)
	}
	if mods == s.mods && code == s.code && code != 0 {
		return // letting go for a moment would give the key to another program
	}
	s.x.UngrabAll()
	s.mods, s.code = mods, code
	if s.cfg.Key == "none" {
		return
	}
	if err := s.x.Grab(mods, code); err != nil {
		log.Printf("key %s: %v", s.cfg.Key, err)
	}
	if mods&xproto.ModMaskShift == 0 {
		if err := s.x.Grab(mods|xproto.ModMaskShift, code); err != nil {
			log.Printf("key shift+%s: %v", s.cfg.Key, err)
		}
	}
	s.x.Sync()
}

func (s *switcher) active() xproto.Window {
	if v := s.x.Prop32(s.x.Root, "_NET_ACTIVE_WINDOW"); len(v) > 0 {
		return xproto.Window(v[0])
	}
	return 0
}

// used remembers that the active window was used last.
func (s *switcher) used() {
	if w := s.active(); w != 0 {
		s.recent = first(s.recent, w)
	}
}

// first puts w at the start of the list.
func first(list []xproto.Window, w xproto.Window) []xproto.Window {
	return append([]xproto.Window{w}, slices.DeleteFunc(slices.Clone(list), func(o xproto.Window) bool { return o == w })...)
}

// inOrder sorts the open windows: the last used one first, and new ones that were never used at the end.
func inOrder(open, recent []xproto.Window) []xproto.Window {
	list := slices.Clone(open)
	place := func(w xproto.Window) int {
		if i := slices.Index(recent, w); i >= 0 {
			return i
		}
		return len(recent)
	}
	slices.SortStableFunc(list, func(a, b xproto.Window) int { return cmp.Compare(place(a), place(b)) })
	return list
}

func (s *switcher) clients() (list []xproto.Window) {
	for _, v := range s.x.Prop32(s.x.Root, "_NET_CLIENT_LIST") {
		list = append(list, xproto.Window(v))
	}
	return list
}

func (s *switcher) read() {
	open := s.clients()
	s.recent = slices.DeleteFunc(s.recent, func(w xproto.Window) bool { return !slices.Contains(open, w) })
	s.list = nil
	known := map[string]*apps.App{}
	for _, w := range inOrder(open, s.recent) {
		if s.x.Skip(w) {
			continue
		}
		instance, class := s.x.Class(w)
		key := instance + "\x00" + class
		a, ok := known[key]
		if !ok {
			a = apps.ForWindow(instance, class)
			known[key] = a
		}
		e := &entry{win: w, name: class, title: s.x.Title(w), hidden: s.x.HasAtom(w, "_NET_WM_STATE", "_NET_WM_STATE_HIDDEN")}
		if a != nil {
			e.name = a.Local
			e.icon = ui.LoadIcon(apps.FindIcon(a.Icon, s.cfg.IconTheme, iconPx), iconPx)
		}
		if e.icon == nil {
			e.icon = s.x.WindowIcon(w, iconPx)
		}
		e.name = cmp.Or(e.name, e.title, "?")
		if e.icon == nil {
			e.icon = ui.LetterIcon(s.bold, e.name, iconPx)
		}
		s.list = append(s.list, e)
	}
}

// grid tells how many cells go side by side, and how many rows are visible.
func grid(n int, screen image.Point) (cols, rows int) {
	cols = max(1, min(n, (screen.X*9/10-2*pad)/cellW))
	rows = (n + cols - 1) / cols
	return cols, max(1, min(rows, (screen.Y*9/10-2*pad-titleH)/cellH))
}

// show opens the window. t is the time of the key press, or 0.
func (s *switcher) show(t xproto.Timestamp, held uint16, by int, sticky bool) {
	if s.open {
		s.move(by)
		return
	}
	s.read()
	if len(s.list) == 0 {
		return
	}
	k, err := xproto.GrabKeyboard(s.x.Conn, false, s.x.Root, t, xproto.GrabModeAsync, xproto.GrabModeAsync).Reply()
	if err != nil || k.Status != xproto.GrabStatusSuccess {
		return // a menu of another program is open
	}
	s.open, s.sticky, s.at, s.top = true, sticky || held&^xproto.ModMaskShift == 0, 0, 0
	if s.list[0].win == s.active() || by < 0 {
		s.at = (by + len(s.list)) % len(s.list)
	}
	s.place()
	if s.released() { // a quick press needs no window
		s.choose(t)
		return
	}
	s.x.Raise(s.win)
	s.draw()
	xproto.GrabPointer(s.x.Conn, false, s.win, xproto.EventMaskButtonPress|xproto.EventMaskPointerMotion,
		xproto.GrabModeAsync, xproto.GrabModeAsync, 0, 0, t).Reply()
}

func (s *switcher) place() {
	screen := s.x.PointerScreen()
	s.cols, s.rows = grid(len(s.list), screen.Size())
	size := image.Pt(max(420, s.cols*cellW+2*pad), s.rows*cellH+2*pad+titleH)
	at := screen.Min.Add(screen.Size().Sub(size).Div(2))
	s.rect = image.Rectangle{Min: at, Max: at.Add(size)}
	s.x.Move(s.win, s.rect)
	s.move(0)
}

// released reports whether the keys that hold the window open are up.
func (s *switcher) released() bool {
	if s.sticky {
		return false
	}
	p, err := xproto.QueryPointer(s.x.Conn, s.x.Root).Reply()
	return err != nil || p.Mask&(s.mods&^xproto.ModMaskShift) == 0
}

func (s *switcher) close() {
	if !s.open {
		return
	}
	s.open, s.list = false, nil
	xproto.UngrabKeyboard(s.x.Conn, 0)
	xproto.UngrabPointer(s.x.Conn, 0)
	xproto.UnmapWindow(s.x.Conn, s.win)
	s.x.Sync()
	debug.FreeOSMemory()
}

func (s *switcher) choose(t xproto.Timestamp) {
	w, active := s.list[s.at].win, s.active()
	s.close()
	s.x.Ask(w, "_NET_ACTIVE_WINDOW", 2, uint32(t), uint32(active))
	s.x.Sync()
}

func (s *switcher) move(by int) {
	n := len(s.list)
	s.at = ((s.at+by)%n + n) % n
	row := s.at / s.cols
	s.top = max(min(s.top, row), row-s.rows+1)
}

// cell is where window i is drawn. The last row is in the middle, like the others.
func (s *switcher) cell(i int) image.Rectangle {
	row := i / s.cols
	inRow := min(s.cols, len(s.list)-row*s.cols)
	left := (s.rect.Dx() - inRow*cellW) / 2
	at := image.Pt(left+i%s.cols*cellW, pad+(row-s.top)*cellH)
	return image.Rectangle{Min: at, Max: at.Add(image.Pt(cellW, cellH))}
}

func (s *switcher) visible(i int) bool { r := i / s.cols; return r >= s.top && r < s.top+s.rows }

func (s *switcher) under(x, y int16) int {
	for i := range s.list {
		if s.visible(i) && (image.Point{X: int(x), Y: int(y)}).In(s.cell(i)) {
			return i
		}
	}
	return -1
}

// label is the name under an icon: of the program, or of the window if the program has more of them.
func (s *switcher) label(e *entry) string {
	for _, o := range s.list {
		if o != e && o.name == e.name && e.title != "" {
			return e.title
		}
	}
	return e.name
}

func (s *switcher) draw() {
	img := image.NewRGBA(image.Rectangle{Max: s.rect.Size()})
	bg := s.cfg.Background
	bg.A = max(bg.A, 0xec)
	ui.Bordered(img, img.Rect, 14, bg, s.cfg.Text)
	for i, e := range s.list {
		if !s.visible(i) {
			continue
		}
		r := s.cell(i)
		if i == s.at {
			ui.RoundRect(img, r.Inset(3), 10, s.cfg.Highlight)
		}
		mid, y := (r.Min.X+r.Max.X)/2, r.Min.Y+14
		ui.DrawIcon(img, e.icon, image.Rect(mid-iconPx/2, y, mid+iconPx/2, y+iconPx))
		text := s.cfg.Text
		if e.hidden {
			text.A = 0x80
		}
		s.thin.Center(img, s.thin.Clip(s.label(e), namePx, cellW-20), mid, y+iconPx+20, namePx, cellW-16, text)
	}
	e := s.list[s.at]
	title := cmp.Or(e.title, e.name)
	if e.hidden {
		title += " (minimized)"
	}
	w := s.rect.Dx()
	s.thin.Center(img, s.thin.Clip(title, titlePx, w-4*pad), w/2, s.rect.Dy()-pad-titleH/2+4, titlePx, w-2*pad, s.cfg.Text)
	s.x.Put(s.win, s.gc, img)
}

func (s *switcher) key(e xproto.KeyPressEvent) {
	k := s.x.Key(e)
	switch {
	case e.Detail == s.code, k.Sym == ui.KeyTab:
		if k.Shift {
			s.move(-1)
		} else {
			s.move(1)
		}
	case k.Sym == ui.KeyRight:
		s.move(1)
	case k.Sym == ui.KeyLeft:
		s.move(-1)
	case k.Sym == ui.KeyDown:
		if s.at+s.cols < len(s.list) {
			s.move(s.cols)
		}
	case k.Sym == ui.KeyUp:
		if s.at >= s.cols {
			s.move(-s.cols)
		}
	case k.Sym == ui.KeyHome:
		s.move(-s.at)
	case k.Sym == ui.KeyEnd:
		s.move(len(s.list) - 1 - s.at)
	case k.Sym == ui.KeyReturn:
		s.choose(e.Time)
		return
	case k.Sym == ui.KeyEscape:
		s.close()
		return
	case k.Sym == ui.KeyDelete:
		s.x.Ask(s.list[s.at].win, "_NET_CLOSE_WINDOW", uint32(e.Time), 2)
		return
	default:
		return
	}
	s.draw()
}

// gone takes closed windows out of the open list.
func (s *switcher) gone() {
	open := s.clients()
	n, before := len(s.list), 0
	for _, e := range s.list[:s.at] {
		if !slices.Contains(open, e.win) {
			before++
		}
	}
	s.list = slices.DeleteFunc(s.list, func(e *entry) bool { return !slices.Contains(open, e.win) })
	if len(s.list) == n {
		return
	}
	if len(s.list) == 0 {
		s.close()
		return
	}
	s.at = min(s.at-before, len(s.list)-1)
	s.place()
	s.draw()
}

func (s *switcher) handle(ev xgb.Event) {
	switch e := ev.(type) {
	case xproto.KeyPressEvent:
		if s.open {
			s.key(e)
			return
		}
		by := 1
		if e.State&xproto.ModMaskShift != 0 && s.mods&xproto.ModMaskShift == 0 {
			by = -1
		}
		s.show(e.Time, e.State&allMods, by, false)
	case xproto.KeyReleaseEvent:
		if s.open && s.released() {
			s.choose(e.Time)
		}
	case xproto.MotionNotifyEvent:
		if i := s.under(e.EventX, e.EventY); s.open && i >= 0 && i != s.at {
			s.at = i
			s.draw()
		}
	case xproto.ButtonPressEvent:
		if !s.open {
			return
		}
		switch i := s.under(e.EventX, e.EventY); {
		case e.Detail == 4:
			s.move(-1)
			s.draw()
		case e.Detail == 5:
			s.move(1)
			s.draw()
		case e.Detail == 1 && i >= 0:
			s.at = i
			s.choose(e.Time)
		case !(image.Point{X: int(e.EventX), Y: int(e.EventY)}).In(image.Rectangle{Max: s.rect.Size()}):
			s.close()
		}
	case xproto.PropertyNotifyEvent:
		switch e.Atom {
		case s.x.Atom("_NET_ACTIVE_WINDOW"):
			s.used()
		case s.x.Atom("_NET_CLIENT_LIST"):
			if s.open {
				s.gone()
			}
		}
	case xproto.ExposeEvent:
		if s.open && e.Count == 0 {
			s.draw()
		}
	case xproto.MappingNotifyEvent:
		if e.Request != xproto.MappingPointer {
			s.grab()
		}
	}
}
