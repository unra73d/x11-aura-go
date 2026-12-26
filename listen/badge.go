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

// aura remembers how loud the voice was. The past is farther from the middle.
type aura struct {
	past  [waves]float64
	now   float64
	turn  float64           // where the light is that goes around
	alive float64           // grows at the start
	ring  [turns][3]float64 // the colours around the sign
	reach [turns]float64    // how far the light goes there; the edge is torn like a flame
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

// flames are the tongues of the light: how many there are around the sign, how high, and how they turn.
var flames = [...]struct{ count, high, speed float64 }{{3, .34, .5}, {7, .42, -.8}, {13, .36, 1.3}, {29, .2, -2.1}}

// tear computes the reach in each direction.
func (a *aura) tear() {
	t := a.time()
	wild := .55 + .45*min(1, 1.5*a.now) // the voice makes it wilder
	for i := range a.reach {
		at := 2 * math.Pi * float64(i) / turns
		// Without this bend the tongues would all have the same width.
		at += .22*math.Sin(2*at+.7*t) + .13*math.Sin(5*at-1.1*t)
		v := 0.
		for k, f := range flames {
			peak := 1 - math.Abs(math.Sin(at*f.count/2+f.speed*t+float64(k)*1.7))
			v += f.high * peak * peak * (.6 + .4*math.Sin(t*(1.9+float64(k))+at*float64(k+1)))
		}
		a.reach[i] = .3 + wild*(.1+1.5*v)
	}
}

// The length of the longest ray in pixels: in silence, and what the loudest voice adds.
const rayShort, rayMore = 16, 30

// shine is the length of the rays, in pixels. They stay where they are. A voice of the usual loudness already
// gives most of the length, and shouting hardly more.
func (a *aura) shine() {
	light.Beams(a.beams[:], a.time(), 2*math.Pi*55/turns)
	long := (rayShort + rayMore*(1-math.Exp(-3.2*a.now))) * a.alive
	for i, b := range a.beams {
		a.reach[i] = max(1, long*float64(b.Long))
	}
}

// ray is how bright it is at a distance from the sign.
func (a *aura) ray(dir int, out float64) float64 {
	if out < 0 {
		return 0
	}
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
	copy(a.past[1:], a.past[:waves-1])
	a.past[0] = a.now
	a.turn += .16
	a.alive += (1 - a.alive) * .2
}

func (a *aura) draw(img *image.RGBA, l look, t conf.Theme) {
	a.paint(l, t)
	rays := light.Rays(t)
	if rays {
		a.shine()
	} else {
		a.tear()
	}
	sign := ui.Bright(t.Text)
	if l == failed {
		sign = color.NRGBA{R: 0xff, G: 0x3b, B: 0x3b, A: 0xff}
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
		near := math.Exp(-out / 17) // always there, so that the microphone is seen to be on
		ramp[i] = math.Min(1, fade*(.68*near+voice*.8*fade)) * a.alive
	}
	paper := t.Background
	paper.A = 0xf0
	// Farther out the tongues bend, each time to another side.
	var bend [half + 1]int
	for d := range bend {
		if rays { // they are straight
			break
		}
		out := max(0, float64(d)-core)
		bend[d] = int(out / 3.2 * math.Sin(out*.035-a.time()*1.4))
	}
	place := places()
	for y := range auraSize {
		for x := range auraSize {
			at := place[y*auraSize+x]
			d := float64(at.dist)
			p := img.Pix[img.PixOffset(x, y):][:4]
			v, dir := 0., int(at.turn)
			if d < half {
				dir = (dir + bend[int(d)] + turns) % turns
				far := core + (d-core)/a.reach[dir]
				if d < core {
					far = d
				}
				if far < half {
					v = ramp[int(far*fine)] * min(1, (half-d)/24)
				}
				if rays {
					v = a.ray(dir, d-core)
				}
			}
			c := &a.ring[dir%turns]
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
