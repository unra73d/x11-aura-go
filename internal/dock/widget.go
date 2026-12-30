package dock

import (
	"fmt"
	"image"
	"image/color"
	"log"
	"slices"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/part"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"github.com/unra73d/x11-aura-go/internal/widget"
	"golang.org/x/image/draw"
)

type widthKey struct {
	small   bool
	h, most int
}

type wstate struct {
	copy *widget.Copy

	pic   *image.RGBA
	svg   string
	boxes []ui.Part
	at    image.Rectangle // where the picture stands in the bar

	err     string
	part    string // the id of the element under the pointer, "" for none
	hovered bool   // the pointer is over the widget
	drawing bool
	dirty   bool
	tipSeq  int

	width       int
	widthSet    bool
	widthKey    widthKey
	widthAskKey widthKey
	widthAsk    bool
	widthSeq    int
	allocW      int
	allocH      int
}

func (d *Dock) newWidgetItem(name, zone string) *Item {
	c := widget.Shared().NewCopy(name, d)
	if c == nil {
		log.Printf("widget %q is missing", name)
		return nil
	}
	return &Item{id: name, widget: name, zone: zone, pinned: true, wgt: &wstate{copy: c}}
}

func hexRGB(c color.NRGBA) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }

func (d *Dock) theme() widget.Theme {
	return widget.Theme{
		Text:       hexRGB(d.cfg.Text),
		Accent:     hexRGB(d.cfg.Accent),
		Highlight:  hexRGB(d.cfg.Highlight),
		Background: hexRGB(d.cfg.Background),
	}
}

// under reports whether the pointer is over the item.
func (d *Dock) under(it *Item) bool {
	return d.hover >= 0 && d.hover < len(d.items) && d.items[d.hover] == it
}

// showError shows the error of a widget as its tooltip, at its place i in the bar.
func (d *Dock) showError(i int, msg string) { d.showTip("Error: "+msg, i) }

// --- the bar as the host sees it ---

func (d *Dock) Post(f func()) { d.post(f) }

func (d *Dock) post(f func()) { part.Post(d.p, d.posts, f) }

func (d *Dock) background(work func() func()) {
	d.p.Go(func() { d.post(work()) })
}

func (d *Dock) OpenWidgetMenu(c *widget.Copy) {
	if it := d.itemForCopy(c); it != nil {
		d.showWidgetMenu(it, 0)
	}
}

func (d *Dock) OpenPopup(c *widget.Copy, p *widget.Popup) {
	if it := d.itemForCopy(c); it != nil {
		d.openWidgetPopup(it, p)
	}
}

func (d *Dock) OpenAsk(c *widget.Copy, a *widget.Ask) {
	if it := d.itemForCopy(c); it != nil {
		d.openWidgetAsk(it, a)
	}
}

func (d *Dock) WidgetFailed(c *widget.Copy, msg string) {
	it := d.itemForCopy(c)
	if it == nil {
		return
	}
	if it.wgt.err == msg {
		return
	}
	it.wgt.err = msg
	d.paintItem(it)
	if d.under(it) && d.cfg.Tooltips {
		d.showError(d.hover, msg)
	}
}

func (d *Dock) itemForCopy(c *widget.Copy) *Item {
	if c == nil {
		return nil
	}
	for _, it := range d.items {
		if it.wgt != nil && it.wgt.copy == c {
			return it
		}
	}
	return nil
}

func (d *Dock) setWidgetsVisible(on bool) {
	for _, it := range d.items {
		if it.wgt != nil {
			widget.Shared().SetVisible(it.wgt.copy, on)
		}
	}
}

func (d *Dock) refreshWidgets() {
	for _, it := range d.items {
		if it.wgt != nil {
			d.requestDraw(it, true)
		}
	}
}

// --- size and state ---

func (d *Dock) widgetHeight(it *Item) (h int, small bool) {
	if d.cfg.Panel {
		return d.h, false
	}
	if d.inTray(it) {
		return d.smallCell(), true
	}
	return d.cfg.IconSize, false
}

// widgetSize is the size of a widget in its slot, and h is its height. A width of 0 means that it does not show.
func (d *Dock) widgetSize(it *Item) (w, h int, small bool) {
	h, small = d.widgetHeight(it)
	w = h
	if it.wgt.widthSet {
		w = it.wgt.width
	}
	switch {
	case it.wgt.allocW > 0 && it.wgt.allocH > 0:
		w, h = it.wgt.allocW, it.wgt.allocH
	case d.cfg.Panel:
		w = 0
	}
	if !d.cfg.Panel {
		w = min(w, d.thickness())
	}
	return max(w, 0), h, small
}

func (d *Dock) widgetState(it *Item, part string) widget.State {
	w, h, small := d.widgetSize(it)
	st := widget.State{W: w, H: h, Part: part, Theme: d.theme()}
	if w <= h {
		st.W, st.H = d.iconSize(h, small), d.iconSize(h, small)
	}
	return st
}

// iconSize is the side of a square widget in its slot: the size of an icon, and in the panel the height
// without a margin of 0.21 on each side. The main part of the dock has no margin.
func (d *Dock) iconSize(h int, small bool) int {
	switch {
	case d.cfg.Panel:
		return h - 2*int(0.21*float64(h)+0.5)
	case small:
		return d.smallIcon()
	}
	return h
}

// askWidth asks the widget how wide it wants to be. It never blocks the bar.
func (d *Dock) askWidth(it *Item, height, most int, small bool) int {
	if most <= 0 {
		return 0
	}
	ws := it.wgt
	key := widthKey{small: small, h: height, most: most}
	fallback := height
	if ws.widthSet {
		fallback = ws.width
	}
	fallback = min(max(fallback, 0), most)
	if (ws.widthSet && ws.widthKey == key) || (ws.widthAsk && ws.widthAskKey == key) {
		return fallback
	}
	ws.widthAsk, ws.widthAskKey = true, key
	ws.widthSeq++
	seq := ws.widthSeq
	st := widget.State{W: 0, H: height, Most: most, Theme: d.theme()}
	widget.Shared().Width(ws.copy, st, func(w int, err error) {
		if d.itemForCopy(ws.copy) == nil {
			return
		}
		if err != nil {
			ws.widthAsk = false
			if ws.err == "" {
				ws.err = err.Error()
				d.paintItem(it)
			}
			return
		}
		if seq != ws.widthSeq {
			return
		}
		ws.widthAsk = false
		w = min(max(w, 0), most)
		changed := !ws.widthSet || ws.width != w
		ws.width, ws.widthSet, ws.widthKey = w, true, key
		if changed {
			d.invalidate()
			if !d.cfg.Fill {
				d.place()
			}
			d.redraw()
		}
		d.requestDraw(it, true)
	})
	return fallback
}

// --- drawing a widget ---

func (d *Dock) requestDraw(it *Item, force bool) {
	ws := it.wgt
	if !d.shown || ws.drawing {
		ws.dirty = true
		return
	}
	if !force && ws.pic != nil && !ws.dirty {
		return
	}
	ws.drawing = true
	st := d.widgetState(it, ws.part)
	widget.Shared().Draw(ws.copy, st, func(pic widget.Picture, err error) {
		ws.drawing = false
		if d.itemForCopy(ws.copy) == nil {
			return
		}
		if err != nil {
			was := ws.err
			ws.err = err.Error()
			if was != ws.err || ws.pic != nil {
				d.paintItem(it)
			}
			if d.under(it) && d.cfg.Tooltips {
				d.showError(d.hover, ws.err)
			}
			ws.dirty = false
			return
		}
		wasErr := ws.err != ""
		same := !wasErr && ws.pic != nil && ws.svg == pic.SVG && ws.pic.Rect.Size() == pic.Img.Rect.Size()
		ws.err = ""
		ws.pic = pic.Img
		ws.svg = pic.SVG
		ws.boxes = pic.Boxes
		if !same {
			d.paintItem(it)
			if d.under(it) {
				d.hoverWidgetPart(d.hover, d.mouse)
				if d.menu == nil && d.cfg.Tooltips {
					d.requestTip(it)
				}
			}
		}
		if ws.dirty {
			ws.dirty = false
			d.requestDraw(it, true)
		}
	})
}

// hoverWidgetPart follows the pointer over a widget: a new part is drawn again, and its tooltip is asked for.
func (d *Dock) hoverWidgetPart(i int, pt image.Point) {
	if i < 0 || i >= len(d.items) || d.items[i].wgt == nil {
		return
	}
	it := d.items[i]
	part := d.partAt(it, pt)
	if it.wgt.hovered && it.wgt.part == part {
		return
	}
	it.wgt.part, it.wgt.hovered = part, true
	d.requestDraw(it, true)
	if d.cfg.Tooltips {
		d.requestTip(it)
	}
}

// leaveWidget is called when the pointer goes off a widget: no part is under it any more.
func (d *Dock) leaveWidget(it *Item) {
	it.wgt.hovered = false
	if it.wgt.part != "" {
		it.wgt.part = ""
		it.wgt.tipSeq++
		d.requestDraw(it, true)
	}
}

func (d *Dock) requestTip(it *Item) {
	ws := it.wgt
	ws.tipSeq++
	seq := ws.tipSeq
	i := d.indexOf(it)
	if i < 0 {
		return
	}
	if ws.err != "" {
		d.showError(i, ws.err)
		return
	}
	st := d.widgetState(it, ws.part)
	widget.Shared().Tip(ws.copy, st, ws.part, func(text string, err error) {
		if seq != ws.tipSeq || !d.shown || !d.under(it) {
			return
		}
		if err != nil {
			d.showError(i, err.Error())
			return
		}
		if text == "" {
			xproto.UnmapWindow(d.x.Conn, d.tip)
			return
		}
		if d.cfg.Tooltips {
			d.showTip(text, i)
		}
	})
}

func (d *Dock) partAt(it *Item, pt image.Point) string {
	if it.wgt.at.Empty() {
		return ""
	}
	rel := pt.Sub(it.wgt.at.Min)
	for i := len(it.wgt.boxes) - 1; i >= 0; i-- {
		b := it.wgt.boxes[i]
		if rel.In(b.Rect) {
			return b.ID
		}
	}
	return ""
}

// --- input ---

func (d *Dock) pressWidget(it *Item, button byte) {
	if button == 3 {
		d.showWidgetMenu(it, 0)
		return
	}
	part := d.partAt(it, d.mouse)
	st := d.widgetState(it, part)
	c := it.wgt.copy
	switch button {
	case 1:
		widget.Shared().Click(c, st, part, "left", nil)
	case 2:
		widget.Shared().Click(c, st, part, "middle", nil)
	case 4, 5:
		if up := d.hand(button); up != 0 {
			widget.Shared().Scroll(c, st, part, up > 0, nil)
		}
	}
}

func (d *Dock) showWidgetMenu(it *Item, t xproto.Timestamp) {
	ws := it.wgt
	if d.menu != nil {
		d.closeMenu()
	}
	st := d.widgetState(it, ws.part)
	widget.Shared().OpenMenu(ws.copy, st, func(list []widget.MenuEntry, err error) {
		if d.itemForCopy(ws.copy) == nil || !d.shown {
			return
		}
		if err != nil {
			ws.err = err.Error()
			d.paintItem(it)
			return
		}
		if len(list) == 0 {
			widget.Shared().MenuOpen(ws.copy, st, false, nil)
			return
		}
		entries := d.widgetEntries(it, list)
		if len(entries) == 0 {
			widget.Shared().MenuOpen(ws.copy, st, false, nil)
			return
		}
		i := d.indexOf(it)
		if i < 0 {
			return
		}
		d.showEntries(i, entries, t)
	})
}

func (d *Dock) widgetEntries(it *Item, list []widget.MenuEntry) []entry {
	var groups [][]entry
	var cur []entry
	for _, w := range list {
		if w.Label == "" && w.Hint == "" && w.Run == nil {
			if len(cur) > 0 {
				groups = append(groups, cur)
				cur = nil
			}
			continue
		}
		e := entry{label: ui.Printable(w.Label), hint: ui.Printable(w.Hint), mark: w.Marked}
		if w.Tone == "faint" {
			e.dim = true
		} else if w.Tone == "alert" {
			e.danger = true
		}
		if w.Run != nil {
			run := w.Run
			e.run = func(uint32) { run() }
		}
		cur = append(cur, e)
	}
	if len(cur) > 0 {
		groups = append(groups, cur)
	}
	var out []entry
	add := func(g []entry) {
		if len(g) == 0 {
			return
		}
		if len(out) > 0 {
			out = append(out, entry{})
		}
		out = append(out, g...)
	}
	if len(groups) > 0 {
		add(groups[0])
	}
	if cmds := d.commandEntries(it); len(cmds) > 0 {
		add(cmds)
	}
	for i := 1; i < len(groups); i++ {
		add(groups[i])
	}
	return out
}

func (d *Dock) RedrawWidget(c *widget.Copy) {
	it := d.itemForCopy(c)
	if it == nil {
		return
	}
	d.requestDraw(it, true)
	if d.under(it) && d.cfg.Tooltips {
		d.requestTip(it)
	}
	if d.menu != nil && d.menu.item == it && d.menu.prompt == nil {
		d.updateWidgetMenu(it)
	}
	if d.popup != nil && d.popup.copy == c {
		d.updateWidgetPopup()
	}
}

// --- the picture of a widget inside its slot ---

// widgetBox is where the SVG of a widget stands in the bar.
func (d *Dock) widgetBox(it *Item, slot image.Rectangle) (image.Rectangle, bool) {
	w, h, small := d.widgetSize(it)
	if slot.Empty() || w <= 0 || h <= 0 {
		return image.Rectangle{}, false
	}
	if w <= h {
		s := min(d.iconSize(h, small), slot.Dx(), slot.Dy())
		x := slot.Min.X + (slot.Dx()-s)/2
		y := slot.Min.Y + (slot.Dy()-s)/2
		return image.Rect(x, y, x+s, y+s), true
	}
	if d.cfg.Panel {
		return image.Rect(slot.Min.X, slot.Min.Y, min(slot.Max.X, slot.Min.X+w), slot.Max.Y), true
	}
	x := slot.Min.X + (slot.Dx()-w)/2
	y := slot.Min.Y + (slot.Dy()-h)/2
	return image.Rect(x, y, x+w, y+h), true
}

func (d *Dock) drawWidget(img *image.RGBA, it *Item, i int, slot image.Rectangle) {
	box, ok := d.widgetBox(it, slot)
	if !ok {
		return
	}
	it.wgt.at = box
	if d.highlighted(i, it) {
		mark := box
		if !d.cfg.Panel {
			if d.inTray(it) {
				mark = slot.Inset(1)
			} else {
				mark = box.Inset(-min(box.Dx(), box.Dy()) / 12)
			}
		}
		d.fillHover(img, mark, float64(min(mark.Dx(), mark.Dy()))/6)
	}
	if it.wgt.err != "" {
		d.drawWidgetError(img, box)
		return
	}
	if it.wgt.pic != nil {
		ui.DrawIcon(img, it.wgt.pic, box)
	}
}

func (d *Dock) drawWidgetError(img *image.RGBA, box image.Rectangle) {
	side := min(box.Dx(), box.Dy())
	if side < 8 {
		return
	}
	c := box.Min.Add(box.Size().Div(2))
	at := image.Rect(c.X-side*2/5, c.Y-side*2/5, c.X+side*2/5, c.Y+side*2/5)
	ui.RoundRect(img, at, float64(side)*2/5, color.NRGBA{0xe5, 0x48, 0x4d, 0xff})
	d.fonts.Center(img, "!", c.X, c.Y, side*3/5, side, color.White)
}

// highlighted reports whether the pointer is over the item, which is then lit behind its picture.
func (d *Dock) highlighted(i int, it *Item) bool { return i == d.hover && it.widget != "title" }

// fillHover paints the light behind an item under the pointer.
func (d *Dock) fillHover(img *image.RGBA, mark image.Rectangle, rad float64) {
	ui.RoundRect(img, mark, rad, ui.Fade(d.cfg.Highlight, d.cfg.Highlight.A/2))
}

// paintItem repaints one item after its widget has produced a new picture.
func (d *Dock) paintItem(it *Item) {
	i := d.indexOf(it)
	if i < 0 || !d.shown || d.w <= 0 || d.h <= 0 {
		return
	}
	d.paintSlot(i)
}

func (d *Dock) ensureFrame() {
	if d.frame != nil && d.base != nil && d.frameValid && d.frame.Rect.Dx() == d.w && d.frame.Rect.Dy() == d.h {
		return
	}
	r := image.Rect(0, 0, max(1, d.w), max(1, d.h))
	d.frame = image.NewRGBA(r)
	d.base = image.NewRGBA(r)
	rad := float64(d.cfg.IconSize) / 4
	if d.cfg.Fill {
		rad = 0
	}
	ui.RoundRect(d.base, r, rad, d.cfg.Background)
	lay := d.layout()
	if lay.tray >= 0 {
		d.shade(d.base, lay.tray)
	}
	d.frameValid = true
}

func (d *Dock) invalidate() { d.frameValid = false; d.frame, d.base = nil, nil }

func (d *Dock) paintAll() {
	if !d.shown || d.w <= 0 || d.h <= 0 {
		return
	}
	d.ensureFrame()
	draw.Draw(d.frame, d.frame.Rect, d.base, image.Point{}, draw.Src)
	d.drawItems(d.frame)
	d.x.Put(d.win, d.gc, d.frame)
}

func (d *Dock) paintSlot(i int) {
	if i < 0 || i >= len(d.items) || !d.shown || d.w <= 0 || d.h <= 0 {
		return
	}
	if d.drag != nil && d.drag.moved {
		d.paintAll()
		return
	}
	d.ensureFrame()
	lay := d.layout()
	if i >= len(lay.slots) {
		return
	}
	slot := lay.slots[i]
	if slot.Empty() {
		return
	}
	r := slot.Intersect(d.frame.Rect)
	if r.Empty() {
		return
	}
	sub := d.frame.SubImage(r).(*image.RGBA)
	draw.Draw(sub, r, d.base, r.Min, draw.Src)
	d.drawItem(sub, i, slot, -1)
	d.x.PutAt(d.win, d.gc, sub, r.Min)
}

func (d *Dock) drawItems(img *image.RGBA) {
	lay := d.layout()
	order := make([]int, 0, len(d.items))
	held := -1
	for i, it := range d.items {
		if d.drag != nil && d.drag.moved && d.drag.item == it {
			held = i
		} else {
			order = append(order, i)
		}
	}
	if held >= 0 {
		order = append(order, held)
	}
	for _, i := range order {
		if i >= len(lay.slots) || lay.slots[i].Empty() {
			continue
		}
		d.drawItem(img, i, lay.slots[i], held)
	}
}

func (d *Dock) drawItem(img *image.RGBA, i int, s image.Rectangle, held int) {
	it := d.items[i]
	if s.Empty() {
		return
	}
	if i == held && !d.drag.out {
		s = d.heldSlot(s)
	}
	if it.wgt != nil {
		d.drawWidget(img, it, i, s)
		return
	}
	small := d.inTray(it)
	if d.cfg.Panel && (it.widget == "menu" || it.widget == "title") && d.cfg.Tray {
		small = true
	}
	size := d.cfg.IconSize
	if small {
		size = d.smallIcon()
	}
	size = min(size, s.Dx(), s.Dy())
	c := s.Min.Add(s.Size().Div(2))
	at := image.Rect(c.X-size/2, c.Y-size/2, c.X-size/2+size, c.Y-size/2+size)
	mark := at.Inset(-size / 12)
	if small {
		mark = s.Inset(1)
		if it.widget == "title" {
			at = s.Inset(3)
		}
	}
	active := slices.Contains(it.wins, d.active)
	if active {
		ui.RoundRect(img, mark, float64(size)/6, d.cfg.Highlight)
	}
	if d.highlighted(i, it) {
		d.fillHover(img, mark, float64(size)/6)
	}
	switch {
	case it.widget == "title":
		d.panelTitle(img, s)
	case it.widget == "menu":
		d.panelMenu(img, at)
	default:
		icon := it.icon
		if i == held && d.drag.out {
			icon = ui.OffIcon(icon)
		}
		ui.DrawIcon(img, icon, at)
		if it.tray != nil && it.tray.props.status == "NeedsAttention" {
			d.drawAttention(img, at)
		}
	}
	d.drawMarks(img, s, it, active)
}
