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
	"github.com/unra73d/x11-aura-go/internal/light"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

type look int

const (
	hidden    look = iota
	listening      // the light grows with the voice
	thinking       // the microphone is off, text is on its way: a light goes around
	failed         // red, crossed out
)

const (
	auraSize  = 264
	core      = 24 // the radius of the sign in the middle
	frameTime = 33 * time.Millisecond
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
		if t, err := conf.LoadTheme(); err == nil { // it may have changed
			b.theme = t
		}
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

// aura is the light around the sign.
type aura struct {
	now   float64           // how loud the voice is, smoothly
	turn  float64           // where the light is that goes around
	alive float64           // grows at the start
	ring  [turns][3]float64 // the colours around the sign
	reach [turns]float64    // how far the light goes there
	beams [turns]light.Beam // for the aura that is made of rays
}

const turns = 1024

// places tells for each pixel its direction and how far it is from the middle.
var places = sync.OnceValue(func() *[auraSize * auraSize]struct{ turn, dist float32 } {
	var p [auraSize * auraSize]struct{ turn, dist float32 }
	for i := range p {
		dx, dy := float64(i%auraSize)+.5-auraSize/2, float64(i/auraSize)+.5-auraSize/2
		p[i].turn = float32(math.Mod(math.Atan2(dy, dx)/(2*math.Pi)+1, 1) * turns)
		p[i].dist = float32(math.Hypot(dx, dy))
	}
	return &p
})

// The size of the cloud in pixels: in silence, and what the loudest voice adds.
const cloudSmall, cloudMore = 9, 11

// voice is what the loudness adds, from 0 to 1. A voice of the usual loudness already gives most of it, and
// shouting hardly more.
func (a *aura) voice() float64 { return 1 - math.Exp(-3.2*a.now) }

// drift is the size of the cloud in each direction: soft lumps that move slowly, each at its own pace.
func (a *aura) drift() {
	t := a.time()
	size := (cloudSmall + cloudMore*a.voice()) * a.alive
	for i := range a.reach {
		at := 2 * math.Pi * float64(i) / turns
		lumps := .4*math.Sin(2*at+.5*t) + .35*math.Sin(3*at-.7*t+1) + .25*math.Sin(5*at+.9*t+2)
		a.reach[i] = max(1, size*(1+.28*lumps))
	}
}

// cloud is how bright it is at a distance from the sign.
func (a *aura) cloud(dir int, out float64) float64 {
	far := out / a.reach[dir]
	return .85 * math.Exp(-far*far/2) * a.alive
}

// The length of the longest ray in pixels: in silence, and what the loudest voice adds.
const rayShort, rayMore = 16, 30

// shine is the length of the rays, in pixels. They stay where they are.
func (a *aura) shine() {
	light.Beams(a.beams[:], a.time(), 2*math.Pi*55/turns)
	long := (rayShort + rayMore*a.voice()) * a.alive
	for i, b := range a.beams {
		a.reach[i] = max(1, long*float64(b.Long))
	}
}

// ray is how bright it is at a distance from the sign.
func (a *aura) ray(dir int, out float64) float64 {
	left := max(0, 1-out/a.reach[dir])
	return min(1, math.Pow(left, 1.6)*(.02+1.15*float64(a.beams[dir].Bright))+.35*light.Horizon(out)*a.alive)
}

func (a *aura) time() float64 { return a.turn / .16 * frameTime.Seconds() }

// paint computes the colours: seven spots that drift around the sign, and flare up each for itself.
func (a *aura) paint(l look, theme conf.Theme) {
	colors := light.Of(theme)
	if l == failed {
		colors = light.Shades(color.NRGBA{R: 0xff, G: 0x3b, B: 0x20, A: 0xff})
	}
	t := a.time()
	clear(a.ring[:])
	const gap = float64(turns) / light.Bands
	for b, c := range colors {
		f := float64(b)
		wave := (.5 + .5*math.Sin(t*(1.7+.31*math.Mod(f*1.618, 3))+f*2.4)) * (.5 + .5*math.Sin(t*(2.9-.27*math.Mod(f*2.236, 4))+f*4.1))
		v := min(1, .3+.9*wave+.5*a.now)
		at := (f + .35*math.Sin(t/(2+f/3)+f*3)) * gap
		if l == thinking { // they run around, one after another
			at, v = (f+.35*t)*gap, .25+.75*math.Pow(.5+.5*math.Cos(2*math.Pi*f/light.Bands-a.turn*.6), 2)
		}
		width := (.45 + .3*v) * gap
		for i := range a.ring {
			d := math.Mod(float64(i)-at, turns)
			if d < -turns/2 {
				d += turns
			} else if d > turns/2 {
				d -= turns
			}
			w := v * math.Exp(-d*d/(2*width*width))
			for k := range c {
				a.ring[i][k] += w * c[k]
			}
		}
	}
	for i := range a.ring {
		for k, v := range a.ring[i] {
			a.ring[i][k] = min(1, v)
		}
	}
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
	a.turn += .16
	a.alive += (1 - a.alive) * .2
}

func (a *aura) draw(img *image.RGBA, l look, t conf.Theme) {
	a.paint(l, t)
	rays := light.Rays(t)
	if rays {
		a.shine()
	} else {
		a.drift()
	}
	sign := ui.Bright(t.Text)
	if l == failed {
		sign = color.NRGBA{R: 0xff, G: 0x3b, B: 0x3b, A: 0xff}
	}
	const half = auraSize / 2
	paper := t.Background
	paper.A = 0xf0
	place := places()
	for y := range auraSize {
		for x := range auraSize {
			at := place[y*auraSize+x]
			d := float64(at.dist)
			p := img.Pix[img.PixOffset(x, y):][:4]
			v, dir := 0., int(at.turn)%turns
			if out := max(0, d-core); rays {
				v = a.ray(dir, out)
			} else if d < half {
				v = a.cloud(dir, out) * min(1, (half-d)/24)
			}
			c := &a.ring[dir]
			p[0], p[1], p[2] = uint8(255*c[0]*v+.5), uint8(255*c[1]*v+.5), uint8(255*c[2]*v+.5)
			p[3] = max(p[0], p[1], p[2])
			dx, dy := float64(x)+.5-half, float64(y)+.5-half
			if in := core + .5 - d; in > 0 {
				ui.Blend(img, x, y, sign, math.Min(in, 1))
				if in := in - 1.6; in > 0 {
					ui.Blend(img, x, y, paper, math.Min(in, 1))
				}
				if m := microphone(dx, dy, l == failed); m > 0 {
					ui.Blend(img, x, y, sign, m)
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
