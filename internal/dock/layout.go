package dock

import (
	"image"
)

// smallCell is the size of a tray cell: two of them fill the dock's thickness.
func (d *Dock) smallCell() int { return d.thickness() / 2 }

func (d *Dock) smallIcon() int {
	if d.cfg.Panel {
		return d.cfg.Height * 6 / 10
	}
	return d.cfg.IconSize * 11 / 24
}

// inTray reports whether it belongs to the group of small icons at the end of the dock.
func (d *Dock) inTray(it *Item) bool {
	if d.cfg.Panel {
		return d.cfg.Tray && it.tray != nil
	}
	return d.cfg.Tray && (it.tray != nil || it.widget != "")
}

// layout is where everything goes along the dock.
type layout struct {
	slots []image.Rectangle // one per item
	tray  int               // where the tray starts, or -1
}

type trayLine struct {
	items []int
	own   bool // a widget wider than a square gets a line of its own
	width int  // along the dock
}

// trayLines groups the tray items: programs first, then the widgets. Two small ones share a line;
// a widget wider than a square gets its own line.
func (d *Dock) trayLines() (lines []trayLine) {
	var apps []int
	for i, it := range d.items {
		if d.inTray(it) && it.tray != nil {
			apps = append(apps, i)
		}
	}
	for i := 0; i < len(apps); i += 2 {
		end := min(i+2, len(apps))
		lines = append(lines, trayLine{items: apps[i:end], width: d.smallCell()})
	}
	h := d.smallCell()
	var narrow []int
	addNarrow := func() {
		for i := 0; i < len(narrow); i += 2 {
			end := min(i+2, len(narrow))
			lines = append(lines, trayLine{items: narrow[i:end], width: d.smallCell()})
		}
		narrow = nil
	}
	for i, it := range d.items {
		if !d.inTray(it) || it.tray != nil || it.wgt == nil {
			continue
		}
		w := d.askWidth(it, h, d.thickness(), true)
		if it.wgt.widthSet {
			w = it.wgt.width
		}
		if it.wgt.widthSet && it.wgt.width == 0 {
			continue
		}
		it.wgt.allocW = min(w, d.thickness())
		it.wgt.allocH = h
		if w > d.smallCell() {
			addNarrow()
			width := max(d.smallCell(), min(d.thickness(), w))
			lines = append(lines, trayLine{items: []int{i}, own: true, width: width})
		} else {
			narrow = append(narrow, i)
		}
	}
	addNarrow()
	return lines
}

func (d *Dock) trayLen(lines []trayLine) (n int) {
	if len(lines) == 0 {
		return 0
	}
	for _, l := range lines {
		n += l.width
	}
	return n + 2*d.trayPad()
}

func (d *Dock) trayPad() int { return d.cfg.IconSize / 6 }

// wantLen is the length of a dock that does not fill the edge.
func (d *Dock) wantLen() int {
	total := 0
	for _, it := range d.items {
		if d.inTray(it) {
			continue
		}
		if it.wgt != nil {
			w := d.askWidth(it, d.cfg.IconSize, d.thickness(), false)
			total += max(d.cell(), w)
		} else {
			total += d.cell()
		}
	}
	return total + d.cfg.IconSize/3 + d.trayLen(d.trayLines())
}

func (d *Dock) layout() layout {
	if d.cfg.Panel {
		return d.panelLayout()
	}
	long, thick := d.w, d.h
	if d.vertical() {
		long, thick = d.h, d.w
	}
	rect := func(at, n, across, width int) image.Rectangle {
		if d.vertical() {
			return image.Rect(across, at, across+width, at+n)
		}
		return image.Rect(at, across, at+n, across+width)
	}
	lay := layout{slots: make([]image.Rectangle, len(d.items)), tray: -1}
	lines := d.trayLines()
	full := d.trayLen(lines)
	tray := min(full, long/2) // shrink when there are too many icons

	var main []int
	widths := map[int]int{}
	total := 0
	for i, it := range d.items {
		if d.inTray(it) {
			continue
		}
		w := d.cell()
		if it.wgt != nil {
			wid := d.askWidth(it, d.cfg.IconSize, d.thickness(), false)
			if it.wgt.widthSet && it.wgt.width == 0 {
				continue
			}
			if it.wgt.widthSet {
				wid = it.wgt.width
			}
			it.wgt.allocW = min(wid, d.thickness())
			it.wgt.allocH = d.cfg.IconSize
			w = max(d.cell(), wid)
		}
		main = append(main, i)
		widths[i] = w
		total += w
	}
	room := long - tray
	scale := 1.0
	if total > room && total > 0 {
		scale = float64(room) / float64(total)
	}
	scaled := func(w int) int { return max(1, int(float64(w)*scale+.5)) }
	totalScaled := 0
	for _, i := range main {
		totalScaled += scaled(widths[i])
	}
	at := (room - totalScaled) / 2
	if d.cfg.Fill { // centered on the edge unless the tray is in the way
		at = min((long-totalScaled)/2, room-totalScaled)
	}
	for _, i := range main {
		n := scaled(widths[i])
		lay.slots[i] = rect(at, n, 0, thick)
		at += n
	}
	if len(lines) == 0 {
		d.clampWidgetSlots(lay)
		return lay
	}
	lay.tray = room
	pos := d.trayPad()
	for _, l := range lines {
		a, b := room+pos*tray/full, room+(pos+l.width)*tray/full
		pos += l.width
		if l.own {
			lay.slots[l.items[0]] = rect(a, b-a, 0, thick)
			continue
		}
		w := thick / 2
		off := (thick - w*len(l.items)) / 2
		for k, idx := range l.items {
			lay.slots[idx] = rect(a, b-a, off+k*w, w)
		}
	}
	d.clampWidgetSlots(lay)
	return lay
}

func (d *Dock) clampWidgetSlots(lay layout) {
	for i, it := range d.items {
		if it.wgt == nil || i >= len(lay.slots) {
			continue
		}
		slot := lay.slots[i]
		if slot.Empty() {
			continue
		}
		if it.wgt.allocW > slot.Dx() {
			it.wgt.allocW = slot.Dx()
		}
		if it.wgt.allocH > slot.Dy() {
			it.wgt.allocH = slot.Dy()
		}
	}
}

func (d *Dock) zone(name string) (ids []int, total int) {
	for i, it := range d.items {
		if it.zone == name && it.wgt != nil {
			ids = append(ids, i)
			total += it.wgt.allocW
		}
	}
	return ids, total
}

// row puts the widgets of a zone one after another from x and gives where the last ends.
func (d *Dock) row(slots []image.Rectangle, name string, x, h int) int {
	ids, _ := d.zone(name)
	for _, i := range ids {
		if w := d.items[i].wgt.allocW; w > 0 {
			slots[i] = image.Rect(x, 0, x+w, h)
			x += w
		}
	}
	return x
}

func (d *Dock) panelLayout() layout {
	lay := layout{slots: make([]image.Rectangle, len(d.items)), tray: -1}
	h := d.h
	if h <= 0 {
		return lay
	}
	menu, menuW, title, trayCount := -1, 0, -1, 0
	for i, it := range d.items {
		switch {
		case it.widget == "menu":
			menu, menuW = i, h*5/4
		case it.widget == "title":
			title = i
		case d.inTray(it):
			trayCount++
		}
	}
	leftMargin := 4
	rightMargin := max(d.w-6, leftMargin)
	free := max(rightMargin-leftMargin-menuW-trayCount*h, 0)
	// Ask in the order of the zones, left to right. Each leaves a square for the ones after it.
	var order []int
	for _, name := range []string{"left", "center", "right"} {
		ids, _ := d.zone(name)
		order = append(order, ids...)
	}
	for k, i := range order {
		after := len(order) - k - 1
		most := free
		if free >= (after+1)*h {
			most -= after * h
		}
		w := min(d.askWidth(d.items[i], h, most, false), most)
		d.items[i].wgt.allocW, d.items[i].wgt.allocH = w, h
		free -= w
	}
	if menu >= 0 {
		lay.slots[menu] = image.Rect(leftMargin, 0, leftMargin+menuW, h)
	}
	leftEnd := d.row(lay.slots, "left", leftMargin+menuW, h)
	// The right zone sits at the right edge; program icons are just left of it.
	_, rightTotal := d.zone("right")
	rightStart := rightMargin - rightTotal
	d.row(lay.slots, "right", rightStart, h)
	trayStart := rightStart
	if trayCount > 0 {
		trayStart = max(rightStart-trayCount*h, leftEnd)
		x := trayStart
		for i, it := range d.items {
			if d.inTray(it) {
				lay.slots[i] = image.Rect(x, 0, min(x+h, rightStart), h)
				x += h
			}
		}
	}
	// The center zone is in the middle of the panel, and moves only if a side needs the room.
	_, centerTotal := d.zone("center")
	centerStart := trayStart
	if centerTotal > 0 {
		centerStart = min(max((d.w-centerTotal)/2, leftEnd), max(trayStart-centerTotal, leftEnd))
		d.row(lay.slots, "center", centerStart, h)
	}
	// The title takes what is left before the center, if that is more than three squares.
	if title >= 0 && centerStart-leftEnd > 3*h {
		lay.slots[title] = image.Rect(leftEnd, 0, centerStart-h/2, h)
	}
	return lay
}
