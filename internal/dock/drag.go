package dock

import (
	"image"
	"log"
	"slices"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/widget"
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
			what := "Remove from the dock"
			if d.cfg.Panel {
				what = "Remove from the panel"
			}
			d.showTip(what, from)
		} else {
			xproto.UnmapWindow(d.x.Conn, d.tip)
		}
	}
	if g.out {
		d.redraw()
		return
	}
	if d.cfg.Panel {
		d.dragPanel(g, p)
	} else if d.inTray(g.item) {
		if next := d.smallSpot(g.item, p); !slices.Equal(d.items, next) {
			d.items = next
			g.changed = true
			d.invalidate()
			if !d.cfg.Fill {
				d.place()
			}
		}
	} else if to := d.nearest(p); to >= 0 && to != from {
		d.items = slices.Insert(slices.Delete(d.items, from, from+1), to, g.item)
		g.changed = true
		d.invalidate()
		if !d.cfg.Fill {
			d.place()
		}
	}
	d.redraw()
}

// dragPanel moves a widget inside a zone or into another one, and makes room between the others.
func (d *Dock) dragPanel(g *drag, p image.Point) {
	it := g.item
	if it.wgt == nil {
		return
	}
	oldZone := it.zone
	zone, pos := d.panelSpot(it, p)
	it.zone = zone
	next := slices.DeleteFunc(slices.Clone(d.items), func(x *Item) bool { return x == it })
	next = slices.Insert(next, pos, it)
	panelSort(next)
	if oldZone != zone || !slices.Equal(d.items, next) {
		d.items = next
		g.changed = true
		d.invalidate()
		if d.hover >= 0 {
			d.hover = -1
		}
	}
}

// panelSpot is the zone for a point, and the place for the item in the list without it: before the first
// widget of that zone whose middle is right of the point. Over a widget the zone is that widget's,
// elsewhere it is the third of the panel that the point is in.
func (d *Dock) panelSpot(it *Item, p image.Point) (string, int) {
	lay := d.layout()
	zone := "right"
	if rel := p.X - d.rect.Min.X; rel < d.w/3 {
		zone = "left"
	} else if rel < 2*d.w/3 {
		zone = "center"
	}
	for i, s := range lay.slots {
		if d.items[i] != it && d.items[i].wgt != nil && p.In(s) {
			zone = d.items[i].zone
			break
		}
	}
	n := 0
	for i, x := range d.items {
		if x == it {
			continue
		}
		if x.wgt != nil && x.zone == zone && p.X < lay.slots[i].Min.X+lay.slots[i].Dx()/2 {
			return zone, n
		}
		n++
	}
	return zone, n
}

// panelSort puts the items into the order of the panel: the menu, the left zone, the title, the center
// zone, the tray and the right zone. The order inside each stays.
func panelSort(items []*Item) {
	rank := func(it *Item) int {
		switch {
		case it.widget == "menu":
			return 0
		case it.widget == "title":
			return 2
		case it.tray != nil:
			return 4
		case it.zone == "left":
			return 1
		case it.zone == "center":
			return 3
		}
		return 5
	}
	slices.SortStableFunc(items, func(a, b *Item) int { return rank(a) - rank(b) })
}

// smallSpot is the order with a small widget at the point. The small ones are read line by line along the dock,
// and two in one line across it. The widget changes places with another one when the point is a quarter inside
// of it. It is at least half as wide as any other, so it does not jump back at the next move.
func (d *Dock) smallSpot(it *Item, p image.Point) []*Item {
	slots := d.layout().slots
	flip := func(p image.Point) image.Point { // along the dock, and across it
		if d.vertical() {
			return image.Pt(p.Y, p.X)
		}
		return p
	}
	at, held := flip(p), d.indexOf(it)
	pairs := map[int]int{} // how many stand in the line that begins there
	for i, x := range d.items {
		if d.inTray(x) && x.wgt != nil && !slots[i].Empty() {
			pairs[flip(slots[i].Min).X]++
		}
	}
	var next []*Item
	placed := false
	for i, x := range d.items {
		if x == it {
			continue
		}
		if d.inTray(x) && x.wgt != nil && !slots[i].Empty() && !placed {
			from, to := flip(slots[i].Min), flip(slots[i].Max)
			quarters := 1 // of x, up to which the widget goes before it
			if i < held {
				quarters = 3
			}
			before := at.X <= from.X+(to.X-from.X)*quarters/4
			if pairs[from.X] > 1 && at.X >= from.X && at.X < to.X {
				before = at.Y <= from.Y+(to.Y-from.Y)*quarters/4
			}
			if before {
				next, placed = append(next, it), true
			}
		}
		next = append(next, x)
	}
	if !placed {
		next = append(next, it)
	}
	return next
}

// heldSlot is where the icon is drawn while it follows the pointer.
func (d *Dock) heldSlot(s image.Rectangle) image.Rectangle {
	if !d.cfg.Panel && d.inTray(d.drag.item) { // it can go to the other row too
		by := d.drag.at.Sub(s.Min.Add(s.Size().Div(2)))
		return s.Add(image.Pt(max(-s.Min.X, min(by.X, d.w-s.Max.X)), max(-s.Min.Y, min(by.Y, d.h-s.Max.Y))))
	}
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
	d.invalidate()
	d.redraw()
}

// drop ends the drag, or runs the click if there was none.
func (d *Dock) drop(t xproto.Timestamp) {
	g := d.drag
	it := g.item
	moved, out, changed := g.moved, g.out, g.changed
	d.endDrag()
	if d.indexOf(it) < 0 {
		return
	}
	if !moved {
		d.press(it, 1, t)
		return
	}
	if d.cfg.Panel {
		if it.wgt == nil {
			return
		}
		if out {
			d.removeWidgetItem(it)
			d.savePanelZones()
			return
		}
		if changed {
			d.savePanelZones()
		}
		return
	}
	if out {
		if it.wgt != nil {
			d.removeWidgetItem(it)
			d.writeDockItems(it.id)
			return
		}
		d.pin(it, false)
		return
	}
	if changed && (it.pinned || it.app != nil) {
		d.pin(it, true)
	}
}

func (d *Dock) removeWidgetItem(it *Item) {
	i := d.indexOf(it)
	if i < 0 {
		return
	}
	if d.hover == i {
		d.setHover(-1)
	}
	d.items = slices.Delete(d.items, i, i+1)
	if it.wgt != nil {
		widget.Shared().RemoveCopy(it.wgt.copy)
		it.wgt = nil
	}
	if d.hover > i {
		d.hover--
	}
	d.invalidate()
	if !d.cfg.Fill {
		d.place()
	}
	d.redraw()
}

// pin keeps an app in the dock, or takes it out, and saves the order.
func (d *Dock) pin(it *Item, on bool) {
	removed := ""
	if it.pinned = on; !on {
		removed = it.id
	} else if it.id == "" && it.app != nil {
		it.id = it.app.ID
	}
	d.writeDockItems(removed)
	d.assign()
	if !d.cfg.Fill {
		d.place()
	}
	d.invalidate()
	d.redraw()
}

// writeDockItems saves the pinned items of the dock, keeping copies and hidden lines in place.
func (d *Dock) writeDockItems(removed string) {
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
}

// savePanelZones writes the left, center and right lines, and removes the old panel keys.
func (d *Dock) savePanelZones() {
	var left, center, right []string
	for _, it := range d.items {
		if it.wgt == nil {
			continue
		}
		switch it.zone {
		case "left":
			left = append(left, it.id)
		case "center":
			center = append(center, it.id)
		case "right":
			right = append(right, it.id)
		}
	}
	f, err := conf.Open(d.path)
	if err == nil {
		MigratePanel(f)
		left, center, right = d.withMissing(d.cfg.Left, left), d.withMissing(d.cfg.Center, center), d.withMissing(d.cfg.Right, right)
		f.Set("left", left...)
		f.Set("center", center...)
		f.Set("right", right...)
		err = f.Save()
	}
	if err != nil {
		log.Print("the panel is not saved: ", err)
		return
	}
	d.cfg.Left, d.cfg.Center, d.cfg.Right = left, center, right
}

// withMissing adds the widgets whose file is not there now to the ones that are shown, in their old place.
func (d *Dock) withMissing(old, shown []string) []string {
	counts := map[string]int{}
	for _, id := range shown {
		counts[id]++
	}
	old = slices.DeleteFunc(slices.Clone(old), func(id string) bool {
		counts[id]--
		return counts[id] < 0 && widget.Shared().Has(id)
	})
	return merge(old, shown, "")
}

// merge puts the items into the order that is shown. Those that are not shown, such as a program
// that is not installed now, stay behind the one they were behind. copies of the same id stay apart.
func merge(old, shown []string, removed string) []string {
	oldCopy := slices.Clone(old)
	if removed != "" {
		if i := slices.Index(oldCopy, removed); i >= 0 {
			oldCopy = slices.Delete(oldCopy, i, i+1)
		}
	}
	counts := map[string]int{}
	for _, id := range shown {
		counts[id]++
	}
	out := slices.Clone(shown)
	for i, id := range oldCopy {
		if counts[id] > 0 {
			counts[id]--
			continue
		}
		at := 0
		for _, before := range slices.Backward(oldCopy[:i]) {
			if k := slices.Index(out, before); k >= 0 {
				at = k + 1
				break
			}
		}
		out = slices.Insert(out, at, id)
	}
	return out
}
