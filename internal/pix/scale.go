package pix

import (
	"image"

	"golang.org/x/image/draw"
)

// Scale draws src into the place at, as draw.ApproxBiLinear does. With over, dst stays visible behind it.
func Scale(dst *image.RGBA, at image.Rectangle, src image.Image, sr image.Rectangle, over bool) {
	img, ok := src.(*image.RGBA)
	switch {
	case ok && over && at.Size() == sr.Size() && sr.In(img.Rect):
		Draw(dst, at, img, sr.Min)
	case ok && fast && at.Size() != sr.Size() && sr.In(img.Rect) && min(sr.Dx(), sr.Dy()) > 1:
		if !at.Intersect(dst.Rect).Empty() {
			stretch(dst, at, img.SubImage(sr).(*image.RGBA), over && !img.Opaque())
		}
	default:
		draw.ApproxBiLinear.Scale(dst, at, src, sr, op(over), nil)
	}
}

// Smooth is like Scale, but slower and finer, as draw.CatmullRom.
func Smooth(dst *image.RGBA, at image.Rectangle, src image.Image, sr image.Rectangle, over bool) {
	switch src.(type) {
	case *image.RGBA, *image.NRGBA, *image.YCbCr:
		if fast && sr.In(src.Bounds()) {
			if !sr.Empty() && !at.Intersect(dst.Rect).Empty() {
				o, ok := src.(interface{ Opaque() bool })
				smooth(dst, at, src, sr, over && !(ok && o.Opaque()))
			}
			return
		}
	}
	draw.CatmullRom.Scale(dst, at, src, sr, op(over), nil)
}

func op(over bool) draw.Op {
	if over {
		return draw.Over
	}
	return draw.Src
}
