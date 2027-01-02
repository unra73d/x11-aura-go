package deskwidget

import (
	"image"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/screens"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const (
	editButtonSize  = 30
	editButtonPad   = 6
	closeButtonSize = 32
	closeButtonPad  = 8
)

const (
	iconTrash = `<path d="M7 7h10M9 7V5h6v2M8 7l1 12h6l1-12M10 10v6M14 10v6"/>`
	iconClose = `<path d="M6 6l12 12M18 6L6 18"/>`
)

// editClose is the close-edit button in the corner of one monitor.
type editClose struct {
	win    *win
	padded *image.RGBA
}

// trashRect is the delete button rectangle when the content starts at at. The same rectangle
// serves for the icon drawn into the padded picture (offset by ShadowPad) and for the click zone
// (offset by the content position in the root window).
func trashRect(at image.Point) image.Rectangle {
	return image.Rect(editButtonPad, editButtonPad,
		editButtonPad+editButtonSize, editButtonPad+editButtonSize).Add(at)
}

// drawTrash draws the delete button of a widget into its padded picture.
func (v *view) drawTrash(it *item, padded *image.RGBA) {
	if !v.editing || v.paint == nil || it == nil || it.win == nil || it.win.at.Empty() {
		return
	}
	r := trashRect(image.Pt(ui.ShadowPad, ui.ShadowPad))
	v.paint.IconButton(padded, r, iconTrash, ui.IconButtonStyle{Round: true}, nil)
}

func (v *view) closeAtWin(w xproto.Window) *editClose {
	if w == 0 {
		return nil
	}
	for _, c := range v.closes {
		if c != nil && c.win != nil && c.win.id == w {
			return c
		}
	}
	return nil
}

func (v *view) drawClose(c *editClose) {
	if c == nil || c.win == nil || c.win.id == 0 || c.padded == nil {
		return
	}
	c.win.x.Put(c.win.id, c.win.gc, c.padded)
}

// syncCloseButtons keeps one close button in the top-right corner of each composited monitor
// with widgets while editing. Losing the compositor leaves edit mode.
func (v *view) syncCloseButtons() {
	if v.editing && !v.composited {
		v.stopEditing()
		return
	}
	if !v.editing || len(v.items) == 0 {
		changed := len(v.closes) > 0
		v.dropCloses()
		if changed {
			restack(v.x, v.wins())
		}
		return
	}
	if v.closes == nil {
		v.closes = map[string]*editClose{}
	}
	need := map[string]*screens.Output{}
	for _, it := range v.items {
		if it.mon != nil {
			need[it.mon.Key()] = it.mon
		}
	}
	changed := false
	for key, c := range v.closes {
		if need[key] == nil {
			if c != nil && c.win != nil {
				c.win.destroy()
			}
			delete(v.closes, key)
			changed = true
		}
	}
	for key, mon := range need {
		if v.closes[key] != nil {
			continue
		}
		r := mon.Area()
		at := image.Pt(r.Max.X-closeButtonSize-closeButtonPad, r.Min.Y+closeButtonPad)
		content := image.NewRGBA(image.Rect(0, 0, closeButtonSize, closeButtonSize))
		v.paint.IconButton(content, content.Rect, iconClose, ui.IconButtonStyle{Round: true}, nil)
		padded, _ := ui.Shadow(content)
		w := newWin(v.x)
		w.setContent(image.Rectangle{Min: at, Max: at.Add(image.Pt(closeButtonSize, closeButtonSize))})
		w.put(padded, content)
		w.mapWindow()
		v.closes[key] = &editClose{win: w, padded: padded}
		changed = true
	}
	if changed {
		restack(v.x, v.wins())
	}
}

func (v *view) startEditing() {
	if v.editing || !v.composited {
		return
	}
	v.editing = true
	v.closeMenu()
	v.syncCloseButtons()
	for _, it := range v.items {
		if it.visible {
			v.requestDraw(it)
		}
	}
	restack(v.x, v.wins())
}

func (v *view) stopEditing() {
	if !v.editing && len(v.closes) == 0 {
		return
	}
	v.editing = false
	v.drag = nil
	v.closeMenu()
	v.dropCloses()
	for _, it := range v.items {
		if it.visible {
			v.requestDraw(it)
		}
	}
	restack(v.x, v.wins())
}

func (v *view) dropCloses() {
	for _, c := range v.closes {
		if c != nil && c.win != nil {
			c.win.destroy()
		}
	}
	v.closes = nil
}
