package run

import (
	"errors"
	"image"
	"math"

	"github.com/jezek/xgb/render"
	"github.com/jezek/xgb/shape"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// server is the part that owns the pictures made for the swarm.
type server struct {
	x      *ui.X
	format render.Pictformat
	masks  [33]render.Picture
	pics   map[render.Picture]bool
}

func newServer(x *ui.X) *server {
	if err := errors.Join(ui.Extension(x.Conn, "RENDER"), ui.Extension(x.Conn, "SHAPE")); err != nil {
		return nil
	}
	render.QueryVersion(x.Conn, 0, 11).Reply()
	formats, err := render.QueryPictFormats(x.Conn).Reply()
	if err != nil {
		return nil
	}
	var format render.Pictformat
	for _, f := range formats.Formats {
		if d := f.Direct; f.Depth == 32 && d.AlphaMask == 255 && d.AlphaShift == 24 &&
			d.RedMask == 255 && d.RedShift == 16 && d.GreenMask == 255 && d.GreenShift == 8 &&
			d.BlueMask == 255 && d.BlueShift == 0 {
			format = f.Id
			break
		}
	}
	if format == 0 {
		return nil
	}
	s := &server{x: x, format: format, pics: map[render.Picture]bool{}}
	for i := range s.masks {
		pic, _ := render.NewPictureId(x.Conn)
		a := uint16(math.Round(float64(i) * 65535 / 32))
		render.CreateSolidFill(x.Conn, pic, render.Color{Alpha: a})
		s.masks[i] = pic
		s.pics[pic] = true
	}
	return s
}

func (s *server) close() {
	if s == nil {
		return
	}
	for pic := range s.pics {
		render.FreePicture(s.x.Conn, pic)
	}
	clear(s.pics)
	for i := range s.masks {
		s.masks[i] = 0
	}
}

func (s *server) free(pic render.Picture) {
	if pic == 0 || !s.pics[pic] {
		return
	}
	delete(s.pics, pic)
	render.FreePicture(s.x.Conn, pic)
}

func (s *server) mask(alpha float64) render.Picture {
	lvl := int(math.Round(max(0, min(1, alpha)) * 32))
	return s.masks[max(0, min(32, lvl))]
}

type sprite struct {
	pic  render.Picture
	w, h int
}

func (s *server) sprite(img *image.RGBA) sprite {
	if img == nil {
		return sprite{}
	}
	w, h := img.Rect.Dx(), img.Rect.Dy()
	if w <= 0 || h <= 0 {
		return sprite{}
	}
	c := s.x.Conn
	pix, _ := xproto.NewPixmapId(c)
	xproto.CreatePixmap(c, 32, pix, xproto.Drawable(s.x.Root), uint16(w), uint16(h))
	gc, _ := xproto.NewGcontextId(c)
	xproto.CreateGC(c, gc, xproto.Drawable(pix), 0, nil)
	s.x.Put(xproto.Window(pix), gc, img)
	xproto.FreeGC(c, gc)
	pic, _ := render.NewPictureId(c)
	render.CreatePicture(c, pic, xproto.Drawable(pix), s.format, 0, nil)
	filter := "bilinear"
	render.SetPictureFilter(c, pic, uint16(len(filter)), filter, nil)
	xproto.FreePixmap(c, pix)
	s.pics[pic] = true
	return sprite{pic: pic, w: w, h: h}
}

func (s *server) drop(sp sprite) {
	s.free(sp.pic)
}

// layer is one of the windows of the swarm, with its buffer.
type layer struct {
	srv    *server
	win    xproto.Window
	gc     xproto.Gcontext
	pix    xproto.Pixmap
	pic    render.Picture
	place  image.Rectangle // local to the screen of the swarm
	whole  bool
	mapped bool
	last   []image.Rectangle
	cur    []image.Rectangle
}

func (s *server) layer(screen, place image.Rectangle, whole bool) *layer {
	c := s.x.Conn
	win, gc := s.x.Window("aura-run-swarm", true, 0)
	shape.Rectangles(c, shape.SoSet, shape.SkInput, xproto.ClipOrderingUnsorted, win, 0, 0, nil)
	xproto.ChangeGC(c, gc, xproto.GcGraphicsExposures, []uint32{0})
	s.x.Move(win, place.Add(screen.Min))
	l := &layer{srv: s, win: win, gc: gc, place: place, whole: whole}
	w, h := place.Dx(), place.Dy()
	l.pix, _ = xproto.NewPixmapId(c)
	xproto.CreatePixmap(c, 32, l.pix, xproto.Drawable(s.x.Root), uint16(w), uint16(h))
	l.pic, _ = render.NewPictureId(c)
	render.CreatePicture(c, l.pic, xproto.Drawable(l.pix), s.format, 0, nil)
	s.pics[l.pic] = true
	render.FillRectangles(c, render.PictOpSrc, l.pic, render.Color{},
		[]xproto.Rectangle{{Width: uint16(w), Height: uint16(h)}})
	return l
}

func localRect(r image.Rectangle, min image.Point) xproto.Rectangle {
	p := r.Min.Sub(min)
	return xproto.Rectangle{X: int16(p.X), Y: int16(p.Y), Width: uint16(r.Dx()), Height: uint16(r.Dy())}
}

func (l *layer) begin() {
	if l == nil || l.win == 0 {
		return
	}
	c := l.srv.x.Conn
	if l.whole {
		render.FillRectangles(c, render.PictOpSrc, l.pic, render.Color{},
			[]xproto.Rectangle{{Width: uint16(l.place.Dx()), Height: uint16(l.place.Dy())}})
	} else if len(l.last) > 0 {
		rects := make([]xproto.Rectangle, 0, len(l.last))
		for _, r := range l.last {
			r = r.Intersect(l.place)
			if !r.Empty() {
				rects = append(rects, localRect(r, l.place.Min))
			}
		}
		if len(rects) > 0 {
			render.FillRectangles(c, render.PictOpSrc, l.pic, render.Color{}, rects)
		}
	}
	l.cur = l.cur[:0]
}

func (l *layer) mark(r image.Rectangle) {
	if l == nil || l.whole {
		return
	}
	r = r.Intersect(l.place)
	if !r.Empty() {
		l.cur = append(l.cur, r)
	}
}

func (l *layer) put(s sprite, x, y, alpha float64) {
	if l == nil || l.win == 0 || s.pic == 0 || s.w <= 0 || s.h <= 0 {
		return
	}
	left := int(math.Round(x)) - s.w/2
	top := int(math.Round(y)) - s.h/2
	box := image.Rect(left, top, left+s.w, top+s.h)
	r := box.Intersect(l.place)
	if r.Empty() {
		return
	}
	dst := r.Min.Sub(l.place.Min)
	off := r.Min.Sub(box.Min)
	render.Composite(l.srv.x.Conn, render.PictOpOver, s.pic, l.srv.mask(alpha), l.pic,
		int16(off.X), int16(off.Y), 0, 0,
		int16(dst.X), int16(dst.Y), uint16(r.Dx()), uint16(r.Dy()))
	l.mark(r)
}

func (l *layer) light(s sprite, m render.Transform, box image.Rectangle, alpha float64) {
	if l == nil || l.win == 0 || s.pic == 0 || s.w <= 0 || s.h <= 0 {
		return
	}
	r := box.Intersect(l.place)
	if r.Empty() {
		return
	}
	tr := m
	tr.Matrix13 = render.Fixed(int64(m.Matrix13) + int64(m.Matrix11)*int64(r.Min.X) + int64(m.Matrix12)*int64(r.Min.Y))
	tr.Matrix23 = render.Fixed(int64(m.Matrix23) + int64(m.Matrix21)*int64(r.Min.X) + int64(m.Matrix22)*int64(r.Min.Y))
	render.SetPictureTransform(l.srv.x.Conn, s.pic, tr)
	dst := r.Min.Sub(l.place.Min)
	render.Composite(l.srv.x.Conn, render.PictOpAdd, s.pic, l.srv.mask(alpha), l.pic,
		0, 0, 0, 0, int16(dst.X), int16(dst.Y), uint16(r.Dx()), uint16(r.Dy()))
	l.mark(r)
}

func (l *layer) end() {
	if l == nil || l.win == 0 {
		return
	}
	c := l.srv.x.Conn
	if l.whole {
		if !l.mapped {
			l.srv.x.Raise(l.win)
			l.mapped = true
		}
		xproto.CopyArea(c, xproto.Drawable(l.pix), xproto.Drawable(l.win), l.gc,
			0, 0, 0, 0, uint16(l.place.Dx()), uint16(l.place.Dy()))
		return
	}
	if len(l.cur) == 0 {
		if l.mapped {
			xproto.UnmapWindow(c, l.win)
			l.mapped = false
		}
		return
	}
	if !l.mapped {
		l.srv.x.Raise(l.win)
		l.mapped = true
	}
	all := make([]image.Rectangle, 0, len(l.last)+len(l.cur))
	all = append(all, l.last...)
	all = append(all, l.cur...)
	for _, r := range all {
		r = r.Intersect(l.place)
		if r.Empty() {
			continue
		}
		p := r.Min.Sub(l.place.Min)
		xproto.CopyArea(c, xproto.Drawable(l.pix), xproto.Drawable(l.win), l.gc,
			int16(p.X), int16(p.Y), int16(p.X), int16(p.Y), uint16(r.Dx()), uint16(r.Dy()))
	}
	l.last = append(l.last[:0], l.cur...)
}

func (l *layer) close() {
	if l == nil || l.win == 0 {
		return
	}
	c := l.srv.x.Conn
	xproto.DestroyWindow(c, l.win)
	xproto.FreeGC(c, l.gc)
	l.srv.free(l.pic)
	if l.pix != 0 {
		xproto.FreePixmap(c, l.pix)
	}
	l.win, l.gc, l.pix, l.pic = 0, 0, 0, 0
	l.mapped = false
}
