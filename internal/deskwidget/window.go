package deskwidget

import (
	"image"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// win is the X window of one placed widget on the desktop.
type win struct {
	x      *ui.X
	id     xproto.Window
	gc     xproto.Gcontext
	at     image.Rectangle // the content area in the root window
	mapped bool
}

func newWin(x *ui.X) *win {
	id, gc := x.Window("aura-deskwidget", true, xproto.EventMaskExposure|xproto.EventMaskButtonPress|
		xproto.EventMaskButtonRelease|xproto.EventMaskPointerMotion)
	if id == 0 {
		if gc != 0 {
			xproto.FreeGC(x.Conn, gc)
			gc = 0
		}
		return &win{x: x}
	}
	x.SetType(id, "DESKTOP")
	return &win{x: x, id: id, gc: gc}
}

func (w *win) destroy() {
	if w == nil {
		return
	}
	if w.id != 0 {
		xproto.DestroyWindow(w.x.Conn, w.id)
	}
	if w.gc != 0 {
		xproto.FreeGC(w.x.Conn, w.gc)
	}
	w.id, w.gc, w.mapped = 0, 0, false
}

// setContent moves and sizes the window around this content rectangle, leaving room for its shadow.
func (w *win) setContent(r image.Rectangle) {
	if w == nil || w.id == 0 {
		return
	}
	w.at = r
	w.x.Move(w.id, r.Inset(-ui.ShadowPad))
}

// put shows the padded picture in the window and shapes its input to the content picture.
func (w *win) put(padded, content *image.RGBA) {
	if w == nil || w.id == 0 {
		return
	}
	w.x.Put(w.id, w.gc, padded)
	ui.ContentShape(w.x, w.id, content)
}

func (w *win) mapWindow() {
	if w == nil || w.id == 0 || w.mapped {
		return
	}
	xproto.MapWindow(w.x.Conn, w.id)
	w.mapped = true
}

func (w *win) unmap() {
	if w == nil || w.id == 0 || !w.mapped {
		return
	}
	xproto.UnmapWindow(w.x.Conn, w.id)
	w.mapped = false
}

// restack puts our widget windows just above other desktop windows and below all ordinary windows,
// earlier ones higher. It runs again and again, so a window that is in its place must not move: one that
// goes under the wallpaper for a moment blinks.
func restack(x *ui.X, wins []*win) {
	var ids []xproto.Window
	ours := map[xproto.Window]bool{}
	for _, w := range wins {
		if w != nil && w.id != 0 && w.mapped {
			ids = append(ids, w.id)
			ours[w.id] = true
		}
	}
	if len(ids) == 0 {
		return
	}
	var ref xproto.Window
	if tree, err := xproto.QueryTree(x.Conn, x.Root).Reply(); err == nil {
		for _, c := range tree.Children { // from the bottom up
			if !ours[c] && x.HasAtom(c, "_NET_WM_WINDOW_TYPE", "_NET_WM_WINDOW_TYPE_DESKTOP") {
				ref = c
			}
		}
	}
	if ref == 0 {
		for _, id := range ids {
			xproto.ConfigureWindow(x.Conn, id, xproto.ConfigWindowStackMode, []uint32{xproto.StackModeBelow})
		}
		return
	}
	// A request for the place that a window has already changes nothing.
	for i := len(ids) - 1; i >= 0; i-- {
		xproto.ConfigureWindow(x.Conn, ids[i], xproto.ConfigWindowSibling|xproto.ConfigWindowStackMode,
			[]uint32{uint32(ref), xproto.StackModeAbove})
		ref = ids[i]
	}
}
