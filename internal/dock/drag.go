package dock

import (
	"image"
	"log"
	"slices"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
)

// drag is an icon with the button held on it. Until it moves, it is only a click.
type drag struct {
	item     *Item
	from, at image.Point // in the dock
	moved    bool
	out      bool // so far away that it leaves the dock
	changed  bool // the order is a new one
}

const dragStart = 8 // pixels before a click becomes a drag

func (d *Dock) along(p image.Point) int {
	if d.vertical() {
		return p.Y
	}
	return p.X
}

// away is how far a point is from the dock.
func (d *Dock) away(p image.Point) int {
	if d.vertical() {
		return max(-p.X, p.X-d.w, 0)
	}
	return max(-p.Y, p.Y-d.h, 0)
}

func (d *Dock) dragTo(p image.Point) {
	g := d.drag
	g.at = p
	if !g.moved {
		if by := p.Sub(g.from); max(by.X, -by.X, by.Y, -by.Y) < dragStart {
			return
		}
		g.moved = true
		d.setHover(-1)
		d.closePreview()
	}
	from := d.indexOf(g.item)
	if from < 0 { // its window has closed
		d.endDrag()
		return
	}
	if out := g.item.pinned && d.away(p) > d.thickness(); out != g.out {
		g.out = out
		if out {
			d.showTip("Remove from the dock", from)
		} else {
			xproto.UnmapWindow(d.x.Conn, d.tip)
		}
	}
	if to := d.nearest(p); !g.out && to >= 0 && to != from {
		d.items = slices.Insert(slices.Delete(d.items, from, from+1), to, g.item)
		g.changed = true
	}
	d.redraw()
}

// heldSlot is where the icon is drawn while it follows the pointer.
func (d *Dock) heldSlot(s image.Rectangle) image.Rectangle {
	by := d.along(d.drag.at) - d.along(s.Min.Add(s.Size().Div(2)))
	if d.vertical() {
		by = max(-s.Min.Y, min(by, d.h-s.Max.Y))
		return s.Add(image.Pt(0, by))
	}
	by = max(-s.Min.X, min(by, d.w-s.Max.X))
	return s.Add(image.Pt(by, 0))
}

func fadedIcon(src *image.RGBA) *image.RGBA {
	img := &image.RGBA{Pix: slices.Clone(src.Pix), Stride: src.Stride, Rect: src.Rect}
	for i, v := range img.Pix {
		img.Pix[i] = v / 3
	}
	return img
}

// nearest is the place in the dock that is closest to a point, not counting the tray.
func (d *Dock) nearest(p image.Point) int {
	best, dist := -1, 0
	for i, s := range d.layout().slots {
		if d.inTray(d.items[i]) {
			continue
		}
		off := d.along(p) - d.along(s.Min.Add(s.Size().Div(2)))
		if off = max(off, -off); best < 0 || off < dist {
			best, dist = i, off
		}
	}
	return best
}

func (d *Dock) endDrag() {
	d.drag = nil
	xproto.UnmapWindow(d.x.Conn, d.tip)
	if d.cfg.Autohide {
		d.hideT.Reset(d.cfg.HideDelay)
	}
	d.redraw()
}

// drop ends the drag, or runs the click if there was none.
func (d *Dock) drop(t xproto.Timestamp) {
	g := d.drag
	d.endDrag()
	switch {
	case d.indexOf(g.item) < 0:
	case !g.moved:
		d.press(g.item, 1, t)
	case g.out:
		d.pin(g.item, false)
	case g.changed && (g.item.pinned || g.item.app != nil):
		d.pin(g.item, true)
	}
}

// pin keeps an app in the dock, or takes it out, and saves the order.
func (d *Dock) pin(it *Item, on bool) {
	removed := ""
	if it.pinned = on; !on {
		removed = it.id
	} else if it.id == "" {
		it.id = it.app.ID
	}
	var shown []string
	for _, it := range d.items {
		if it.pinned && it.tray == nil && it.id != "" {
			shown = append(shown, it.id)
		}
	}
	items := merge(d.cfg.Items, shown, removed)
	f, err := conf.Open(d.path)
	if err == nil {
		f.Set("item", items...)
		err = f.Save()
	}
	if err != nil {
		log.Print("the order is not saved: ", err)
	} else {
		d.cfg.Items = items
	}
	d.assign()
	if !d.cfg.Fill {
		d.place()
	}
	d.redraw()
}

// merge puts the items into the order that is shown. Those that are not shown, such as a program
// that is not installed now, stay behind the one they were behind.
func merge(old, shown []string, removed string) []string {
	out := slices.Clone(shown)
	for i, id := range old {
		if id == removed || slices.Contains(out, id) {
			continue
		}
		at := 0
		for _, before := range slices.Backward(old[:i]) {
			if k := slices.Index(out, before); k >= 0 {
				at = k + 1
				break
			}
		}
		out = slices.Insert(out, at, id)
	}
	return out
}
