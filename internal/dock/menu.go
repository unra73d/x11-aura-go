package dock

import (
	"fmt"
	"image"
	"log"
	"slices"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"github.com/unra73d/x11-aura-go/internal/widget"
)

const (
	menuPx     = 14
	hintPx     = 11
	menuPad    = 6
	menuRow    = 26
	menuSep    = 9
	menuIndent = 22
	maxWindows = 20
	escapeKey  = 9 // the same keycode on every Linux X server
)

// Command is a custom menu entry from the config.
type Command struct{ Label, Shell string }

// entry is one menu line. Without an action it is plain text, and without a label a separator.
type entry struct {
	label  string
	hint   string // shown on the right
	mark   bool
	dim    bool
	danger bool
	run    func(t uint32) // t is the X time of the click
}

type Menu struct {
	item    *Item
	prompt  *Prompt // replaces the entries when set
	entries []entry
	rect    image.Rectangle // on the screen
	hover   int
	armed   bool // the button was pressed inside the menu
}

func (d *Dock) launch(it *Item) {
	if err := it.app.Launch(); err != nil {
		log.Printf("launch %s: %v", it.name, err)
	}
}

// menuID is the name used for the item in "menu." config keys.
func (it *Item) menuID() string {
	switch {
	case it.widget != "":
		return it.widget
	case it.app != nil:
		return it.app.ID
	}
	return it.class
}

func (d *Dock) menuEntries(it *Item) (list []entry) {
	section := func(add []entry) {
		if len(list) > 0 && len(add) > 0 {
			list = append(list, entry{})
		}
		list = append(list, add...)
	}

	var wins []entry
	for _, w := range it.wins[:min(len(it.wins), maxWindows)] {
		title := d.x.Title(w)
		if title == "" {
			title = it.name
		}
		wins = append(wins, entry{label: title, mark: w == d.active,
			run: func(t uint32) { d.activate(w, xproto.Timestamp(t)) }})
	}
	section(wins)
	section(d.commandEntries(it))

	var std []entry
	if it.app != nil {
		label := "Open"
		if len(it.wins) > 0 {
			label = "New window"
		}
		std = append(std, entry{label: label, run: func(uint32) { d.launch(it) }})
	}
	if n := len(it.wins); n > 0 {
		wins, label := slices.Clone(it.wins), "Close"
		if n > 1 {
			label = fmt.Sprintf("Close all (%d)", n)
		}
		std = append(std, entry{label: label, run: func(t uint32) {
			for _, w := range wins {
				d.x.Ask(w, "_NET_CLOSE_WINDOW", t, 2)
			}
		}}, entry{label: "Force quit", danger: true, run: func(uint32) {
			for _, w := range wins {
				d.x.Kill(w)
			}
		}})
	}
	section(std)
	section(d.keepEntry(it))
	return list
}

// keepEntry decides whether a program stays in the dock when it does not run.
func (d *Dock) keepEntry(it *Item) []entry {
	if it.app == nil || it.widget != "" || it.tray != nil {
		return nil
	}
	label, on := "Keep in dock", true
	if it.pinned {
		label, on = "Remove from dock", false
	}
	return []entry{{label: label, run: func(uint32) {
		if d.indexOf(it) >= 0 { // its window may have closed
			d.pin(it, on)
		}
	}}}
}

// commandEntries are the item's own commands from the config.
func (d *Dock) commandEntries(it *Item) (list []entry) {
	cmds := d.cfg.Menu[it.menuID()]
	if it.widget == "" && it.tray == nil {
		cmds = append(slices.Clone(cmds), d.cfg.Menu["*"]...)
	}
	for _, c := range cmds {
		list = append(list, entry{label: c.Label, run: func(uint32) {
			if err := apps.Start("", "/bin/sh", "-c", c.Shell); err != nil {
				log.Printf("menu command %q: %v", c.Label, err)
			}
		}})
	}
	return list
}

func (e entry) height() int {
	if e.label == "" {
		return menuSep
	}
	return menuRow
}

func (d *Dock) indexOf(it *Item) int { return slices.Index(d.items, it) }

func (d *Dock) openMenu(i int, t xproto.Timestamp) {
	if i < 0 || i >= len(d.items) {
		return
	}
	it := d.items[i]
	d.showEntries(i, d.menuEntries(it), t)
}

func (d *Dock) showEntries(i int, list []entry, t xproto.Timestamp) {
	if len(list) == 0 || i < 0 || i >= len(d.items) {
		return
	}
	w, h := d.layoutMenu(list)
	d.showMenu(&Menu{item: d.items[i], entries: list, hover: -1, rect: d.beside(i, w, h)}, t)
}

// layoutMenu shortens long labels and returns the size of the menu.
func (d *Dock) layoutMenu(list []entry) (w, h int) {
	w, h = 120, 2*menuPad
	for j := range list {
		list[j].label = d.fonts.Clip(list[j].label, menuPx, d.screen.Dx()/4)
		lw := d.fonts.Width(list[j].label, menuPx) + menuIndent + 2*menuPad + 8
		if list[j].hint != "" {
			lw += d.fonts.Width(list[j].hint, hintPx) + 16
		}
		w = max(w, lw)
		h += list[j].height()
	}
	return w, h
}

// updateMenu rebuilds the open menu. The top edge stays put if the screen has room.
func (d *Dock) updateMenu() {
	m, s := d.menu, d.screen
	if m == nil {
		return
	}
	list := d.menuEntries(m.item)
	d.setMenuEntries(list)
	_ = s
}

func (d *Dock) updateWidgetMenu(it *Item) {
	if d.menu == nil || d.menu.item != it {
		return
	}
	ws := it.wgt
	st := d.widgetState(it, ws.part)
	widget.Shared().Menu(ws.copy, st, func(list []widget.MenuEntry, err error) {
		if d.menu == nil || d.menu.item != it {
			return
		}
		if err != nil {
			ws.err = err.Error()
			d.paintItem(it)
			return
		}
		entries := d.widgetEntries(it, list)
		if len(entries) == 0 {
			d.closeMenu()
			return
		}
		d.setMenuEntries(entries)
	})
}

func (d *Dock) setMenuEntries(list []entry) {
	m, s := d.menu, d.screen
	if m == nil {
		return
	}
	w, h := d.layoutMenu(list)
	at := image.Pt(m.rect.Min.X, max(s.Min.Y, min(m.rect.Min.Y, s.Max.Y-h)))
	switch d.cfg.Position {
	case "right":
		at.X = m.rect.Max.X - w
	case "bottom":
		at.Y = max(s.Min.Y, m.rect.Max.Y-h)
	}
	at.X = max(s.Min.X, min(at.X, s.Max.X-w))
	m.entries, m.rect = list, image.Rect(at.X, at.Y, at.X+w, at.Y+h)
	m.hover, m.armed = -1, false // whatever was under the pointer may have moved
	d.x.Move(d.menuWin, m.rect)
	d.drawMenu()
}

// showMenu puts m on the screen and takes over the pointer and the keys.
func (d *Dock) showMenu(m *Menu, t xproto.Timestamp) {
	d.closePopup()
	d.setHover(-1)
	d.closePreview()
	d.x.Move(d.menuWin, m.rect)
	xproto.ConfigureWindow(d.x.Conn, d.menuWin, xproto.ConfigWindowStackMode, []uint32{xproto.StackModeAbove})
	xproto.MapWindow(d.x.Conn, d.menuWin)
	g, err := xproto.GrabPointer(d.x.Conn, false, d.menuWin,
		xproto.EventMaskButtonPress|xproto.EventMaskButtonRelease|xproto.EventMaskPointerMotion,
		xproto.GrabModeAsync, xproto.GrabModeAsync, 0, 0, t).Reply()
	if err != nil || g.Status != xproto.GrabStatusSuccess {
		xproto.UnmapWindow(d.x.Conn, d.menuWin)
		return
	}
	xproto.GrabKeyboard(d.x.Conn, false, d.menuWin, t, xproto.GrabModeAsync, xproto.GrabModeAsync).Reply()
	d.menu = m
	d.drawMenu()
}

func (d *Dock) closeMenu() {
	if d.menu == nil {
		return
	}
	m := d.menu
	if p := m.prompt; p != nil {
		p.clear()
	} else if m.item != nil && m.item.wgt != nil {
		it := m.item
		st := d.widgetState(it, it.wgt.part)
		widget.Shared().MenuOpen(it.wgt.copy, st, false, nil)
	}
	d.menu = nil
	xproto.UngrabKeyboard(d.x.Conn, 0)
	xproto.UngrabPointer(d.x.Conn, 0)
	xproto.UnmapWindow(d.x.Conn, d.menuWin)
	if d.cfg.Autohide && d.shown {
		d.hideT.Reset(d.cfg.HideDelay)
	}
}

// shoot takes a screenshot if e is the Print key, and reports whether it was. The session does not get its hotkeys
// while a menu or a popup holds the keyboard.
func (d *Dock) shoot(e xproto.KeyPressEvent) bool {
	k := d.x.Key(e)
	if k.Sym != ui.KeyPrint {
		return false
	}
	args := []string{"aura-shot"}
	if k.Shift {
		args = append(args, "-window")
	}
	if err := apps.Start("", args...); err != nil {
		log.Print(err)
		return true
	}
	time.Sleep(500 * time.Millisecond) // it reads the screen first, then waits for the keyboard
	return true
}

func (d *Dock) drawMenu() {
	m := d.menu
	img := image.NewRGBA(image.Rect(0, 0, m.rect.Dx(), m.rect.Dy()))
	bg := d.cfg.Background
	bg.A = 0xf0
	ui.Bordered(img, img.Rect, 8, bg, d.cfg.Text)
	if m.prompt != nil {
		d.drawPrompt(img)
		d.x.Put(d.menuWin, d.menuGC, img)
		return
	}
	y := menuPad
	for i, e := range m.entries {
		row := image.Rect(menuPad, y, img.Rect.Dx()-menuPad, y+e.height())
		y = row.Max.Y
		if e.label == "" {
			mid := row.Min.Y + menuSep/2
			ui.RoundRect(img, image.Rect(row.Min.X+4, mid, row.Max.X-4, mid+1), 0, d.cfg.Highlight)
			continue
		}
		if i == m.hover {
			ui.RoundRect(img, row, 5, d.cfg.Highlight)
		}
		cy := (row.Min.Y + row.Max.Y) / 2
		if e.mark {
			ui.RoundRect(img, image.Rect(row.Min.X+7, cy-3, row.Min.X+13, cy+3), 3, d.cfg.Accent)
		}
		col := d.cfg.Text
		if e.dim {
			col.A = 0x90
		}
		if e.danger {
			col = ui.Red
		}
		d.fonts.Left(img, e.label, row.Min.X+menuIndent, cy, menuPx, col)
		if e.hint != "" {
			col.A = 0x90
			d.fonts.Left(img, e.hint, row.Max.X-8-d.fonts.Width(e.hint, hintPx), cy, hintPx, col)
		}
	}
	d.x.Put(d.menuWin, d.menuGC, img)
}

// at returns the entry under a point relative to the menu, or -1.
func (m *Menu) at(x, y int16) int {
	if int(x) < 0 || int(x) >= m.rect.Dx() {
		return -1
	}
	top := menuPad
	for i, e := range m.entries {
		if int(y) >= top && int(y) < top+e.height() {
			if e.run == nil {
				return -1
			}
			return i
		}
		top += e.height()
	}
	return -1
}

// menuEvent handles input while the menu holds the pointer; it reports whether ev was used.
func (d *Dock) menuEvent(ev any) bool {
	m := d.menu
	if m == nil {
		return false
	}
	switch e := ev.(type) {
	case xproto.MotionNotifyEvent:
		if e.Event != d.menuWin {
			return true
		}
		if i := m.at(e.EventX, e.EventY); i != m.hover {
			m.hover = i
			d.drawMenu()
		}
	case xproto.ButtonPressEvent:
		p := image.Pt(int(e.EventX), int(e.EventY))
		m.armed = p.In(image.Rect(0, 0, m.rect.Dx(), m.rect.Dy()))
		if !m.armed {
			d.closeMenu()
		}
	case xproto.ButtonReleaseEvent:
		if i := m.at(e.EventX, e.EventY); m.armed && i >= 0 && e.Detail == 1 {
			run := m.entries[i].run
			d.closeMenu()
			run(uint32(e.Time))
		}
	case xproto.KeyPressEvent:
		if e.Detail == escapeKey {
			d.closeMenu()
		} else if d.shoot(e) {
			d.closeMenu()
		} else if m.prompt != nil {
			d.promptKey(e)
		}
	case xproto.SelectionNotifyEvent:
		d.paste()
	case xproto.EnterNotifyEvent, xproto.LeaveNotifyEvent:
	case xproto.ExposeEvent:
		if e.Window != d.menuWin {
			return false
		}
		d.drawMenu()
	default:
		return false
	}
	return true
}
