package shot

import (
	"errors"
	"image"
	"image/color"
	"image/draw"
	"math"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/pix"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const (
	panelH = 64 // the strip with the buttons along the bottom
	minW   = 680 // room for the controls, also on a small picture
	btnH   = 40 // the height of a button in the panel
	btnTh  = 40 // the width of a thickness button
	btnCol = 44 // the width of the colour button
)

// thickness is one of the three buttons for the width of a line.
type thickness struct {
	width float64
}

var thicknesses = []thickness{{3}, {6}, {12}}

// red is the colour of a line until the picker is used.
var red = color.NRGBA{R: 0xe5, G: 0x48, B: 0x4d, A: 0xff}

// editor is the window that shows the chosen picture and lets the user mark it.
type editor struct {
	*ui.Paint
	x    *ui.X
	win  xproto.Window
	gc   xproto.Gcontext
	size image.Point

	src   *image.RGBA
	at    image.Rectangle // where the picture is drawn in the window
	scale float64         // window pixels for a picture pixel

	marks   []mark
	redo    []mark
	cur     mark
	drawing bool
	colour  color.NRGBA
	width   float64

	mouse   image.Point
	holding func(at image.Point, done bool) // follows the pointer while a button of the picker is down
	picker  *ui.ColorPicker

	img, base *image.RGBA // the window, and the same without the line being drawn

	ok, done bool
}

// edit opens the editor with a copy of the picture. It returns the picture with the
// marks, or nil when the shot is cancelled.
func edit(x *ui.X, events <-chan xgb.Event, src *image.RGBA) (*image.RGBA, error) {
	t := conf.Logged(conf.LoadTheme())
	t.Background.A = 0xff
	e := &editor{x: x, src: src, colour: red, width: thicknesses[1].width}
	e.Paint = ui.NewPaint(t)
	need := ui.ColorPickerSize(false)
	minH := max(panelH+60, need.Y+20)
	least := image.Pt(max(minW, need.X+20), minH)
	want := image.Pt(max(src.Rect.Dx(), least.X), max(src.Rect.Dy()+panelH, minH))
	e.win, e.gc, e.size = x.Normal("aura-shot", "Screenshot", want, least,
		ui.LoadIcon(apps.FindIcon("aura-shot", "", 48), 48), xproto.EventMaskButtonRelease)
	x.Solid(e.win, t.Background)
	s := x.PointerScreen()
	at := s.Min.Add(s.Size().Sub(e.size).Div(2))
	x.Move(e.win, image.Rectangle{Min: at, Max: at.Add(e.size)})
	hints := make([]uint32, 18)
	hints[0] = 1<<2 | 1<<3 | 1<<4 | 1<<9 // position, size, the smallest size and gravity
	hints[1], hints[2], hints[3], hints[4], hints[5], hints[6] =
		uint32(at.X), uint32(at.Y), uint32(e.size.X), uint32(e.size.Y), uint32(least.X), uint32(least.Y)
	hints[17] = xproto.GravityCenter // the frame is in the middle too
	x.Set32(e.win, "WM_NORMAL_HINTS", xproto.AtomWmSizeHints, hints...)
	defer func() {
		xproto.DestroyWindow(x.Conn, e.win)
		x.Sync()
	}()
	e.redraw()
	// A menu or the search bar may still hold the pointer and keyboard while it
	// closes; wait for it so the first click is not lost.
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if x.InputFree() {
			break
		}
	}
	xproto.MapWindow(x.Conn, e.win)
	for !e.done {
		ev, ok := <-events
		if !ok {
			return nil, errors.New("lost the X connection")
		}
		e.handle(ev)
	}
	if !e.ok {
		return nil, nil
	}
	out := image.NewRGBA(src.Rect)
	draw.Draw(out, out.Rect, src, src.Rect.Min, draw.Src)
	for _, m := range e.marks {
		drawMark(out, image.Point{}, 1, out.Rect, m)
	}
	return out, nil
}

func (e *editor) handle(ev xgb.Event) {
	switch ev := ev.(type) {
	case xproto.ExposeEvent:
		e.redraw()
	case xproto.ConfigureNotifyEvent:
		if s := image.Pt(int(ev.Width), int(ev.Height)); s != e.size {
			e.size = s
			e.redraw()
		}
	case xproto.ButtonPressEvent:
		if ev.Detail != 1 {
			break
		}
		e.mouse = image.Pt(int(ev.EventX), int(ev.EventY))
		if e.Click(ev.EventX, ev.EventY) || e.done || e.picker != nil {
			break
		}
		if p := e.mouse; p.In(e.at) && !e.drawing {
			e.drawing = true
			e.cur = mark{points: []pt{e.toPic(p)}, colour: e.colour, width: e.width}
			e.show()
		}
	case xproto.ButtonReleaseEvent:
		if ev.Detail != 1 {
			break
		}
		e.mouse = image.Pt(int(ev.EventX), int(ev.EventY))
		if e.holding != nil {
			f := e.holding
			e.holding = nil
			f(e.mouse, true)
		} else if e.drawing {
			e.finish()
		}
	case xproto.MotionNotifyEvent:
		e.mouse = image.Pt(int(ev.EventX), int(ev.EventY))
		if e.holding != nil {
			e.holding(e.mouse, false)
		} else if e.drawing {
			e.drag(int(ev.EventX), int(ev.EventY))
		} else if e.Point(ev.EventX, ev.EventY) {
			e.redraw()
		}
	case xproto.LeaveNotifyEvent:
		if e.holding == nil && !e.drawing && e.Leave() {
			e.redraw()
		}
	case xproto.KeyPressEvent:
		k := e.x.Key(ev)
		if e.picker != nil {
			e.picker.Key(e.x, e.win, k, ev)
			break
		}
		switch {
		case k.Ctrl && k.Code == 52 && k.Shift: // Ctrl+Shift+Z, in any layout
			e.redo1()
		case k.Ctrl && k.Code == 52: // Ctrl+Z
			e.undo()
		case k.Sym == ui.KeyEscape:
			e.ok, e.done = false, true
		}
	case xproto.SelectionNotifyEvent:
		if ev.Property != 0 && e.picker != nil {
			e.picker.Paste(e.x, e.win)
		}
	case xproto.ClientMessageEvent:
		if e.x.Asked(ev) {
			e.ok, e.done = false, true
		}
	}
}

// place fits the picture in the space above the panel, centred, never enlarged.
func (e *editor) place() {
	stage := image.Rect(0, 0, e.size.X, max(1, e.size.Y-panelH))
	pw, ph := e.src.Rect.Dx(), e.src.Rect.Dy()
	e.scale = min(1, min(float64(stage.Dx())/float64(pw), float64(stage.Dy())/float64(ph)))
	dw := max(1, int(float64(pw)*e.scale+.5))
	dh := max(1, int(float64(ph)*e.scale+.5))
	x := stage.Min.X + (stage.Dx()-dw)/2
	y := stage.Min.Y + (stage.Dy()-dh)/2
	e.at = image.Rect(x, y, x+dw, y+dh)
}

func (e *editor) redraw() {
	if e.size.X < 1 || e.size.Y < 1 {
		return
	}
	img := e.Begin(e.size)
	ui.RoundRect(img, img.Rect, 0, e.dark())
	e.place()
	if e.at.Size() == e.src.Rect.Size() {
		draw.Draw(img, e.at, e.src, e.src.Rect.Min, draw.Src)
	} else {
		pix.Scale(img, e.at, e.src, e.src.Rect, false)
	}
	for _, m := range e.marks {
		drawMark(img, e.at.Min, e.scale, e.at, m)
	}
	e.drawPanel(img)
	if e.picker != nil {
		e.picker.Draw(img, e.size)
	}
	e.base = image.NewRGBA(img.Rect)
	copy(e.base.Pix, img.Pix)
	e.img = img
	e.x.Put(e.win, e.gc, img)
}

func (e *editor) drawPanel(img *image.RGBA) {
	p := image.Rect(0, e.size.Y-panelH, e.size.X, e.size.Y)
	ui.RoundRect(img, p, 0, ui.Fade(e.Background, 0xc8))
	ui.RoundRect(img, image.Rect(p.Min.X, p.Min.Y, p.Max.X, p.Min.Y+1), 0, ui.Fade(e.Text, 0x18))
	y := p.Min.Y + (panelH-btnH)/2
	x := 16
	e.colourButton(img, image.Rect(x, y, x+btnCol, y+btnH))
	x += btnCol + 12
	for _, th := range thicknesses {
		r := image.Rect(x, y, x+btnTh, y+btnH)
		hover := e.Spot(r, func() { e.width = th.width; e.redraw() })
		chosen := e.width == th.width
		fill := ui.Fade(e.Highlight, e.Highlight.A*2/3)
		if chosen || hover {
			fill = e.Highlight
		}
		if chosen {
			ui.RoundRect(img, r.Inset(-2), 12, e.Text)
		}
		ui.RoundRect(img, r, 10, e.shade(fill))
		ink := ui.Fade(e.Text, 0xc0)
		if chosen || hover {
			ink = e.Text
		}
		cx, cy := (r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2
		h := int(th.width)
		ui.RoundRect(img, image.Rect(cx-11, cy-h/2, cx+11, cy-h/2+h), float64(h)/2, ink)
		x += btnTh + 8
	}
	x += 8
	undoR := image.Rect(x, y, x+78, y+btnH)
	x += 78 + 4
	redoR := image.Rect(x, y, x+78, y+btnH)
	e.action(img, undoR, "Undo", len(e.marks) > 0 && !e.drawing, e.undo)
	e.action(img, redoR, "Redo", len(e.redo) > 0 && !e.drawing, e.redo1)

	cancelW, okW := 92, 76
	okR := image.Rect(p.Max.X-16-okW, y, p.Max.X-16, y+btnH)
	cancelR := image.Rect(okR.Min.X-8-cancelW, y, okR.Min.X-8, y+btnH)
	e.pill(img, cancelR, "Cancel", false, func() { e.ok, e.done = false, true })
	e.pill(img, okR, "OK", true, func() { e.ok, e.done = true, true })
}

// dark is the colour around the picture, as in the picture viewer.
func (e *editor) dark() color.NRGBA {
	b := e.Background
	return color.NRGBA{R: b.R / 2, G: b.G / 2, B: b.B / 2, A: 0xff}
}

// shade is c laid over an opaque panel, so a button keeps its colour and its edge.
func (e *editor) shade(c color.NRGBA) color.NRGBA {
	return over(over(e.dark(), ui.Fade(e.Background, 0xc8)), c)
}

func over(dst, src color.NRGBA) color.NRGBA {
	if src.A == 0 {
		return dst
	}
	if src.A == 255 {
		return src
	}
	a, inv := uint32(src.A), uint32(255-src.A)
	mix := func(s, d uint8) uint8 { return uint8((uint32(s)*a + uint32(d)*inv + 127) / 255) }
	return color.NRGBA{R: mix(src.R, dst.R), G: mix(src.G, dst.G), B: mix(src.B, dst.B), A: 0xff}
}

// colourButton shows the current colour and opens the picker.
func (e *editor) colourButton(img *image.RGBA, r image.Rectangle) {
	if e.Spot(r, e.openColour) {
		ui.RoundRect(img, r, 12, e.Highlight)
	}
	cx, cy := (r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2
	at := image.Rect(cx-14, cy-14, cx+14, cy+14)
	ui.RoundRect(img, at.Inset(-2), 16, ui.Fade(e.Text, 0x60))
	ui.RoundRect(img, at, 14, e.colour)
}

// openColour opens the settings picker over the editor, with the current colour.
func (e *editor) openColour() {
	if e.picker != nil || e.drawing {
		return
	}
	p := ui.NewColorPicker(e.Paint, e.colour, false, image.Rectangle{})
	p.Hold = func(f func(at image.Point, done bool)) {
		e.holding = f
		f(e.mouse, false)
	}
	p.Changed = func(c color.NRGBA, done bool) {
		e.colour = c
		e.redraw()
	}
	p.Closed = func() {
		e.picker = nil
		e.redraw()
	}
	e.picker = p
	e.redraw()
}

func (e *editor) label(img *image.RGBA, r image.Rectangle, s string, c color.NRGBA) {
	e.Bold.Center(img, s, (r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2, 15, r.Dx()-6, c)
}

// action draws a quiet button that is faded and does nothing when it cannot act.
func (e *editor) action(img *image.RGBA, r image.Rectangle, label string, on bool, do func()) {
	if !on {
		e.label(img, r, label, ui.Fade(e.Text, 0x78))
		return
	}
	c := e.Text
	if e.Spot(r, do) {
		ui.RoundRect(img, r, 10, e.Highlight)
		c = ui.Bright(e.Text)
	}
	e.label(img, r, label, c)
}

// pill is a rounded button with a faint edge, like the controls of the picture viewer.
func (e *editor) pill(img *image.RGBA, r image.Rectangle, label string, strong bool, do func()) {
	hover := e.Spot(r, do)
	rad := float64(r.Dy()) / 2
	bg, c := ui.Fade(e.Background, 0x90), e.Text
	if strong {
		bg = ui.Fade(e.Highlight, e.Highlight.A/2)
	}
	if hover {
		bg, c = e.Highlight, ui.Bright(e.Text)
	}
	ui.Bordered(img, r, rad, bg, e.Text)
	e.label(img, r, label, c)
}

// toPic maps a place in the window to picture coordinates, at the middle of its pixel.
func (e *editor) toPic(p image.Point) pt {
	return pt{(float64(p.X) + .5 - float64(e.at.Min.X)) / e.scale,
		(float64(p.Y) + .5 - float64(e.at.Min.Y)) / e.scale}
}

// toPicClamped maps a place in the window, staying inside the picture.
func (e *editor) toPicClamped(p image.Point) pt {
	q := e.toPic(p)
	hi := func(v, size float64) float64 { return min(max(v, .5), max(.5, size-.5)) }
	return pt{hi(q.x, float64(e.src.Rect.Dx())), hi(q.y, float64(e.src.Rect.Dy()))}
}

func (e *editor) drag(x, y int) {
	if !e.cur.add(e.toPicClamped(image.Pt(x, y))) {
		return
	}
	e.show()
}

// show draws the growing line in the part around its last piece, from the picture
// below it, so that a pixel is blended once.
func (e *editor) show() {
	n := len(e.cur.points)
	if n == 0 {
		return
	}
	a, c := e.cur.points[n-1], e.cur.points[n-1]
	if n > 1 {
		a = e.cur.points[n-2]
	}
	at := func(p pt) pt {
		return pt{float64(e.at.Min.X) + p.x*e.scale, float64(e.at.Min.Y) + p.y*e.scale}
	}
	da, dc := at(a), at(c)
	r := e.cur.width*e.scale/2 + 2
	b := image.Rect(int(math.Floor(min(da.x, dc.x)-r)), int(math.Floor(min(da.y, dc.y)-r)),
		int(math.Ceil(max(da.x, dc.x)+r)), int(math.Ceil(max(da.y, dc.y)+r))).Intersect(e.at)
	if b.Empty() || e.base == nil {
		return
	}
	draw.Draw(e.img, b, e.base, b.Min, draw.Src)
	drawMark(e.img, e.at.Min, e.scale, b, e.cur)
	e.x.PutAt(e.win, e.gc, e.img.SubImage(b).(*image.RGBA), b.Min)
	e.x.Sync()
}

func (e *editor) finish() {
	e.drawing = false
	if len(e.cur.points) > 0 {
		e.marks = append(e.marks, e.cur)
		e.redo = nil
	}
	e.cur = mark{}
	e.redraw()
}

func (e *editor) undo() {
	if len(e.marks) == 0 || e.drawing {
		return
	}
	n := len(e.marks)
	e.redo = append(e.redo, e.marks[n-1])
	e.marks = e.marks[:n-1]
	e.redraw()
}

func (e *editor) redo1() {
	if len(e.redo) == 0 || e.drawing {
		return
	}
	n := len(e.redo)
	e.marks = append(e.marks, e.redo[n-1])
	e.redo = e.redo[:n-1]
	e.redraw()
}
