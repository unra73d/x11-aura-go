package shot

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"slices"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/light"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"golang.org/x/image/draw"
)

// choose shows the darkened picture and lets the user drag over a part of it.
// A click takes the window under the pointer, Enter everything.
func choose(x *ui.X, events <-chan xgb.Event, shot *image.RGBA) (image.Rectangle, error) {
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
	if !x.TakeInput(win, cross) {
		return image.Rectangle{}, errors.New("another program holds the pointer or the keyboard")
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
	put := func(img *image.RGBA) { x.PutAt(win, gc, img, img.Rect.Min.Sub(shot.Rect.Min)) }
	piece := func(r image.Rectangle) *image.RGBA {
		img := image.NewRGBA(r.Intersect(shot.Rect))
		draw.Draw(img, img.Rect, dark, img.Rect.Min, draw.Src)
		return img
	}
	label := func(img *image.RGBA, r image.Rectangle) {
		if r.Dx() <= 60 {
			return
		}
		text := fmt.Sprintf("%d × %d", r.Dx(), r.Dy())
		y := r.Min.Y - 14
		if y < 10 {
			y = r.Min.Y + 16
		}
		w := fonts.Width(text, 13)
		ui.RoundRect(img, image.Rect(r.Min.X, y-11, r.Min.X+w+14, y+11), 5, color.NRGBA{A: 0xc0})
		fonts.Left(img, text, r.Min.X+7, y, 13, color.White)
	}
	var from image.Point
	down := false

	// The screen stays dark until something is dragged. Before that only the light around a window shows what
	// a click would take.
	colors, rays := light.Of(theme), light.Rays(theme)
	var light *aura
	beat := time.NewTimer(time.Hour)
	beat.Stop()
	glow := func() {
		light.step(time.Since(light.born))
		for i, s := range light.strips() {
			img := piece(s)
			if img.Rect.Empty() {
				continue
			}
			light.ring.Draw(img, light.r.Min)
			if i == 0 {
				label(img, light.r)
			}
			put(img)
		}
		x.Sync()
		beat.Reset(frame)
	}
	hover := func(p image.Point) {
		r := under(p)
		if light != nil && light.r == r {
			return
		}
		if light != nil {
			for _, s := range light.strips() {
				if img := piece(s); !img.Rect.Empty() {
					put(img)
				}
			}
		}
		light = newAura(r, shot.Rect, colors)
		light.ring.Rays = rays
		glow()
	}
	var old image.Rectangle
	drag := func(r image.Rectangle) {
		if light != nil {
			old = light.r.Inset(-reach)
			light = nil
			beat.Stop()
		}
		if r == old {
			return
		}
		// Only what has changed is drawn: the old area and the new one, with the label.
		img := piece(old.Union(r).Inset(-32))
		ui.RoundRect(img, r.Inset(-2), 0, theme.Accent)
		draw.Draw(img, r, shot, r.Min, draw.Src)
		label(img, r)
		put(img)
		x.Sync()
		old = r
	}
	dragged := func(p image.Point) bool {
		d := p.Sub(from)
		return down && d.X*d.X+d.Y*d.Y > 25
	}
	area := func(p image.Point) image.Rectangle {
		if dragged(p) {
			r := image.Rectangle{Min: from, Max: p}.Canon()
			r.Max = r.Max.Add(image.Pt(1, 1))
			return r.Intersect(shot.Rect)
		}
		return under(p)
	}
	late := time.After(patience) // the screen must not stay like this when nobody chooses
	var next xgb.Event           // read already
	for {
		ev, ok := next, true
		if next = nil; ev == nil {
			select {
			case ev, ok = <-events:
			case <-beat.C:
				if light != nil {
					glow()
				}
				continue
			case <-late:
				return image.Rectangle{}, errStopped
			}
		}
		if !ok {
			return image.Rectangle{}, errors.New("lost the X connection")
		}
		switch e := ev.(type) {
		case xproto.MotionNotifyEvent:
			e, next = newest(e, events)
			if p := image.Pt(int(e.RootX), int(e.RootY)); dragged(p) {
				drag(area(p))
			} else {
				hover(p)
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

// newest skips to the last place of the pointer. It also returns the event after that, if there is one.
func newest(e xproto.MotionNotifyEvent, events <-chan xgb.Event) (xproto.MotionNotifyEvent, xgb.Event) {
	for {
		select {
		case ev, ok := <-events:
			m, moved := ev.(xproto.MotionNotifyEvent)
			if !ok || !moved {
				return e, ev
			}
			e = m
		default:
			return e, nil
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
		list = append(list, windowArea(x, w))
	}
	return list
}
