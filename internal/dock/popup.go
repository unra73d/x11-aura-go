package dock

import (
	"image"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"github.com/unra73d/x11-aura-go/internal/widget"
)

// wpopup is the larger picture that a widget shows beside its place in the bar.
type wpopup struct {
	copy  *widget.Copy
	popup *widget.Popup
	item  *Item
	rect  image.Rectangle // on the screen
	pic   *image.RGBA
	boxes []ui.Part
	armed bool
	seq   int
}

func (d *Dock) openWidgetPopup(it *Item, p *widget.Popup) {
	if p == nil {
		return
	}
	i := d.indexOf(it)
	if i < 0 {
		return
	}
	if d.menu != nil {
		d.closeMenu()
	}
	d.closePopup()
	rect := d.beside(i, p.W, p.H)
	wp := &wpopup{copy: p.Copy(), popup: p, item: it, rect: rect}
	d.x.Move(d.menuWin, rect)
	xproto.ConfigureWindow(d.x.Conn, d.menuWin, xproto.ConfigWindowStackMode, []uint32{xproto.StackModeAbove})
	xproto.MapWindow(d.x.Conn, d.menuWin)
	g, err := xproto.GrabPointer(d.x.Conn, false, d.menuWin,
		xproto.EventMaskButtonPress|xproto.EventMaskButtonRelease|xproto.EventMaskPointerMotion,
		xproto.GrabModeAsync, xproto.GrabModeAsync, 0, 0, 0).Reply()
	if err != nil || g.Status != xproto.GrabStatusSuccess {
		xproto.UnmapWindow(d.x.Conn, d.menuWin)
		return
	}
	xproto.GrabKeyboard(d.x.Conn, false, d.menuWin, 0, xproto.GrabModeAsync, xproto.GrabModeAsync).Reply()
	d.popup = wp
	d.setHover(-1)
	d.closePreview()
	d.updateWidgetPopup()
}

func (d *Dock) closePopup() {
	if d.popup == nil {
		return
	}
	d.popup = nil
	if d.menu == nil {
		xproto.UngrabKeyboard(d.x.Conn, 0)
		xproto.UngrabPointer(d.x.Conn, 0)
		xproto.UnmapWindow(d.x.Conn, d.menuWin)
	}
	if d.cfg.Autohide && d.shown {
		d.hideT.Reset(d.cfg.HideDelay)
	}
}

func (d *Dock) updateWidgetPopup() {
	wp := d.popup
	if wp == nil || wp.popup == nil {
		return
	}
	wp.seq++
	seq := wp.seq
	st := d.widgetState(wp.item, wp.item.wgt.part)
	widget.Shared().PopupDraw(wp.popup, st, func(pic widget.Picture, err error) {
		if d.popup != wp || seq != wp.seq {
			return
		}
		if err != nil {
			wp.item.wgt.err = err.Error()
			d.paintItem(wp.item)
			d.closePopup()
			return
		}
		wp.pic, wp.boxes = pic.Img, pic.Boxes
		d.drawWidgetPopup()
	})
}

func (d *Dock) drawWidgetPopup() {
	wp := d.popup
	if wp == nil {
		return
	}
	img := image.NewRGBA(image.Rect(0, 0, wp.rect.Dx(), wp.rect.Dy()))
	bg := d.cfg.Background
	bg.A = max(bg.A, 0xf0)
	d.paint.Card(img, img.Rect, ui.CardStyle{Fill: bg, Border: true})
	if wp.pic != nil {
		ui.DrawIcon(img, wp.pic, img.Rect)
	}
	d.x.Put(d.menuWin, d.menuGC, img)
}

func (wp *wpopup) partAt(pt image.Point) string {
	for i := len(wp.boxes) - 1; i >= 0; i-- {
		if pt.In(wp.boxes[i].Rect) {
			return wp.boxes[i].ID
		}
	}
	return ""
}

func (d *Dock) popupEvent(ev any) bool {
	wp := d.popup
	if wp == nil {
		return false
	}
	switch e := ev.(type) {
	case xproto.ButtonPressEvent:
		p := image.Pt(int(e.EventX), int(e.EventY))
		inside := p.In(image.Rect(0, 0, wp.rect.Dx(), wp.rect.Dy()))
		wp.armed = inside
		if !inside {
			d.closePopup()
			return true
		}
		part := wp.partAt(p)
		st := d.widgetState(wp.item, part)
		switch e.Detail {
		case 1:
			widget.Shared().PopupClick(wp.popup, st, part, "left")
		case 2:
			widget.Shared().PopupClick(wp.popup, st, part, "middle")
		case 4, 5:
			if up := d.hand(byte(e.Detail)); up != 0 {
				widget.Shared().PopupScroll(wp.popup, st, part, up > 0)
			}
		}
	case xproto.KeyPressEvent:
		if e.Detail == escapeKey || d.shoot(e) {
			d.closePopup()
		}
	case xproto.ExposeEvent:
		if e.Window == d.menuWin {
			d.drawWidgetPopup()
		}
	case xproto.MotionNotifyEvent, xproto.ButtonReleaseEvent, xproto.EnterNotifyEvent, xproto.LeaveNotifyEvent:
	}
	return true
}
