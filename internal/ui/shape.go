package ui

import (
	"image"

	"github.com/jezek/xgb/shape"
	"github.com/jezek/xgb/xproto"
)

// ContentShape sets the input region of a window to the content rectangle at the shadow padding.
// The padded shadow area stays outside the input region, so clicks there go through.
func ContentShape(x *X, win xproto.Window, src *image.RGBA) {
	if src == nil || src.Rect.Empty() {
		shape.Rectangles(x.Conn, shape.SoSet, shape.SkInput, xproto.ClipOrderingUnsorted, win, 0, 0, nil)
		return
	}
	r := xproto.Rectangle{
		X: ShadowPad, Y: ShadowPad,
		Width: uint16(src.Rect.Dx()), Height: uint16(src.Rect.Dy()),
	}
	shape.Rectangles(x.Conn, shape.SoSet, shape.SkInput, xproto.ClipOrderingUnsorted, win, 0, 0, []xproto.Rectangle{r})
}
