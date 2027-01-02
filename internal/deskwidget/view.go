package deskwidget

import (
	"errors"
	"image"
	"log"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/desk"
	"github.com/unra73d/x11-aura-go/internal/part"
	"github.com/unra73d/x11-aura-go/internal/screens"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"github.com/unra73d/x11-aura-go/internal/widget"
)

var sizeHeight = [...]int{desk.Small: 96, desk.Medium: 144, desk.Large: 216}

// item is one placed desktop widget that has a widget file.
type item struct {
	id    string
	place desk.Placement
	copy  *widget.Copy
	win   *win
	mon   *screens.Output

	w, h     int
	most     int
	widthSet bool
	seq      int // the last width request

	visible bool
	painted bool // the window holds the last picture
	drawing bool
	dirty   bool
	err     string
	svg     string
	imgW    int
	imgH    int
	font    string
	edit    bool
}

// view is the part and the widget host's bar.
type view struct {
	x      *ui.X
	p      *part.Part
	locked func() bool
	posts  chan func()

	theme      widget.Theme
	font       string
	paint      *ui.Paint
	composited bool
	monitors   []*screens.Output
	places     []desk.Placement
	items      []*item
	store      *store
	editing    bool
	closes     map[string]*editClose
	drag       *drag
	menu       *widgetMenu
	menuWin    xproto.Window
	menuGC     xproto.Gcontext
}

func (v *view) itemForCopy(c *widget.Copy) *item {
	for _, it := range v.items {
		if it.copy == c {
			return it
		}
	}
	return nil
}

func (v *view) monitor(key string) *screens.Output {
	for _, o := range v.monitors {
		if o.On && o.Key() == key {
			return o
		}
	}
	return nil
}

func (v *view) apply(redraw bool) {
	host := widget.Shared()
	old := map[string]*item{}
	for _, it := range v.items {
		old[it.id] = it
	}
	var next []*item
	for _, p := range v.places {
		it := old[p.ID]
		delete(old, p.ID)
		if !host.Has(p.Widget, widget.PlaceDesktop) {
			if it != nil {
				v.drop(it)
			}
			continue
		}
		fresh := it == nil
		if !fresh && it.place.Widget != p.Widget {
			v.drop(it)
			it, fresh = nil, true
		}
		if fresh {
			it = v.newItem(p)
			if it == nil {
				continue
			}
		} else {
			it.place = p
		}
		next = append(next, it)
		v.attach(it, fresh, redraw)
	}
	for _, it := range old {
		v.drop(it)
	}
	v.items = next
	if v.editing && len(v.items) == 0 {
		v.stopEditing()
	} else {
		v.syncCloseButtons()
	}
}

func (v *view) newItem(p desk.Placement) *item {
	c := widget.Shared().NewCopy(p.Widget, widget.PlaceDesktop, v)
	if c == nil {
		log.Printf("desktop widget %q is missing", p.Widget)
		return nil
	}
	return &item{id: p.ID, place: p, copy: c, win: newWin(v.x)}
}

func (v *view) drop(it *item) {
	it.seq++
	if it.win != nil {
		it.win.destroy()
	}
	if it.copy != nil {
		widget.Shared().RemoveCopy(it.copy)
	}
}

func heightOf(s desk.Size) int {
	if int(s) < 0 || int(s) >= len(sizeHeight) {
		return sizeHeight[desk.Medium]
	}
	return sizeHeight[s]
}

func (v *view) attach(it *item, fresh, redraw bool) {
	if !fresh && redraw {
		it.err = ""
	}
	mon := v.monitor(it.place.Monitor)
	h := heightOf(it.place.Size)
	most := 0
	if mon != nil {
		most = mon.Area().Dx()
	}
	needWidth := fresh || redraw || !it.widthSet || it.h != h || it.most != most
	it.mon, it.h, it.most = mon, h, most
	if mon == nil {
		it.widthSet = false
		v.updateVisible(it)
		return
	}
	if needWidth {
		it.widthSet = false
		v.askWidth(it)
		return
	}
	v.layout(it)
	became := v.updateVisible(it)
	if became || redraw && it.visible {
		v.requestDraw(it)
	}
}

func (v *view) askWidth(it *item) {
	if it.mon == nil {
		return
	}
	it.seq++
	seq := it.seq
	most, h := it.most, it.h
	widget.Shared().Width(it.copy, widget.State{H: h, Most: most, Theme: v.theme}, func(w int, err error) {
		if v.itemForCopy(it.copy) != it || it.seq != seq {
			return
		}
		if err != nil {
			v.fail(it, err)
			return
		}
		it.w, it.widthSet = min(max(w, 0), most), true
		v.layout(it)
		v.updateVisible(it)
		if it.visible {
			v.requestDraw(it)
		}
	})
}

// layout puts the window around the content rectangle of the placement.
func (v *view) layout(it *item) {
	if it.mon == nil || !it.widthSet {
		return
	}
	r := it.mon.Area()
	at := image.Pt(r.Min.X+it.place.X, r.Min.Y+it.place.Y)
	it.win.setContent(image.Rectangle{Min: at, Max: at.Add(image.Pt(it.w, it.h))})
}

// hide unmaps the window and forgets its picture.
func (v *view) hide(it *item) {
	it.win.unmap()
	it.painted = false
	it.dirty = false
}

func (v *view) requestDraw(it *item) {
	if it == nil || it.win == nil || !it.widthSet || !it.visible {
		return
	}
	if it.drawing {
		it.dirty = true
		return
	}
	it.drawing = true
	st := widget.State{W: it.w, H: it.h, Most: it.most, Theme: v.theme}
	widget.Shared().Draw(it.copy, st, func(pic widget.Picture, err error) {
		it.drawing = false
		if v.itemForCopy(it.copy) != it {
			return
		}
		if err != nil {
			v.fail(it, err)
			return
		}
		if !it.visible {
			it.dirty = false
			return
		}
		it.err = ""
		same := it.painted && it.win.mapped && it.svg == pic.SVG && it.font == v.font &&
			it.edit == v.editing && it.imgW == pic.Img.Rect.Dx() && it.imgH == pic.Img.Rect.Dy()
		if !same {
			it.svg, it.imgW, it.imgH, it.font, it.edit = pic.SVG, pic.Img.Rect.Dx(), pic.Img.Rect.Dy(), v.font, v.editing
			padded, _ := ui.Shadow(pic.Img)
			v.drawTrash(it, padded)
			was := it.win.mapped
			it.win.mapWindow()
			it.win.put(padded, pic.Img)
			it.painted = true
			if !was {
				restack(v.x, v.wins())
			}
		}
		if it.dirty {
			it.dirty = false
			v.requestDraw(it)
		}
	})
}

func (v *view) wins() []*win {
	// restack puts earlier entries higher, so the edit crosses come before the widgets.
	list := make([]*win, 0, len(v.items)+len(v.closes))
	for _, c := range v.closes {
		if c != nil {
			list = append(list, c.win)
		}
	}
	for _, it := range v.items {
		list = append(list, it.win)
	}
	return list
}

func (v *view) fail(it *item, err error) {
	if it.err != err.Error() {
		log.Printf("desktop widget %s: %v", it.place.Widget, err)
	}
	it.err = err.Error()
	it.drawing, it.dirty = false, false
	v.updateVisible(it)
}

// --- the desktop as the widget host sees it ---

func (v *view) Post(f func()) { part.Post(v.p, v.posts, f) }

func (v *view) RedrawWidget(c *widget.Copy) {
	it := v.itemForCopy(c)
	if it == nil {
		return
	}
	v.updateVisible(it)
	if !it.visible {
		return
	}
	v.requestDraw(it)
}

func (v *view) OpenWidgetMenu(c *widget.Copy) {}

func (v *view) OpenPopup(c *widget.Copy, p *widget.Popup) {}

func (v *view) OpenAsk(c *widget.Copy, a *widget.Ask) {}

func (v *view) WidgetFailed(c *widget.Copy, msg string) {
	it := v.itemForCopy(c)
	if it == nil {
		return
	}
	v.fail(it, errors.New(msg))
}
