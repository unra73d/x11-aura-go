package deskwidget

import (
	"image"
	"log"
	"slices"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/desk"
	"github.com/unra73d/x11-aura-go/internal/screens"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// drag is a left button held on a widget, from the press to the release.
type drag struct {
	it    *item
	off   image.Point // pointer from the content top-left
	moved bool
}

// widgetMenu is the popup of one widget: Edit in the normal mode, sizes while editing.
type widgetMenu struct {
	m     *ui.Menu
	w, h  int
	armed bool // the button was pressed inside the menu
}

// itemAtWin gives the widget whose window is w, or nil.
func (v *view) itemAtWin(w xproto.Window) *item {
	for _, it := range v.items {
		if it.win != nil && it.win.id == w && w != 0 {
			return it
		}
	}
	return nil
}

// monitorAt gives the monitor that contains p, or nil.
func (v *view) monitorAt(p image.Point) *screens.Output {
	for _, o := range v.monitors {
		if o.On && p.In(o.Area()) {
			return o
		}
	}
	return nil
}

// setPlace keeps the placement list in step with what a drag or a size change saved.
func (v *view) setPlace(p desk.Placement) {
	for i := range v.places {
		if v.places[i].ID == p.ID {
			v.places[i] = p
			return
		}
	}
}

// editPlace applies a local change at once and queues its write to the store worker.
func (v *view) editPlace(it *item, p desk.Placement) {
	p.ID = it.id
	it.place = p
	v.setPlace(p)
	v.store.push(storeJob{kind: jobSet, place: p})
}

// press starts a drag on the left button, deletes through the trash button or opens the widget menu.
func (v *view) press(e xproto.ButtonPressEvent) {
	if v.drag != nil {
		return
	}
	if v.closeAtWin(e.Event) != nil {
		if e.Detail == 1 {
			v.stopEditing()
		}
		return
	}
	it := v.itemAtWin(e.Event)
	if it == nil || it.win.at.Empty() {
		return
	}
	p := image.Pt(int(e.RootX), int(e.RootY))
	if v.editing {
		if e.Detail == 1 {
			if p.In(trashRect(it.win.at.Min)) {
				v.removeItem(it)
				return
			}
			v.drag = &drag{it: it, off: p.Sub(it.win.at.Min)}
		} else if e.Detail == 3 {
			v.openMenu(it, p, e.Time)
		}
		return
	}
	if e.Detail == 3 {
		v.openMenu(it, p, e.Time)
	}
}

// motion moves the window of the dragged widget with the pointer.
func (v *view) motion(e xproto.MotionNotifyEvent) {
	d := v.drag
	if d == nil {
		return
	}
	p := image.Pt(int(e.RootX), int(e.RootY))
	content := p.Sub(d.off)
	if !d.moved && content == d.it.win.at.Min {
		return
	}
	d.moved = true
	r := image.Rectangle{Min: content, Max: content.Add(d.it.win.at.Size())}
	d.it.win.at = r
	xproto.ConfigureWindow(v.x.Conn, d.it.win.id, xproto.ConfigWindowX|xproto.ConfigWindowY,
		[]uint32{uint32(r.Min.X - ui.ShadowPad), uint32(r.Min.Y - ui.ShadowPad)})
}

// release ends the drag and saves the new place of the widget, or does nothing for a click.
func (v *view) release(e xproto.ButtonReleaseEvent) {
	d := v.drag
	if d == nil || e.Detail != 1 {
		return
	}
	v.drag = nil
	if !d.moved {
		return
	}
	it := d.it
	if v.itemForCopy(it.copy) != it {
		return
	}
	p := image.Pt(int(e.RootX), int(e.RootY))
	content := p.Sub(d.off)
	mon := v.monitorAt(p)
	if mon == nil {
		mon = v.monitorAt(content)
	}
	if mon == nil {
		mon = it.mon
	}
	if mon == nil {
		v.attach(it, false, false)
		return
	}
	place := it.place
	place.Monitor = mon.Key()
	place.X, place.Y = content.X-mon.Area().Min.X, content.Y-mon.Area().Min.Y
	v.editPlace(it, place)
	v.attach(it, false, false)
}

// openMenu shows the Edit menu of a widget, or its sizes while editing.
func (v *view) openMenu(it *item, at image.Point, t xproto.Timestamp) {
	v.closeMenu()
	if v.menuWin == 0 {
		v.menuWin, v.menuGC = v.x.Window("aura-deskwidget", true, xproto.EventMaskExposure|xproto.EventMaskButtonPress|
			xproto.EventMaskButtonRelease|xproto.EventMaskPointerMotion|xproto.EventMaskKeyPress)
		v.x.SetType(v.menuWin, "POPUP_MENU")
	}
	var items []ui.MenuItem
	if !v.editing {
		items = []ui.MenuItem{{Label: "Edit", Do: func() { v.startEditing() }}}
	} else {
		sizes := []struct {
			size  desk.Size
			label string
		}{{desk.Small, "Small"}, {desk.Medium, "Medium"}, {desk.Large, "Large"}}
		for _, s := range sizes {
			mark := ui.MarkOff
			if it.place.Size == s.size {
				mark = ui.MarkOn
			}
			items = append(items, ui.MenuItem{Label: s.label, Mark: mark, Do: func() { v.setSize(it, s.size) }})
		}
	}
	m := ui.NewMenu(at, items, func() { v.closeMenu() })
	size := m.Size(v.paint)
	whole := v.x.Whole()
	at = image.Pt(max(ui.MenuMargin, min(at.X, whole.Dx()-size.X-ui.MenuMargin)),
		max(ui.MenuMargin, min(at.Y, whole.Dy()-size.Y-ui.MenuMargin)))
	v.x.Move(v.menuWin, image.Rectangle{Min: at, Max: at.Add(size)}.Inset(-1))
	xproto.ConfigureWindow(v.x.Conn, v.menuWin, xproto.ConfigWindowStackMode, []uint32{xproto.StackModeAbove})
	xproto.MapWindow(v.x.Conn, v.menuWin)
	g, err := xproto.GrabPointer(v.x.Conn, false, v.menuWin,
		xproto.EventMaskButtonPress|xproto.EventMaskButtonRelease|xproto.EventMaskPointerMotion,
		xproto.GrabModeAsync, xproto.GrabModeAsync, 0, 0, t).Reply()
	if err != nil || g.Status != xproto.GrabStatusSuccess {
		log.Printf("desktop widgets: cannot grab the pointer for the menu: %v (status %d)", err, g.Status)
		xproto.UnmapWindow(v.x.Conn, v.menuWin)
		return
	}
	kg, err := xproto.GrabKeyboard(v.x.Conn, false, v.menuWin, t, xproto.GrabModeAsync, xproto.GrabModeAsync).Reply()
	if err != nil || kg.Status != xproto.GrabStatusSuccess {
		log.Printf("desktop widgets: cannot grab the keyboard for the menu: %v (status %d)", err, kg.Status)
	}
	v.menu = &widgetMenu{m: m, w: size.X, h: size.Y}
	v.drawMenu()
}

// closeMenu hides the widget menu and releases the pointer and the keyboard.
func (v *view) closeMenu() {
	if v.menu == nil {
		return
	}
	v.menu = nil
	v.paint.Leave()
	xproto.UngrabKeyboard(v.x.Conn, 0)
	xproto.UngrabPointer(v.x.Conn, 0)
	if v.menuWin != 0 {
		xproto.UnmapWindow(v.x.Conn, v.menuWin)
	}
}

// cancelInput closes the menu and stops a drag, for a reload or a monitor change.
func (v *view) cancelInput() {
	v.closeMenu()
	v.drag = nil
}

// drawMenu paints the widget menu in its window.
func (v *view) drawMenu() {
	m := v.menu
	if m == nil {
		return
	}
	img := v.paint.Begin(image.Pt(m.w+2, m.h+2))
	m.m.DrawAt(v.paint, img, image.Rect(1, 1, 1+m.w, 1+m.h))
	v.x.Put(v.menuWin, v.menuGC, img)
}

// menuEvent handles input while the widget menu holds the pointer; it reports whether ev was used.
func (v *view) menuEvent(ev xgb.Event) bool {
	m := v.menu
	switch e := ev.(type) {
	case xproto.MotionNotifyEvent:
		if e.Event != v.menuWin {
			return true
		}
		if v.paint.Point(e.EventX, e.EventY) {
			v.drawMenu()
		}
		return true
	case xproto.ButtonPressEvent:
		p := image.Pt(int(e.EventX), int(e.EventY))
		m.armed = p.In(image.Rect(0, 0, m.w+2, m.h+2))
		if !m.armed {
			v.closeMenu()
		}
		return true
	case xproto.ButtonReleaseEvent:
		if m.armed && e.Detail == 1 {
			m.armed = false
			v.paint.Click(e.EventX, e.EventY)
		}
		m.armed = false
		return true
	case xproto.KeyPressEvent:
		if m.m.Key(v.x.Key(e)) && v.menu == m {
			v.drawMenu()
		}
		return true
	case xproto.ExposeEvent:
		if e.Window != v.menuWin {
			return false
		}
		v.drawMenu()
		return true
	}
	return false
}

// setSize saves the new size of a widget, asks its width again and redraws it.
func (v *view) setSize(it *item, size desk.Size) {
	if v.itemForCopy(it.copy) != it {
		return
	}
	place := it.place
	place.Size = size
	v.editPlace(it, place)
	v.attach(it, false, true)
}

// removeItem takes the widget away from the desktop and from the placement file.
func (v *view) removeItem(it *item) {
	if v.itemForCopy(it.copy) != it {
		return
	}
	id := it.id
	v.places = slices.DeleteFunc(v.places, func(p desk.Placement) bool { return p.ID == id })
	v.items = slices.DeleteFunc(v.items, func(x *item) bool { return x == it })
	v.drop(it)
	v.store.push(storeJob{kind: jobRemove, id: id})
	if v.editing {
		if len(v.items) == 0 {
			v.stopEditing()
		} else {
			v.syncCloseButtons()
		}
	}
}
