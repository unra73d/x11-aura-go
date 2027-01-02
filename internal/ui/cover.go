package ui

import (
	"image"

	"github.com/jezek/xgb/xproto"
)

// Uncovered subtracts the viewable opaque windows from area and returns the parts that stay uncovered.
// A window is opaque only when its depth is 24 and its _NET_WM_WINDOW_OPACITY is absent or full.
func (x *X) Uncovered(area image.Rectangle) []image.Rectangle {
	if area.Empty() {
		return nil
	}
	remaining := []image.Rectangle{area}
	for _, id := range x.Prop32(x.Root, "_NET_CLIENT_LIST_STACKING") {
		w := xproto.Window(id)
		if a, err := xproto.GetWindowAttributes(x.Conn, w).Reply(); err != nil || a.MapState != xproto.MapStateViewable {
			continue
		}
		g, err := xproto.GetGeometry(x.Conn, xproto.Drawable(w)).Reply()
		if err != nil || g.Depth != 24 {
			continue
		}
		if op := x.Prop32(w, "_NET_WM_WINDOW_OPACITY"); len(op) > 0 && op[0] != 0xffffffff {
			continue
		}
		at, err := xproto.TranslateCoordinates(x.Conn, w, x.Root, 0, 0).Reply()
		if err != nil {
			continue
		}
		win := image.Rect(int(at.DstX), int(at.DstY), int(at.DstX)+int(g.Width), int(at.DstY)+int(g.Height))
		if ext := x.Prop32(w, "_NET_FRAME_EXTENTS"); len(ext) >= 4 {
			win.Min.X -= int(ext[0])
			win.Min.Y -= int(ext[2])
			win.Max.X += int(ext[1])
			win.Max.Y += int(ext[3])
		}
		remaining = subtract(remaining, win)
		if len(remaining) == 0 {
			return nil
		}
	}
	return remaining
}

// subtract removes hole from every rectangle and returns the non-empty parts that remain.
func subtract(list []image.Rectangle, hole image.Rectangle) []image.Rectangle {
	var out []image.Rectangle
	for _, r := range list {
		i := r.Intersect(hole)
		if i.Empty() {
			out = append(out, r)
			continue
		}
		if i.Min.Y > r.Min.Y {
			out = append(out, image.Rect(r.Min.X, r.Min.Y, r.Max.X, i.Min.Y))
		}
		if i.Max.Y < r.Max.Y {
			out = append(out, image.Rect(r.Min.X, i.Max.Y, r.Max.X, r.Max.Y))
		}
		if i.Min.X > r.Min.X {
			out = append(out, image.Rect(r.Min.X, i.Min.Y, i.Min.X, i.Max.Y))
		}
		if i.Max.X < r.Max.X {
			out = append(out, image.Rect(i.Max.X, i.Min.Y, r.Max.X, i.Max.Y))
		}
	}
	return out
}
