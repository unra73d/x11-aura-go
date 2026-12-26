package notify

import (
	"image"
	"image/color"
	"math"
	"time"

	"github.com/jezek/xgb/shape"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// aura is the light around a card. It is also its clock: it bursts when the card comes, and fades
// while the time runs out. The pointer on the card stops the time and brings the light back.
type aura struct {
	win   xproto.Window
	gc    xproto.Gcontext
	born  time.Time
	size  image.Point // of the card
	dist  []uint8     // the distance of every pixel from the edge of the card, as a place in the ramp
	img   *image.RGBA
	color color.NRGBA
	power float64
}

const (
	reach   = 44 // how far the light goes
	inner   = 20 // and how far under the card
	fine    = 2  // steps of the ramp in a pixel
	ramp    = (reach + inner) * fine
	bloom   = 700 * time.Millisecond
	breathe = 12 * time.Second // a critical card does not move forever
)

func (b *board) auras() bool { return b.canGlow && b.cfg.Aura != "none" && b.x.Composited() }

// light gives the card an aura, or takes it away if they are turned off.
func (b *board) light(c *card, on bool) {
	if !on {
		b.douse(c)
		return
	}
	if c.aura == nil {
		a := &aura{born: time.Now()}
		a.win, a.gc = b.x.Window("aura-notify", true, 0)
		b.x.SetType(a.win, "NOTIFICATION")
		// Clicks go through.
		shape.Rectangles(b.x.Conn, shape.SoSet, shape.SkInput, xproto.ClipOrderingUnsorted, a.win, 0, 0, nil)
		c.aura = a
	}
	switch {
	case c.critical:
		c.aura.color = color.NRGBA{R: 0xff, G: 0x3b, B: 0x3b, A: 0xff}
	case b.cfg.Aura == "accent":
		c.aura.color = ui.Bright(b.cfg.Accent)
	default:
		c.aura.color = iconColor(c.icon, b.cfg.Text)
	}
}

func (b *board) douse(c *card) {
	if c.aura != nil {
		xproto.FreeGC(b.x.Conn, c.aura.gc)
		xproto.DestroyWindow(b.x.Conn, c.aura.win)
		c.aura = nil
	}
}

// fit puts the aura around a card at r and below all the cards, of which lowest is the first.
func (b *board) fit(c *card, r image.Rectangle, lowest xproto.Window) {
	a := c.aura
	if a.size != r.Size() {
		a.size = r.Size()
		a.dist = distances(a.size)
		a.img = image.NewRGBA(image.Rect(0, 0, a.size.X+2*reach, a.size.Y+2*reach))
	}
	b.x.Move(a.win, r.Inset(-reach))
	xproto.ConfigureWindow(b.x.Conn, a.win, xproto.ConfigWindowSibling|xproto.ConfigWindowStackMode,
		[]uint32{uint32(lowest), xproto.StackModeBelow})
	xproto.MapWindow(b.x.Conn, a.win)
}

// distances measures how far each pixel is from the edge of a card with round corners.
func distances(card image.Point) []uint8 {
	const rad = 12
	w, h := card.X+2*reach, card.Y+2*reach
	d := make([]uint8, w*h)
	for y := range h {
		dy := math.Abs(float64(y)+.5-float64(h)/2) - float64(card.Y)/2 + rad
		for x := range w {
			dx := math.Abs(float64(x)+.5-float64(w)/2) - float64(card.X)/2 + rad
			out := math.Hypot(math.Max(dx, 0), math.Max(dy, 0)) + math.Min(math.Max(dx, dy), 0) - rad
			d[y*w+x] = uint8(math.Max(0, math.Min(ramp, (out+inner)*fine)))
		}
	}
	return d
}

// paint draws the light. spread is how much of its reach it uses.
func (b *board) paint(a *aura, power, spread float64) {
	var steps [ramp + 1][4]uint8
	for i := range steps {
		out := float64(i)/fine - inner
		t := 1 - out/(reach*math.Max(spread, .01))
		if out < 0 {
			t = 1 + out/inner
		}
		v := math.Min(1, math.Pow(math.Max(t, 0), 2.2)*power*.75)
		steps[i] = [4]uint8{uint8(float64(a.color.R)*v + .5), uint8(float64(a.color.G)*v + .5), uint8(float64(a.color.B)*v + .5), uint8(255*v + .5)}
	}
	for i, d := range a.dist {
		copy(a.img.Pix[i*4:i*4+4], steps[d][:])
	}
	b.x.Put(a.win, a.gc, a.img)
}

// strength is how bright the aura of a card should be now, and whether it moves by itself.
func (c *card) strength(now time.Time) (power float64, moves bool) {
	switch {
	case c.critical:
		if age := now.Sub(c.aura.born); age < breathe {
			return .75 + .25*math.Cos(age.Seconds()*math.Pi), true
		}
		return 1, false
	case c.inside:
		return 1, false
	case c.end.IsZero():
		return .7, false
	}
	return math.Max(0, math.Min(1, float64(c.end.Sub(now))/float64(max(c.total, 1)))), true
}

// glow draws the auras and sets the timer for the next time. When nothing changes, nothing wakes up.
func (b *board) glow() {
	b.pulse.Stop()
	now, next := time.Now(), time.Duration(0)
	soon := func(d time.Duration) {
		if next == 0 || d < next {
			next = d
		}
	}
	for _, c := range b.cards {
		a := c.aura
		if a == nil {
			continue
		}
		want, moves := c.strength(now)
		spread := .55 + .45*want
		if age := now.Sub(a.born); age < bloom {
			t := float64(age) / float64(bloom)
			spread *= 1 - math.Pow(1-t, 3)
			a.power = want * (1 + .6*(1-t))
			soon(33 * time.Millisecond)
		} else {
			if math.Abs(want-a.power) > .03 { // the light follows without jumps
				a.power += (want - a.power) * .3
				soon(33 * time.Millisecond)
			} else {
				a.power = want
			}
			if moves && c.critical {
				soon(66 * time.Millisecond)
			} else if moves {
				soon(150 * time.Millisecond)
			}
		}
		b.paint(a, a.power, spread)
	}
	if next > 0 {
		b.pulse.Reset(next)
	}
}

// iconColor finds the colour that there is most of in an icon. Icons without colours give plain light.
func iconColor(icon *image.RGBA, plain color.NRGBA) color.NRGBA {
	var bins [12]struct{ r, g, b, n float64 }
	all := 0.
	for i := 0; i+3 < len(icon.Pix); i += 4 {
		r, g, b, alpha := float64(icon.Pix[i]), float64(icon.Pix[i+1]), float64(icon.Pix[i+2]), float64(icon.Pix[i+3])
		all += alpha / 255
		high, low := max(r, g, b), min(r, g, b)
		if high-low < 24 {
			continue
		}
		var hue float64
		switch high {
		case r:
			hue = math.Mod((g-b)/(high-low)+6, 6)
		case g:
			hue = (b-r)/(high-low) + 2
		default:
			hue = (r-g)/(high-low) + 4
		}
		n := (high - low) / 255
		bin := &bins[int(hue*2)%12]
		bin.r, bin.g, bin.b, bin.n = bin.r+r*n, bin.g+g*n, bin.b+b*n, bin.n+n
	}
	best := bins[0]
	for _, bin := range bins {
		if bin.n > best.n {
			best = bin
		}
	}
	if best.n < all*.03 || best.n == 0 {
		plain.A = 255
		return plain
	}
	return ui.Bright(color.NRGBA{R: uint8(best.r / best.n), G: uint8(best.g / best.n), B: uint8(best.b / best.n), A: 255})
}

func (b *board) edge() (margin, between int) {
	if b.auras() {
		return 28, 22 // room for the light
	}
	return pad, gap
}
