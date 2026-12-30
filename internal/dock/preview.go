package dock

import (
	"image"
	"image/color"
	"slices"
	"time"

	"github.com/jezek/xgb/composite"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// preview shows small pictures of the windows of an app beside its icon. The compositor keeps
// the pictures, so without one there are only tooltips.
type preview struct {
	item  *Item
	wins  []xproto.Window
	all   []xproto.Window   // also those that did not fit
	cells []image.Rectangle // in the window of the preview
	rect  image.Rectangle   // on the screen
	hover int
	cross bool // the pointer is on the button that closes
}

const (
	thumbW, thumbH = 220, 138
	thumbTitle     = 26
	previewPad     = 8
	previewWait    = 400 * time.Millisecond
	previewStay    = 250 * time.Millisecond // enough to move from the icon to the pictures
)

func (d *Dock) canPreview(it *Item) bool {
	return d.cfg.Previews && d.hasComposite && len(it.wins) > 0 && d.x.Composited()
}

// planPreview opens the preview for an item after a while, or closes it if there is none.
func (d *Dock) planPreview(it *Item) {
	switch {
	case it != nil && d.preview != nil && d.preview.item == it:
		d.previewT.Stop()
	case it != nil && d.preview != nil:
		d.previewWant = it
		d.openPreview()
	case it != nil:
		d.previewWant = it
		d.previewT.Reset(previewWait)
	case d.preview != nil:
		d.previewWant = nil
		d.previewT.Reset(previewStay)
	default:
		d.previewT.Stop()
	}
}

func (d *Dock) previewTick() {
	if d.previewWant != nil && d.menu == nil && d.drag == nil && d.shown {
		d.openPreview()
	} else {
		d.closePreview()
	}
}

func (d *Dock) closePreview() {
	d.previewT.Stop()
	d.previewWant = nil
	if d.preview != nil {
		d.preview = nil
		xproto.UnmapWindow(d.x.Conn, d.previewWin)
		if d.cfg.Autohide && d.shown {
			d.hideT.Reset(d.cfg.HideDelay)
		}
	}
}

func (d *Dock) openPreview() {
	it := d.previewWant
	d.previewT.Stop()
	d.previewWant = nil
	i := d.indexOf(it)
	if i < 0 || !d.canPreview(it) {
		d.closePreview()
		return
	}
	long := d.screen.Dx()
	if d.vertical() {
		long = d.screen.Dy()
	}
	cells, size := previewCells(len(it.wins), long, d.vertical())
	p := &preview{item: it, wins: slices.Clone(it.wins[:len(cells)]), all: slices.Clone(it.wins), cells: cells, hover: -1, rect: d.beside(i, size.X, size.Y)}
	for _, w := range p.wins {
		if img := d.thumbnail(w); img != nil {
			d.thumbs[w] = img // a minimized window has no picture, so the last one is kept
		}
	}
	d.preview = p
	xproto.UnmapWindow(d.x.Conn, d.tip)
	d.x.Move(d.previewWin, p.rect)
	d.x.Raise(d.previewWin)
	d.drawPreview()
}

// previewCells places as many windows as fit into a row, or a column beside a vertical dock.
func previewCells(n, long int, column bool) (cells []image.Rectangle, size image.Point) {
	cell := image.Pt(thumbW, thumbTitle+thumbH)
	step := image.Pt(cell.X+previewPad, 0)
	if column {
		step = image.Pt(0, cell.Y+previewPad)
	}
	n = max(1, min(n, (long-previewPad)/(step.X+step.Y)))
	for i := range n {
		at := image.Pt(previewPad, previewPad).Add(step.Mul(i))
		cells = append(cells, image.Rectangle{Min: at, Max: at.Add(cell)})
	}
	return cells, cells[n-1].Max.Add(image.Pt(previewPad, previewPad))
}

func crossOf(c image.Rectangle) image.Rectangle {
	return image.Rect(c.Max.X-thumbTitle, c.Min.Y, c.Max.X, c.Min.Y+thumbTitle)
}

const iconClose = `<path d="M6 6l12 12M18 6L6 18"/>`

func (d *Dock) drawPreview() {
	pr, p := d.preview, d.paint
	img := image.NewRGBA(image.Rect(0, 0, pr.rect.Dx(), pr.rect.Dy()))
	bg := d.cfg.Background
	bg.A = max(bg.A, 0xf0)
	p.Card(img, img.Rect, ui.CardStyle{Fill: bg, Border: true})
	for i, c := range pr.cells {
		w := pr.wins[i]
		if i == pr.hover {
			p.Card(img, c, ui.CardStyle{Fill: bg, Hover: true})
		}
		title := d.x.Title(w)
		if title == "" {
			title = pr.item.name
		}
		mid := c.Min.Y + thumbTitle/2 - 1
		x := c.Min.X + 4
		if w == d.active {
			p.RowMark(img, image.Rect(x, c.Min.Y, x+3, c.Min.Y+thumbTitle), p.Accent)
			x += 12
		}
		p.LabelIn(img, image.Rect(x, mid-9, c.Max.X-thumbTitle-4, mid+9), title, ui.Small, ui.Left, color.NRGBA{})
		if i == pr.hover {
			col := p.Text
			if pr.cross {
				col = ui.Red
			}
			p.IconButton(img, crossOf(c), iconClose, ui.IconButtonStyle{Color: col, On: pr.cross}, nil)
		}
		area := image.Rect(c.Min.X, c.Min.Y+thumbTitle, c.Max.X, c.Max.Y)
		if shot := d.thumbs[w]; shot != nil {
			at := area.Min.Add(area.Size().Sub(shot.Rect.Size()).Div(2))
			ui.DrawIcon(img, shot, image.Rectangle{Min: at, Max: at.Add(shot.Rect.Size())})
		} else {
			at := area.Min.Add(area.Size().Sub(image.Pt(d.cfg.IconSize, d.cfg.IconSize)).Div(2))
			ui.DrawIcon(img, pr.item.icon, image.Rectangle{Min: at, Max: at.Add(image.Pt(d.cfg.IconSize, d.cfg.IconSize))})
		}
	}
	d.x.Put(d.previewWin, d.previewGC, img)
}

func (d *Dock) pointPreview(x, y int16) {
	p, at := d.preview, image.Pt(int(x), int(y))
	i := slices.IndexFunc(p.cells, func(c image.Rectangle) bool { return at.In(c) })
	cross := i >= 0 && at.In(crossOf(p.cells[i]))
	if i != p.hover || cross != p.cross {
		p.hover, p.cross = i, cross
		d.drawPreview()
	}
}

// previewEvent handles what happens in the window of the preview.
func (d *Dock) previewEvent(ev any) bool {
	p := d.preview
	switch e := ev.(type) {
	case xproto.EnterNotifyEvent:
		if e.Event != d.previewWin {
			return false
		}
		if p != nil {
			d.previewT.Stop()
			d.hideT.Stop()
			d.pointPreview(e.EventX, e.EventY)
		}
	case xproto.MotionNotifyEvent:
		if e.Event != d.previewWin {
			return false
		}
		if p != nil {
			d.pointPreview(e.EventX, e.EventY)
		}
	case xproto.LeaveNotifyEvent:
		if e.Event != d.previewWin {
			return false
		}
		if p != nil {
			d.pointPreview(-1, -1)
			d.planPreview(nil)
			if d.cfg.Autohide {
				d.hideT.Reset(d.cfg.HideDelay)
			}
		}
	case xproto.ButtonPressEvent:
		if e.Event != d.previewWin {
			return false
		}
		if p == nil || p.hover < 0 {
			return true
		}
		w := p.wins[p.hover]
		switch {
		case e.Detail == 2, e.Detail == 1 && p.cross:
			d.x.Ask(w, "_NET_CLOSE_WINDOW", uint32(e.Time), 2)
		case e.Detail == 1:
			d.closePreview()
			d.activate(w, e.Time)
		}
	case xproto.ExposeEvent:
		if e.Window != d.previewWin {
			return false
		}
		if p != nil {
			d.drawPreview()
		}
	default:
		return false
	}
	return true
}

// syncPreview follows windows that open and close while the preview is there.
func (d *Dock) syncPreview() {
	for w := range d.thumbs {
		if d.clients[w] == nil {
			delete(d.thumbs, w)
		}
	}
	p := d.preview
	if p == nil {
		return
	}
	if d.indexOf(p.item) < 0 || len(p.item.wins) == 0 {
		d.closePreview()
	} else if !slices.Equal(p.all, p.item.wins) {
		d.previewWant = p.item
		d.openPreview()
	}
}

// thumbnail takes a small picture of a window, also when others cover it. It is nil for a minimized one.
func (d *Dock) thumbnail(w xproto.Window) *image.RGBA {
	c := d.x.Conn
	a, err := xproto.GetWindowAttributes(c, w).Reply()
	if err != nil || a.MapState != xproto.MapStateViewable {
		return nil
	}
	frame := w // the window manager puts windows into frames, and only those have pictures
	for {
		t, err := xproto.QueryTree(c, frame).Reply()
		if err != nil {
			return nil
		}
		if t.Parent == t.Root || t.Parent == 0 {
			break
		}
		frame = t.Parent
	}
	g, err := xproto.GetGeometry(c, xproto.Drawable(w)).Reply()
	if err != nil {
		return nil
	}
	f, err := xproto.GetGeometry(c, xproto.Drawable(frame)).Reply()
	if err != nil || f.Depth != 24 && f.Depth != 32 {
		return nil
	}
	at, err := xproto.TranslateCoordinates(c, w, frame, 0, 0).Reply()
	if err != nil {
		return nil
	}
	pix, err := xproto.NewPixmapId(c)
	if err != nil || composite.NameWindowPixmapChecked(c, frame, pix).Check() != nil {
		return nil
	}
	defer xproto.FreePixmap(c, pix)
	border := int(f.BorderWidth)
	r := image.Rect(0, 0, int(g.Width), int(g.Height)).Add(image.Pt(int(at.DstX)+border, int(at.DstY)+border)).
		Intersect(image.Rect(0, 0, int(f.Width)+2*border, int(f.Height)+2*border))
	if r.Empty() {
		return nil
	}
	s := newShrink(r.Size(), image.Pt(thumbW, thumbH))
	rows := max(1, 1<<20/(r.Dx()*4))
	for y := 0; y < r.Dy(); y += rows {
		n := min(rows, r.Dy()-y)
		p, err := xproto.GetImage(c, xproto.ImageFormatZPixmap, xproto.Drawable(pix), int16(r.Min.X), int16(r.Min.Y+y),
			uint16(r.Dx()), uint16(n), 0xffffffff).Reply()
		if err != nil || len(p.Data) < n*r.Dx()*4 {
			return nil
		}
		for i := range n {
			s.add(y+i, p.Data[i*r.Dx()*4:][:r.Dx()*4])
		}
	}
	return s.image()
}

// shrink averages the rows of a large picture into a small one, so that the large one is never in memory.
type shrink struct {
	from, to image.Point
	sum      []uint32 // blue, green, red and how many
}

func newShrink(from, fit image.Point) *shrink {
	to := from
	if from.X > fit.X || from.Y > fit.Y {
		to = image.Pt(fit.X, from.Y*fit.X/from.X)
		if to.Y > fit.Y {
			to = image.Pt(from.X*fit.Y/from.Y, fit.Y)
		}
		to = image.Pt(max(1, to.X), max(1, to.Y))
	}
	return &shrink{from, to, make([]uint32, to.X*to.Y*4)}
}

func (s *shrink) add(y int, row []byte) {
	line := s.sum[y*s.to.Y/s.from.Y*s.to.X*4:]
	for x := range s.from.X {
		to, p := line[x*s.to.X/s.from.X*4:][:4], row[x*4:][:4]
		to[0] += uint32(p[0])
		to[1] += uint32(p[1])
		to[2] += uint32(p[2])
		to[3]++
	}
}

func (s *shrink) image() *image.RGBA {
	img := image.NewRGBA(image.Rectangle{Max: s.to})
	for i := 0; i < len(s.sum); i += 4 {
		if n := s.sum[i+3]; n > 0 {
			img.Pix[i], img.Pix[i+1], img.Pix[i+2] = uint8(s.sum[i+2]/n), uint8(s.sum[i+1]/n), uint8(s.sum[i]/n)
		}
		img.Pix[i+3] = 255
	}
	return img
}
