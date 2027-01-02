package menu

import (
	"image"
	"log"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const maxLabel = 420

type menu struct {
	x     *ui.X
	paint *ui.Paint
	win   xproto.Window
	gc    xproto.Gcontext
	rect  image.Rectangle // the box on the screen
	list  []entry
	ui    *ui.Menu
	asked int // the row that waits for a second click, or -1
	t     xproto.Timestamp
	run   func(xproto.Timestamp) error
	next  []entry // the submenu chosen by a row, or nil
	done  bool
	last  bool // the menu has to be drawn again
}

func newMenu(x *ui.X, theme conf.Theme, list []entry) *menu {
	m := &menu{x: x, paint: ui.NewPaint(theme), list: list, asked: -1}
	m.ui = m.build()
	m.win, m.gc = x.Window("aura-menu", true, xproto.EventMaskExposure|xproto.EventMaskButtonPress|
		xproto.EventMaskButtonRelease|xproto.EventMaskPointerMotion|xproto.EventMaskKeyPress)
	x.SetType(m.win, "POPUP_MENU")
	return m
}

// build makes the shared menu from the entries, with the row that asks for a second click.
func (m *menu) build() *ui.Menu {
	items := make([]ui.MenuItem, len(m.list))
	for i := range m.list {
		e := m.list[i]
		if e.label == "" {
			continue
		}
		label, danger := e.label, e.danger
		if i == m.asked {
			label, danger = e.confirm, true
		}
		it := ui.MenuItem{Label: m.paint.ClipText(label, ui.Small, maxLabel), Danger: danger}
		switch {
		case e.mark:
			it.Mark = ui.MarkOn
		case e.check:
			it.Mark = ui.MarkOff
		}
		if e.run != nil || len(e.submenu) > 0 {
			j := i
			it.Do = func() { m.activate(j) }
		}
		items[i] = it
	}
	return ui.NewMenu(image.Point{}, items, func() { m.done = true })
}

// activate runs the entry, or first asks for a second click if it has a question.
func (m *menu) activate(i int) {
	e := m.list[i]
	if e.confirm != "" && m.asked != i {
		m.asked = i
		sel := m.ui.Selected()
		m.ui = m.build()
		m.ui.Select(sel)
		m.done, m.last = false, true
		return
	}
	if len(e.submenu) > 0 {
		m.next = e.submenu
		m.done = true
		return
	}
	m.run = e.run
}

func (m *menu) size() image.Point { return m.ui.Size(m.paint) }

// place puts the menu at a point, on the side where there is room.
func (m *menu) place(x, y int) {
	s := m.size()
	m.rect = placed(image.Pt(x, y), s.X, s.Y, m.x.PointerScreen())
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
	s := m.rect.Size()
	img := m.paint.Begin(image.Pt(s.X+2, s.Y+2))
	m.ui.DrawAt(m.paint, img, image.Rect(1, 1, 1+s.X, 1+s.Y))
	m.x.Put(m.win, m.gc, img)
}

// choose shows the menu and returns what to run, its submenu, or neither. events is the one
// shared reader of the X connection for this process.
func (m *menu) choose(events <-chan xgb.Event) (func(xproto.Timestamp) error, []entry, xproto.Timestamp) {
	m.x.Move(m.win, m.rect.Inset(-1))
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
		return nil, nil, 0
	}
	armed := false // the button was pressed inside the menu
	for ev := range events {
		switch e := ev.(type) {
		case xproto.ExposeEvent:
			if e.Window != m.win {
				continue
			}
			m.draw()
		case xproto.MotionNotifyEvent:
			if e.Event != m.win {
				continue
			}
			if m.paint.Point(e.EventX, e.EventY) {
				if m.asked >= 0 {
					m.asked = -1
					m.ui = m.build()
				}
				m.ui.ClearSelection()
				m.draw()
			}
		case xproto.ButtonPressEvent:
			if e.Event != m.win {
				continue
			}
			armed = image.Pt(int(e.RootX), int(e.RootY)).In(m.rect)
			if !armed {
				return nil, nil, 0
			}
		case xproto.ButtonReleaseEvent:
			if e.Event != m.win {
				continue
			}
			if armed && e.Detail == 1 && m.paint.Click(e.EventX, e.EventY) {
				m.t = e.Time
				if m.done {
					return m.run, m.next, m.t
				}
				if m.last {
					m.last = false
					m.draw()
				}
			}
		case xproto.KeyPressEvent:
			if e.Event != m.win {
				continue
			}
			m.t = e.Time
			if m.ui.Key(m.x.Key(e)) {
				if m.done {
					return m.run, m.next, m.t
				}
				m.last = false
				m.draw()
			}
		}
	}
	return nil, nil, 0
}
