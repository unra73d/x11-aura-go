package main

import (
	"math"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/shape"
	"github.com/jezek/xgb/xproto"
)

const badgeSize = 72

type look int

const (
	listening look = iota // red: the microphone is on
	thinking              // amber: the microphone is off, text is on its way
	failed                // grey, crossed out
)

// Badge is a round microphone sign above all windows. Clicks go through it.
type Badge struct {
	c     *xgb.Conn
	w     xproto.Window
	gc    xproto.Gcontext
	shown bool
}

func newBadge(c *xgb.Conn) (*Badge, error) {
	s := xproto.Setup(c).DefaultScreen(c)
	var visual xproto.Visualid
	for _, d := range s.AllowedDepths {
		if d.Depth == 32 && len(d.Visuals) > 0 {
			visual = d.Visuals[0].VisualId
		}
	}
	b := &Badge{c: c}
	var err error
	if b.w, err = xproto.NewWindowId(c); err != nil {
		return nil, err
	}
	cm, err := xproto.NewColormapId(c)
	if err != nil {
		return nil, err
	}
	xproto.CreateColormap(c, xproto.ColormapAllocNone, cm, s.Root, visual)
	x := (int(s.WidthInPixels) - badgeSize) / 2
	y := int(s.HeightInPixels) - badgeSize - 48
	if err := xproto.CreateWindowChecked(c, 32, b.w, s.Root, int16(x), int16(y), badgeSize, badgeSize, 0,
		xproto.WindowClassInputOutput, visual,
		xproto.CwBackPixel|xproto.CwBorderPixel|xproto.CwOverrideRedirect|xproto.CwColormap,
		[]uint32{0, 0, 1, uint32(cm)}).Check(); err != nil {
		return nil, err
	}
	name := "dictate"
	xproto.ChangeProperty(c, xproto.PropModeReplace, b.w, xproto.AtomWmName, xproto.AtomString, 8, uint32(len(name)), []byte(name))
	if shape.Init(c) == nil {
		shape.Rectangles(c, shape.SoSet, shape.SkInput, xproto.ClipOrderingUnsorted, b.w, 0, 0, nil)
	}
	if b.gc, err = xproto.NewGcontextId(c); err != nil {
		return nil, err
	}
	return b, xproto.CreateGCChecked(c, b.gc, xproto.Drawable(b.w), 0, nil).Check()
}

func (b *Badge) hide() {
	if b.shown {
		xproto.UnmapWindow(b.c, b.w)
		b.shown = false
	}
}

// show draws the sign. The ring follows the loudness, from 0 to 1.
func (b *Badge) show(l look, loud float64) {
	xproto.ConfigureWindow(b.c, b.w, xproto.ConfigWindowStackMode, []uint32{xproto.StackModeAbove})
	if !b.shown {
		xproto.MapWindow(b.c, b.w)
		b.shown = true
	}
	xproto.PutImage(b.c, xproto.ImageFormatZPixmap, xproto.Drawable(b.w), b.gc, badgeSize, badgeSize, 0, 0, 0, 32, drawBadge(l, loud))
}

// drawBadge returns premultiplied BGRA pixels.
func drawBadge(l look, loud float64) []byte {
	col := [3]float64{214, 48, 49}
	switch l {
	case thinking:
		col = [3]float64{225, 140, 20}
	case failed:
		col = [3]float64{95, 95, 95}
	}
	pix := make([]byte, 0, badgeSize*badgeSize*4)
	cover := func(d float64) float64 { return max(0, min(1, 0.5-d)) }
	capsule := func(x, y, y0, y1, r float64) float64 { return math.Hypot(x, y-max(y0, min(y1, y))) - r }
	for py := range badgeSize {
		for px := range badgeSize {
			x, y := float64(px)+0.5-badgeSize/2, float64(py)+0.5-badgeSize/2
			d := math.Hypot(x, y)
			ring := 0.45 * cover(d-(25+10*max(0, min(1, loud))))
			disc := cover(d - 24)
			mic := cover(capsule(x, y, -9, -1, 5))
			if y > -1 { // the holder is a half circle below the capsule
				mic = max(mic, cover(math.Abs(math.Hypot(x, y+1)-9)-1.2))
			}
			mic = max(mic, cover(max(math.Abs(x)-1.2, math.Abs(y-10.5)-2.5)))
			mic = max(mic, cover(max(math.Abs(x)-5, math.Abs(y-13.5)-1.2)))
			if l == failed {
				mic = max(mic, cover(max(math.Abs(x-y)/math.Sqrt2-1.5, d-17)))
			}
			a := max(ring, disc)
			for _, c := range []float64{col[2], col[1], col[0]} {
				pix = append(pix, byte(a*c*(1-mic)+255*mic*disc))
			}
			pix = append(pix, byte(255*a))
		}
	}
	return pix
}
