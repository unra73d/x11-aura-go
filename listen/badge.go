package main

import (
	"image"
	"image/color"
	"math"
	"sync"
	"time"

	"github.com/jezek/xgb/shape"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

type look int

const (
	hidden    look = iota
	listening      // the voice goes out in waves
	thinking       // the microphone is off, text is on its way: a light goes around
	failed         // red, crossed out
)

const (
	auraSize  = 264
	core      = 24 // the radius of the sign in the middle
	waveSpeed = 4  // pixels in a frame
	frameTime = 33 * time.Millisecond
	waves     = (auraSize/2-core)/waveSpeed + 2
)

// Badge is a microphone with an aura above all windows. Clicks go through it.
type Badge struct {
	x     *ui.X
	w     xproto.Window
	gc    xproto.Gcontext
	theme conf.Theme

	mu   sync.Mutex
	look look
	loud float64
	wake chan struct{}
}

func newBadge() (*Badge, error) {
	x, err := ui.Open() // its own connection, since it draws while the other one types
	if err != nil {
		return nil, err
	}
	b := &Badge{x: x, wake: make(chan struct{}, 1)}
	if b.theme, err = conf.LoadTheme(); err != nil {
		b.theme = conf.DefaultTheme()
	}
	b.w, b.gc = x.Window("aura-listen", true, 0)
	x.SetType(b.w, "NOTIFICATION")
	if ui.Extension(x.Conn, "SHAPE") == nil {
		shape.Rectangles(x.Conn, shape.SoSet, shape.SkInput, xproto.ClipOrderingUnsorted, b.w, 0, 0, nil)
	}
	go func() {
		for range x.Events() {
		}
	}()
	go b.run()
	return b, nil
}

func (b *Badge) hide() { b.show(hidden, 0) }

// show changes the look. loud is how loud the voice is, from 0 to 1.
func (b *Badge) show(l look, loud float64) {
	b.mu.Lock()
	b.look, b.loud = l, max(0, min(1, loud))
	b.mu.Unlock()
	select {
	case b.wake <- struct{}{}:
	default:
	}
}

// run draws while there is something to see. Otherwise it sleeps.
func (b *Badge) run() {
	img := image.NewRGBA(image.Rect(0, 0, auraSize, auraSize))
	for range b.wake {
		var a aura
		for frame := 0; ; frame++ {
			b.mu.Lock()
			l, loud := b.look, b.loud
			b.mu.Unlock()
			if l == hidden {
				break
			}
			a.step(l, loud)
			a.draw(img, l, b.theme)
			if frame == 0 {
				s := b.x.Screens()[0]
				at := image.Pt((s.Min.X+s.Max.X-auraSize)/2, s.Max.Y-auraSize+20)
				b.x.Move(b.w, image.Rectangle{Min: at, Max: at.Add(image.Pt(auraSize, auraSize))})
				b.x.Raise(b.w)
			}
			b.x.Put(b.w, b.gc, img)
			b.x.Sync()
			time.Sleep(frameTime)
		}
		xproto.UnmapWindow(b.x.Conn, b.w)
		b.x.Sync()
	}
}

// aura remembers how loud the voice was. The past is farther from the middle.
type aura struct {
	past  [waves]float64
	now   float64
	turn  float64 // where the light is that goes around
	alive float64 // grows at the start
}

func (a *aura) step(l look, loud float64) {
	if l != listening {
		loud = 0
	}
	pull := .25 // it fades slower than it rises
	if loud > a.now {
		pull = .6
	}
	a.now += (loud - a.now) * pull
	copy(a.past[1:], a.past[:waves-1])
	a.past[0] = a.now
	a.turn += .16
	a.alive += (1 - a.alive) * .2
}

func (a *aura) draw(img *image.RGBA, l look, t conf.Theme) {
	light := ui.Bright(t.Accent)
	switch l {
	case thinking:
		light = ui.Bright(t.Text)
	case failed:
		light = color.NRGBA{R: 0xff, G: 0x3b, B: 0x3b, A: 0xff}
	}
	const half, fine = auraSize / 2, 2
	var ramp [half*fine + 1]float64
	for i := range ramp {
		out := float64(i)/fine - core
		if out < 0 {
			continue
		}
		at := out / waveSpeed
		n := min(int(at), waves-2)
		voice := a.past[n] + (a.past[n+1]-a.past[n])*(at-float64(n))
		fade := math.Max(0, 1-out/(half-core))
		near := math.Exp(-out / 9) // always there, so that the microphone is seen to be on
		ramp[i] = math.Min(1, fade*(.55*near+voice*.8*fade)) * a.alive
	}
	paper := t.Background
	paper.A = 0xf0
	for y := range auraSize {
		for x := range auraSize {
			dx, dy := float64(x)+.5-half, float64(y)+.5-half
			d := math.Hypot(dx, dy)
			v := 0.
			if d < half {
				v = ramp[int(d*fine)]
				if l == thinking && v > 0 {
					c := .5 + .5*math.Cos(math.Atan2(dy, dx)-a.turn)
					v = math.Min(1, v*(.25+2.4*c*c*c))
				}
			}
			p := img.Pix[img.PixOffset(x, y):][:4]
			p[0], p[1], p[2], p[3] = uint8(float64(light.R)*v+.5), uint8(float64(light.G)*v+.5), uint8(float64(light.B)*v+.5), uint8(255*v+.5)
			if in := core + .5 - d; in > 0 {
				ui.Blend(img, x, y, light, math.Min(in, 1))
				if in := in - 1.6; in > 0 {
					ui.Blend(img, x, y, paper, math.Min(in, 1))
				}
				if m := microphone(dx, dy, l == failed); m > 0 {
					ui.Blend(img, x, y, light, m)
				}
			}
		}
	}
}

// microphone tells how much of a pixel the sign covers.
func microphone(x, y float64, crossed bool) float64 {
	cover := func(d float64) float64 { return max(0, min(1, .5-d)) }
	m := cover(math.Hypot(x, y-max(-9, min(-1, y))) - 5)
	if y > -1 { // the holder is a half circle below
		m = max(m, cover(math.Abs(math.Hypot(x, y+1)-9)-1.2))
	}
	m = max(m, cover(max(math.Abs(x)-1.2, math.Abs(y-10.5)-2.5)), cover(max(math.Abs(x)-5, math.Abs(y-13.5)-1.2)))
	if crossed {
		m = max(m, cover(max(math.Abs(x-y)/math.Sqrt2-1.5, math.Hypot(x, y)-17)))
	}
	return m
}
