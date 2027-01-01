package wm

import (
	"image"
	"image/color"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/frame"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

func (w *wm) titleColor(c *client) color.NRGBA {
	if c == w.active {
		return frame.Title(w.cfg.Theme)
	}
	return solid(w.cfg.Theme)
}

func solid(t conf.Theme) color.NRGBA { return frame.Mix(t.Background, t.Background, 0) }

// drawSign draws the picture of a button, 10 pixels wide.
func drawSign(img *image.RGBA, b button, r image.Rectangle, c color.NRGBA, small, muted bool) {
	o := image.Pt((r.Min.X+r.Max.X)/2-5, (r.Min.Y+r.Max.Y)/2-5)
	bar := func(x0, y0, x1, y1 int) { ui.RoundRect(img, image.Rect(x0, y0, x1, y1).Add(o), 0, c) }
	box := func(x0, y0, x1, y1 int) {
		bar(x0, y0, x1, y0+1)
		bar(x0, y1-1, x1, y1)
		bar(x0, y0+1, x0+1, y1-1)
		bar(x1-1, y0+1, x1, y1-1)
	}
	switch b {
	case soundButton:
		bar(0, 3, 2, 7)
		for i := range 4 {
			bar(2+i, 3-i, 3+i, 7+i)
		}
		bar(7, 3, 8, 4)
		bar(8, 4, 9, 6)
		bar(7, 6, 8, 7)
	case microphoneButton:
		box(3, 0, 7, 6)
		bar(2, 3, 3, 7)
		bar(7, 3, 8, 7)
		bar(2, 7, 8, 8)
		bar(4, 8, 6, 9)
		bar(3, 9, 7, 10)
	case menuButton:
		bar(0, 1, 10, 2)
		bar(0, 4, 10, 5)
		bar(0, 7, 10, 8)
	case minimizeButton:
		bar(0, 8, 10, 9)
	case maximizeButton:
		if !small {
			box(0, 0, 10, 10)
			break
		}
		box(0, 3, 7, 10)
		bar(3, 0, 10, 1)
		bar(9, 1, 10, 7)
		bar(3, 1, 4, 3)
		bar(7, 6, 9, 7)
	case closeButton:
		for y := range 10 {
			for x := range 10 {
				// How far the middle of the pixel is from the nearest diagonal.
				d := min(abs(x-y), abs(x+y-9))
				if cov := 1 - float64(d)*.75; cov > 0 {
					ui.Blend(img, o.X+x, o.Y+y, c, cov)
				}
			}
		}
	}
	if muted {
		for y := range 10 {
			for x := range 10 {
				if cov := 1 - float64(abs(x+y-9))*.65; cov > 0 {
					ui.Blend(img, o.X+x, o.Y+y, c, cov)
				}
			}
		}
	}
}
