package ui

import (
	"image"

	"github.com/unra73d/x11-aura-go/internal/pix"
)

// ShadowPad is the room that the soft shadow takes on every side of a picture.
const ShadowPad = 14

// Shadow returns src padded by ShadowPad with a soft shadow under its contents, and where the content starts in it.
func Shadow(src *image.RGBA) (*image.RGBA, image.Point) {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	if w <= 0 || h <= 0 {
		return image.NewRGBA(image.Rect(0, 0, 2*ShadowPad, 2*ShadowPad)), image.Pt(ShadowPad, ShadowPad)
	}
	W, H := w+2*ShadowPad, h+2*ShadowPad
	mask := make([]float32, W*H)
	for y := range h {
		for x := range w {
			mask[(ShadowPad+y)*W+ShadowPad+x] = float32(src.Pix[src.PixOffset(src.Rect.Min.X+x, src.Rect.Min.Y+y)+3]) / 255
		}
	}
	blur := pix.BlurAlpha(mask, W, H, 4)
	dst := image.NewRGBA(image.Rect(0, 0, W, H))
	for y := 2; y < H; y++ {
		for x := range W {
			a := min(blur[(y-2)*W+x], .55)
			dst.Pix[dst.PixOffset(x, y)+3] = uint8(a*255 + .5)
		}
	}
	pix.Draw(dst, image.Rect(ShadowPad, ShadowPad, ShadowPad+w, ShadowPad+h), src, src.Rect.Min)
	for i := 0; i+4 <= len(dst.Pix); i += 4 {
		if dst.Pix[i+3] == 0 {
			dst.Pix[i], dst.Pix[i+1], dst.Pix[i+2] = 0, 0, 0
		}
	}
	return dst, image.Pt(ShadowPad, ShadowPad)
}
