package ui

import "image"

// TipKind is the look of a tooltip.
type TipKind uint8

const (
	DragTip  TipKind = iota // beside the pointer while dragging
	HoverTip                // beside an icon while the pointer rests on it
)

const (
	dragTipHeight  = 28
	dragTipPad     = 12
	dragTipRadius  = 8
	hoverTipPx     = 14
	hoverTipPad    = 8
	hoverTipRadius = 6
)

// Tooltip makes the picture of a tooltip that says label, at most maxW wide.
func (p *Paint) Tooltip(label string, kind TipKind, maxW int) *image.RGBA {
	if kind == DragTip {
		label = p.Thin.Clip(label, smallPx, maxW)
		img := image.NewRGBA(image.Rect(0, 0, p.Thin.Width(label, smallPx)+2*dragTipPad, dragTipHeight))
		RoundRect(img, img.Rect, dragTipRadius, p.Accent)
		RoundRect(img, img.Rect.Inset(1), dragTipRadius-1, p.Background)
		p.Thin.Left(img, label, dragTipPad, dragTipHeight/2, smallPx, p.Text)
		return img
	}
	label = p.Bold.Clip(label, hoverTipPx, maxW)
	w := p.Bold.Width(label, hoverTipPx) + 2*hoverTipPad
	h := hoverTipPx + 2*hoverTipPad
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	RoundRect(img, img.Rect, hoverTipRadius, Fade(p.Background, surfaceNotice))
	p.Bold.Center(img, label, w/2, h/2, hoverTipPx, w, p.Text)
	return img
}
