package menu

import (
	"image"
	"log"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// The same look as the menus of the dock.
const (
	px     = 14
	pad    = 6
	rowH   = 26
	sepH   = 9
	indent = 22
	minW   = 160
	maxW   = 420
)

type menu struct {
	x     *ui.X
	theme conf.Theme
	fonts *ui.Fonts
	win   xproto.Window
	gc    xproto.Gcontext
	rect  image.Rectangle // on the screen
	list  []entry
	hover int
	asked int // waits for a second click, or -1
}

func newMenu(x *ui.X, theme conf.Theme, list []entry) *menu {
	m := &menu{x: x, theme: theme, fonts: ui.OpenFonts(theme.Font, true), list: list, hover: -1, asked: -1}
	m.win, m.gc = x.Window("aura-menu", true, xproto.EventMaskExposure|xproto.EventMaskButtonPress|
		xproto.EventMaskButtonRelease|xproto.EventMaskPointerMotion|xproto.EventMaskKeyPress)
	x.SetType(m.win, "POPUP_MENU")
	return m
}

func (e entry) height() int {
	if e.label == "" {
		return sepH
	}
	return rowH
}

func (m *menu) size() (w, h int) {
	w, h = minW, 2*pad
	for i := range m.list {
		e := &m.list[i]
		e.label = m.fonts.Clip(e.label, px, maxW)
		w = max(w, max(m.fonts.Width(e.label, px), m.fonts.Width(e.confirm, px))+indent+2*pad+12)
		h += e.height()
	}
	return w, h
}

// place puts the menu at a point, on the side where there is room.
func (m *menu) place(x, y int) {
	w, h := m.size()
	m.rect = placed(image.Pt(x, y), w, h, m.x.PointerScreen())
}

func placed(p image.Point, w, h int, s image.Rectangle) image.Rectangle {
	if p.X+w > s.Max.X {
		p.X -= w
	}
	if p.Y+h > s.Max.Y {
		p.Y -= h
	}
	p.X, p.Y = max(s.Min.X, min(p.X, s.Max.X-w)), max(s.Min.Y, min(p.Y, s.Max.Y-h))
	return image.Rectangle{Min: p, Max: p.Add(image.Pt(w, h))}
}

func (m *menu) draw() {
	img := image.NewRGBA(image.Rect(0, 0, m.rect.Dx(), m.rect.Dy()))
	bg := m.theme.Background
	bg.A = 0xf0
	ui.Bordered(img, img.Rect, 8, bg, m.theme.Text)
	y := pad
	for i, e := range m.list {
		row := image.Rect(pad, y, img.Rect.Dx()-pad, y+e.height())
		y = row.Max.Y
		if e.label == "" {
			mid := row.Min.Y + sepH/2
			ui.RoundRect(img, image.Rect(row.Min.X+4, mid, row.Max.X-4, mid+1), 0, m.theme.Highlight)
			continue
		}
		if i == m.hover {
			ui.RoundRect(img, row, 5, m.theme.Highlight)
		}
		cy := (row.Min.Y + row.Max.Y) / 2
		if e.mark {
			ui.RoundRect(img, image.Rect(row.Min.X+7, cy-3, row.Min.X+13, cy+3), 3, m.theme.Accent)
		}
		label, c := e.label, m.theme.Text
		if i == m.asked {
			label = e.confirm
		}
		if e.danger || i == m.asked {
			c = ui.Red
		}
		m.fonts.Left(img, label, row.Min.X+indent, cy, px, c)
	}
	m.x.Put(m.win, m.gc, img)
}

// at returns the entry under a point relative to the menu, or -1.
func (m *menu) at(x, y int) int {
	if x < 0 || x >= m.rect.Dx() {
		return -1
	}
	top := pad
	for i, e := range m.list {
		if y >= top && y < top+e.height() {
			if e.run == nil {
				return -1
			}
			return i
		}
		top += e.height()
	}
	return -1
}

// step returns the next entry up or down that can be chosen.
func (m *menu) step(by int) int {
	n := len(m.list)
	i := m.hover
	if i < 0 && by < 0 {
		i = 0
	}
	for range n {
		i = (i + by + n) % n
		if m.list[i].run != nil {
			return i
		}
	}
	return -1
}

// press reports whether the entry is chosen: some ask for a second click first.
func (m *menu) press(i int) bool {
	if m.list[i].confirm != "" && m.asked != i {
		m.asked = i
		m.draw()
		return false
	}
	return true
}

func (m *menu) point(i int) {
	if i != m.hover {
		m.hover, m.asked = i, -1
		m.draw()
	}
}

// choose shows the menu and returns what to run, or nil.
func (m *menu) choose() (func(xproto.Timestamp) error, xproto.Timestamp) {
	m.x.Move(m.win, m.rect)
	m.x.Raise(m.win)
	m.draw()
	defer func() {
		xproto.UngrabKeyboard(m.x.Conn, 0)
		xproto.UngrabPointer(m.x.Conn, 0)
		xproto.DestroyWindow(m.x.Conn, m.win)
		m.x.Sync()
	}()
	// The window manager holds the pointer until the button that opened the menu is let go.
	if !m.x.TakeInput(m.win, 0) {
		log.Print("another program holds the pointer or the keyboard")
		return nil, 0
	}
	armed := false // the button was pressed inside the menu
	for ev := range m.x.Events() {
		switch e := ev.(type) {
		case xproto.ExposeEvent:
			m.draw()
		case xproto.MotionNotifyEvent:
			m.point(m.at(int(e.EventX), int(e.EventY)))
		case xproto.ButtonPressEvent:
			armed = image.Pt(int(e.RootX), int(e.RootY)).In(m.rect)
			if !armed {
				return nil, 0
			}
		case xproto.ButtonReleaseEvent:
			if i := m.at(int(e.EventX), int(e.EventY)); armed && i >= 0 && e.Detail == 1 && m.press(i) {
				return m.list[i].run, e.Time
			}
		case xproto.KeyPressEvent:
			switch m.x.Key(e).Sym {
			case ui.KeyEscape:
				return nil, 0
			case ui.KeyDown:
				m.point(m.step(1))
			case ui.KeyUp:
				m.point(m.step(-1))
			case ui.KeyReturn:
				if m.hover >= 0 && m.press(m.hover) {
					return m.list[m.hover].run, e.Time
				}
			}
		}
	}
	return nil, 0
}
