package notify

import (
	"image"
	"image/color"
	"math"
	"time"

	"github.com/jezek/xgb/shape"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/light"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// aura is the light around a card. It is also its clock: it flares up when the card comes, and fades while
// the time runs out. The pointer on the card stops the time and brings the light back.
type aura struct {
	win   xproto.Window
	gc    xproto.Gcontext
	born  time.Time
	ring  light.Ring
	img   *image.RGBA
	power float64
}

const (
	reach   = 56 // how far the light goes
	bloom   = 900 * time.Millisecond
	frame   = 50 * time.Millisecond // as the glow at the edge of the screen
	corner  = 12                    // of a card
	under   = 20                    // the light goes on below the card, which lets some of it through
	breathe = 12 * time.Second      // a card that stays does not move forever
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
		c.aura.ring.Colors = light.Shades(color.NRGBA{R: 0xff, G: 0x3b, B: 0x20, A: 0xff})
	case b.cfg.Aura == "accent":
		c.aura.ring.Colors = light.Shades(ui.Bright(b.cfg.Accent))
	case b.cfg.Aura == "icon":
		c.aura.ring.Colors = light.Shades(ui.IconColor(c.icon, b.cfg.Text))
	default:
		c.aura.ring.Colors = light.Spectrum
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
	if a.ring.Size != r.Size() {
		a.ring.Size, a.ring.Round, a.ring.Out = r.Size(), corner, reach
		a.ring.In = [4]int{under, under, under, under}
		a.img = image.NewRGBA(image.Rect(0, 0, r.Dx()+2*reach, r.Dy()+2*reach))
	}
	b.x.Move(a.win, r.Inset(-reach))
	xproto.ConfigureWindow(b.x.Conn, a.win, xproto.ConfigWindowSibling|xproto.ConfigWindowStackMode,
		[]uint32{uint32(lowest), xproto.StackModeBelow})
	xproto.MapWindow(b.x.Conn, a.win)
}

// paint draws the light at an age of the aura.
func (b *board) paint(a *aura, age time.Duration, power float64) {
	seed := float64(a.win % 1000) // or all cards would look the same
	a.ring.Set(seed+age.Seconds(), power, .8)
	clear(a.img.Pix)
	a.ring.Draw(a.img, image.Pt(reach, reach))
	b.x.Put(a.win, a.gc, a.img)
}

// strength is how bright the aura of a card should be now, and whether it moves by itself.
func (c *card) strength(now time.Time) (power float64, moves bool) {
	switch {
	case c.inside:
		return 1, true
	case c.critical || c.end.IsZero():
		return 1, now.Sub(c.aura.born) < breathe
	}
	left := math.Max(0, math.Min(1, float64(c.end.Sub(now))/float64(max(c.total, 1))))
	return math.Sqrt(left), true // it stays bright for a while, and goes out at the end
}

// glow draws the auras and sets the timer for the next time. When nothing moves, nothing wakes up.
func (b *board) glow() {
	b.pulse.Stop()
	now, moving := time.Now(), false
	for _, c := range b.cards {
		a := c.aura
		if a == nil {
			continue
		}
		want, moves := c.strength(now)
		age := now.Sub(a.born)
		if age < bloom { // like a sound: it is there at once, and swings out
			t := 1 - float64(age)/float64(bloom)
			a.power, moves = want*(1+1.2*t*t), true
		} else {
			a.power += (want - a.power) * .3 // the light follows without jumps
			moves = moves || math.Abs(want-a.power) > .02
		}
		b.paint(a, age, a.power)
		moving = moving || moves
	}
	if moving {
		b.pulse.Reset(frame)
	}
}

func (b *board) edge() (margin, between int) {
	if b.auras() {
		return 30, 26 // room for the light
	}
	return pad, gap
}
