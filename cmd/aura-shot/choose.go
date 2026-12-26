package main

import (
	"fmt"
	"image"
	"image/color"
	"slices"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"golang.org/x/image/draw"
)

// choose shows the darkened picture and lets the user drag over a part of it.
// A click takes the window under the pointer, Enter everything.
func choose(x *ui.X, shot *image.RGBA) (image.Rectangle, error) {
	theme, err := conf.LoadTheme()
	if err != nil {
		theme = conf.DefaultTheme()
	}
	wins := windows(x)
	win, gc := x.Window("aura-shot", true, xproto.EventMaskExposure|xproto.EventMaskButtonPress|xproto.EventMaskButtonRelease|
		xproto.EventMaskPointerMotion|xproto.EventMaskKeyPress)
	x.Move(win, shot.Rect)

	dark := image.NewRGBA(shot.Rect)
	copy(dark.Pix, shot.Pix)
	ui.RoundRect(dark, dark.Rect, 0, color.NRGBA{A: 0x78})
	fonts := ui.OpenFonts(theme.Font, true)

	// The first picture is there before the window, so nothing flickers.
	pix, _ := xproto.NewPixmapId(x.Conn)
	xproto.CreatePixmap(x.Conn, 32, pix, xproto.Drawable(win), uint16(shot.Rect.Dx()), uint16(shot.Rect.Dy()))
	x.Put(xproto.Window(pix), gc, dark)
	xproto.ChangeWindowAttributes(x.Conn, win, xproto.CwBackPixmap, []uint32{uint32(pix)})
	x.Raise(win)
	font, _ := xproto.NewFontId(x.Conn)
	xproto.OpenFont(x.Conn, font, 6, "cursor")
	cross, _ := xproto.NewCursorId(x.Conn)
	xproto.CreateGlyphCursor(x.Conn, cross, font, font, 34, 35, 0, 0, 0, 65535, 65535, 65535)
	g, err := xproto.GrabPointer(x.Conn, false, win, xproto.EventMaskButtonPress|xproto.EventMaskButtonRelease|xproto.EventMaskPointerMotion,
		xproto.GrabModeAsync, xproto.GrabModeAsync, 0, cross, 0).Reply()
	k, err2 := xproto.GrabKeyboard(x.Conn, false, win, 0, xproto.GrabModeAsync, xproto.GrabModeAsync).Reply()
	if err != nil || err2 != nil || g.Status != xproto.GrabStatusSuccess || k.Status != xproto.GrabStatusSuccess {
		return image.Rectangle{}, fmt.Errorf("another program holds the pointer or the keyboard")
	}
	defer func() {
		xproto.UngrabKeyboard(x.Conn, 0)
		xproto.UngrabPointer(x.Conn, 0)
		xproto.DestroyWindow(x.Conn, win)
		xproto.FreePixmap(x.Conn, pix)
		x.Sync()
	}()

	under := func(p image.Point) image.Rectangle {
		for _, r := range wins {
			if p.In(r) {
				return r.Intersect(shot.Rect)
			}
		}
		return shot.Rect
	}
	var from image.Point
	down := false
	var old image.Rectangle
	show := func(r image.Rectangle) {
		if r == old {
			return
		}
		// Only what has changed is drawn: the old area and the new one, with the label.
		part := old.Union(r).Inset(-32).Intersect(shot.Rect)
		img := image.NewRGBA(part)
		draw.Draw(img, part, dark, part.Min, draw.Src)
		ui.RoundRect(img, r.Inset(-2), 0, theme.Accent)
		draw.Draw(img, r, shot, r.Min, draw.Src)
		if r.Dx() > 60 {
			label := fmt.Sprintf("%d × %d", r.Dx(), r.Dy())
			y := r.Min.Y - 14
			if y < 10 {
				y = r.Min.Y + 16
			}
			w := fonts.Width(label, 13)
			ui.RoundRect(img, image.Rect(r.Min.X, y-11, r.Min.X+w+14, y+11), 5, color.NRGBA{A: 0xc0})
			fonts.Left(img, label, r.Min.X+7, y, 13, color.White)
		}
		x.PutAt(win, gc, img, part.Min.Sub(shot.Rect.Min))
		x.Sync()
		old = r
	}
	area := func(p image.Point) image.Rectangle {
		if d := p.Sub(from); down && (d.X*d.X+d.Y*d.Y > 25) {
			r := image.Rectangle{Min: from, Max: p}.Canon()
			r.Max = r.Max.Add(image.Pt(1, 1))
			return r.Intersect(shot.Rect)
		}
		return under(p)
	}
	for {
		ev, xerr := x.WaitForEvent()
		if ev == nil && xerr == nil {
			return image.Rectangle{}, fmt.Errorf("lost the X connection")
		}
		switch e := ev.(type) {
		case xproto.MotionNotifyEvent:
			// Skip to the newest place of the pointer.
			for {
				next, _ := x.PollForEvent()
				if next == nil {
					break
				}
				m, ok := next.(xproto.MotionNotifyEvent)
				if !ok {
					ev = next
					break
				}
				e = m
			}
			show(area(image.Pt(int(e.RootX), int(e.RootY))))
			if b, ok := ev.(xproto.ButtonReleaseEvent); ok && b.Detail == 1 && down {
				return area(image.Pt(int(b.RootX), int(b.RootY))), nil
			}
			if b, ok := ev.(xproto.ButtonPressEvent); ok && b.Detail == 1 {
				from, down = image.Pt(int(b.RootX), int(b.RootY)), true
			}
		case xproto.ButtonPressEvent:
			if e.Detail == 3 {
				return image.Rectangle{}, errStopped
			}
			if e.Detail == 1 {
				from, down = image.Pt(int(e.RootX), int(e.RootY)), true
			}
		case xproto.ButtonReleaseEvent:
			if e.Detail == 1 && down {
				return area(image.Pt(int(e.RootX), int(e.RootY))), nil
			}
		case xproto.KeyPressEvent:
			switch x.Key(e).Sym {
			case ui.KeyEscape:
				return image.Rectangle{}, errStopped
			case ui.KeyReturn:
				return shot.Rect, nil
			}
		}
	}
}

// windows lists the areas of the visible windows, the top one first.
func windows(x *ui.X) (list []image.Rectangle) {
	for _, v := range slices.Backward(x.Prop32(x.Root, "_NET_CLIENT_LIST_STACKING")) {
		w := xproto.Window(v)
		a, err := xproto.GetWindowAttributes(x.Conn, w).Reply()
		if err != nil || a.MapState != xproto.MapStateViewable {
			continue
		}
		list = append(list, frame(x, w))
	}
	return list
}
