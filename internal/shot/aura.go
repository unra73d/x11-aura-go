package shot

import (
	"image"
	"time"

	"github.com/unra73d/x11-aura-go/internal/light"
)

// aura is the light around the window that a click would take.
type aura struct {
	ring light.Ring
	r    image.Rectangle // of the window
	born time.Time
}

const (
	reach  = 60 // how far the light goes
	inside = 24 // and how far into the window
	bloom  = 700 * time.Millisecond
	frame  = 50 * time.Millisecond // as the glow at the edge of the screen
)

// newAura lights a window. Where the window ends with the screen, all of the light goes inside.
func newAura(r, screen image.Rectangle, colors light.Palette) *aura {
	a := &aura{r: r, born: time.Now(), ring: light.Ring{Size: r.Size(), Out: reach, Colors: colors}}
	for i, edge := range [4]bool{r.Min.Y <= screen.Min.Y, r.Max.X >= screen.Max.X, r.Max.Y >= screen.Max.Y, r.Min.X <= screen.Min.X} {
		a.ring.In[i] = inside
		if edge {
			a.ring.In[i] = reach
		}
	}
	return a
}

// step moves the light. It flares up at first, like a sound, and then lives on.
func (a *aura) step(age time.Duration) {
	level := 1.
	if age < bloom {
		t := 1 - float64(age)/float64(bloom)
		level += 1.2 * t * t
	}
	a.ring.Set(float64(a.r.Min.X+a.r.Min.Y)+age.Seconds(), level, .8)
}

// strips are the parts of the screen that the light reaches. The first one has room for the label.
func (a *aura) strips() [4]image.Rectangle {
	o, in := a.r.Inset(-reach), a.ring.In
	i := image.Rectangle{Min: a.r.Min.Add(image.Pt(in[3], in[0])), Max: a.r.Max.Sub(image.Pt(in[1], in[2]))}
	if i.Dx() < 0 {
		i.Min.X = (a.r.Min.X + a.r.Max.X) / 2
		i.Max.X = i.Min.X
	}
	if i.Dy() < 0 {
		i.Min.Y = (a.r.Min.Y + a.r.Max.Y) / 2
		i.Max.Y = i.Min.Y
	}
	return [4]image.Rectangle{
		image.Rect(o.Min.X, o.Min.Y, o.Max.X, i.Min.Y), image.Rect(o.Min.X, i.Max.Y, o.Max.X, o.Max.Y),
		image.Rect(o.Min.X, i.Min.Y, i.Min.X, i.Max.Y), image.Rect(i.Max.X, i.Min.Y, o.Max.X, i.Max.Y),
	}
}
