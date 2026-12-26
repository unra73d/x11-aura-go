package auth

import (
	"image"
	"math"
	"time"

	"github.com/jezek/xgb/shape"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/light"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// The light around the dialog, in a window of its own below it. It moves as long as the dialog asks.
const (
	reach  = 72
	corner = 14
	under  = 16 // it starts a little below the dialog, so that no gap shows at the corners
	bloom  = 900 * time.Millisecond
	frame  = 50 * time.Millisecond
)

type aura struct {
	win  xproto.Window
	gc   xproto.Gcontext
	ring light.Ring
	img  *image.RGBA
	born time.Time
}

func (d *dialog) addAura() {
	if !d.x.Composited() || ui.Extension(d.x.Conn, "SHAPE") != nil { // it would be a black frame, or take the clicks
		return
	}
	a := &aura{born: time.Now(), img: image.NewRGBA(image.Rectangle{Max: d.size.Add(image.Pt(2*reach, 2*reach))})}
	a.ring = light.Ring{Size: d.size, Round: corner, Out: reach, In: [4]int{under, under, under, under},
		Colors: light.Of(d.paint.Theme), Rays: light.Rays(d.paint.Theme)}
	a.win, a.gc = d.x.Window("aura-auth-light", true, 0)
	d.x.SetType(a.win, "NOTIFICATION")
	// Clicks go through.
	shape.Rectangles(d.x.Conn, shape.SoSet, shape.SkInput, xproto.ClipOrderingUnsorted, a.win, 0, 0, nil)
	d.aura = a
}

// shine draws the next moment of the light.
func (d *dialog) shine() {
	a := d.aura
	if a == nil || d.over {
		return
	}
	age, power := time.Since(a.born), 1.0
	if age < bloom { // it flares up when the dialog comes
		t := 1 - float64(age)/float64(bloom)
		power += 1.2 * t * t
	}
	a.ring.Set(age.Seconds()+math.Pi, power, .9)
	clear(a.img.Pix)
	a.ring.Draw(a.img, image.Pt(reach, reach))
	d.x.Put(a.win, a.gc, a.img)
}
