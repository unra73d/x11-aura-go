package picker

import (
	"fmt"
	"image"
	"log"
	"math"
	"runtime/debug"
	"sync"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"github.com/unra73d/x11-aura-go/internal/wheel"
	"golang.org/x/image/draw"
)

// disc is what a box needs to be a wheel instead of a list.
type disc struct {
	wheel.Dial
	tick     *time.Ticker
	hot      int                    // the sector under the pointer, or -1 after a key
	last     image.Point            // the pointer
	pictures map[string]*image.RGBA // of files; nil while it is being read
	read     chan picture
	reading  chan struct{}
	waiting  int // for so many pictures
	from     image.Point
	stale    bool // the face has to be drawn again
	late     bool // the text has changed since the last search

	// A search runs in the background, so that typing never waits for it.
	typed   time.Time // the last change
	asked   int       // counts the changes, so an answer for an older text is known
	sent    int       // the one that is being searched
	answers chan answer
	bare    *image.RGBA // the face below the text field
}

// Ticks says when the wheel moves on. It is nil for a list.
func (b *Box) Ticks() <-chan time.Time {
	if b.disc == nil {
		return nil
	}
	return b.disc.tick.C
}

func (b *Box) applyWheel() {
	if !b.Wheel {
		b.disc = nil
		return
	}
	d := &disc{tick: time.NewTicker(time.Hour), hot: -1, read: make(chan picture, 64), reading: make(chan struct{}, 2), answers: make(chan answer, 16)}
	d.tick.Stop()
	b.disc = d
}

// pause is how long nothing must be typed before a search.
const pause = 120 * time.Millisecond

type answer struct {
	asked int
	found []*Choice
	icons map[*Choice]*image.RGBA // of the first page
}

type picture struct {
	key string
	img *image.RGBA
}

func (b *Box) showWheel(s image.Rectangle) {
	d := b.disc
	d.late, d.bare = false, nil
	d.asked++
	d.Fit(b.Theme, s, wheel.Full)
	d.pictures, d.waiting, d.hot = map[string]*image.RGBA{}, 0, -1
	size := image.Pt(d.Side, d.Side)
	at := s.Min.Add(s.Size().Sub(size).Div(2))
	b.rect = image.Rectangle{Min: at, Max: at.Add(size)}
	if q, err := xproto.QueryPointer(b.x.Conn, b.x.Root).Reply(); err == nil { // where it already is chooses nothing
		d.from = image.Pt(int(q.RootX), int(q.RootY)).Sub(at)
	}
	d.Open(b.x, b.win)
	d.tick.Reset(wheel.FrameTime)
}

// page has the chosen thing. It returns the number of its first one too.
func (b *Box) page() (p wheel.Page, first int) {
	n := b.at / wheel.PerPage(len(b.found))
	return wheel.PageOf(len(b.found), n), n * wheel.PerPage(len(b.found))
}

func (b *Box) turn(by int) {
	b.catchUp()
	n := wheel.Pages(len(b.found))
	b.at = (b.at/wheel.PerPage(len(b.found)) + by + n) % n * wheel.PerPage(len(b.found))
	b.question = nil
	if b.disc.hot >= 0 { // the pointer is still somewhere in it
		b.aim(b.sectorAt(int16(b.disc.last.X), int16(b.disc.last.Y)))
	}
	b.draw()
}

// aim chooses what is under the pointer.
func (b *Box) aim(sector int) {
	b.disc.hot = sector
	if _, first := b.page(); sector >= 0 && sector < wheel.On {
		b.at, b.question = first+sector, nil
	}
}

// letGo makes the pointer choose nothing until it moves again, because a key has.
func (b *Box) letGo() {
	if d := b.disc; d != nil && d.hot >= 0 {
		d.hot, d.from = -1, d.last
	}
}

// press turns the page at the sign under the pointer.
func (b *Box) press() {
	if b.disc.hot == wheel.On {
		b.turn(1)
	} else {
		b.turn(-1)
	}
}

// drawWheel draws at once, but while many keys come together only now and then, so that it keeps up with them.
func (b *Box) drawWheel() {
	b.disc.stale = true
	b.disc.tick.Reset(wheel.FrameTime)
	if !b.disc.Busy() {
		b.Frame()
	}
}

// catchUp searches, if that has not happened since the last change of the text.
func (b *Box) catchUp() {
	if b.disc != nil && b.disc.late {
		b.update()
	}
}

// iconOf is the picture itself, if it is a picture, as soon as that is read.
func (b *Box) iconOf(c *Choice) *image.RGBA {
	d := b.disc
	if c.Picture != nil {
		img, asked := d.pictures[c.Key]
		if img != nil {
			return img
		}
		if !asked {
			d.pictures[c.Key] = nil
			d.waiting++
			size, read, load := 2*d.Px(wheel.IconSize), d.read, c.Picture
			go func() {
				d.reading <- struct{}{}
				defer func() { <-d.reading }()
				one := picture{key: c.Key}
				guard(c.Key, func() { one.img = load(size) })
				select {
				case read <- one:
				default:
				}
			}()
		}
	}
	return b.icon(c)
}

func (b *Box) drawFace() {
	b.catchUp()
	d := b.disc
	d.Clear()
	img, t, mid := d.Face, b.Theme, d.Mid
	p, first := b.page()
	for _, i := range p.Sectors() {
		turn, wide := p.Sector(i)
		if i == b.focus() {
			d.Mark(turn, wide)
		}
		if i >= wheel.On {
			d.Turner(b.bold, i, turn)
			continue
		}
		one := b.found[first+i]
		icon := b.iconOf(one)
		d.Thing(b.bold, turn, icon, one.Picture != nil && d.pictures[one.Key] != nil, one.Name)
	}

	dim, field := d.Dim(), b.fieldRect()
	d.bare = image.NewRGBA(field)
	draw.Draw(d.bare, field, img, field.Min, draw.Src)
	b.paintField()

	name, hint, note := "", "", dim
	if b.at < len(b.found) {
		name, hint = b.found[b.at].Name, b.found[b.at].Hint
	} else if len(b.field.Text) > 0 {
		hint = "Nothing found"
	}
	if d.hot >= wheel.On {
		name = map[int]string{wheel.On: "Next page", wheel.Back: "Previous page"}[d.hot]
		hint = fmt.Sprintf("%d of %d", b.at/wheel.PerPage(len(b.found))+1, wheel.Pages(len(b.found)))
	}
	switch {
	case b.failure != "":
		hint, note = b.failure, ui.Red
	case b.question != nil:
		name, hint, note = b.question.Confirm, "Enter: yes, Esc: no", t.Accent
	}
	lines := wheel.Label(b.bold, name, d.Px(22), d.Px(250))
	for i, l := range lines {
		b.bold.Center(img, l, mid, mid-d.Px(58)-d.Px(27)*(len(lines)-1-i), d.Px(22), d.Px(262), t.Text)
	}
	for i, l := range b.thin.Wrap(hint, d.Px(16), d.Px(240), 2) {
		b.thin.Center(img, l, mid, mid+d.Px(54)+d.Px(22)*i, d.Px(16), d.Px(250), note)
	}
}

func (b *Box) fieldRect() image.Rectangle {
	d := b.disc
	return image.Rect(d.Mid-d.Px(154), d.Mid-d.Px(26), d.Mid+d.Px(154), d.Mid+d.Px(26))
}

func (b *Box) paintField() {
	d, t, r := b.disc, b.Theme, b.fieldRect()
	ui.RoundRect(d.Face, r, float64(r.Dy())/2, ui.Fade(t.Highlight, t.Highlight.A/2))
	inside := image.Rect(r.Min.X+d.Px(20), r.Min.Y, r.Max.X-d.Px(20), r.Max.Y)
	if len(b.field.Text) == 0 {
		b.thin.Left(d.Face, b.thin.Clip(b.Hint, d.Px(18), inside.Dx()-8), inside.Min.X+7, d.Mid, d.Px(18), d.Dim())
	}
	b.field.Draw(d.Face, b.thin, inside, d.Px(22), t.Text, t.Accent)
}

// drawField shows what was typed at once. The rest of the wheel follows after the search.
func (b *Box) drawField() {
	d := b.disc
	if d.bare == nil || b.question != nil || b.failure != "" {
		b.question, b.failure = nil, ""
		d.stale = true
		if d.bare == nil {
			return
		}
	}
	r := b.fieldRect()
	draw.Draw(d.Face, r, d.bare, r.Min, draw.Src)
	b.paintField()
	part := image.NewRGBA(image.Rectangle{Max: r.Size()})
	draw.Draw(part, part.Rect, d.Face, r.Min, draw.Src)
	b.x.PutAt(b.win, b.gc, part, r.Min)
}

// typedNow is for a change of the text.
func (b *Box) typedNow() {
	b.letGo()
	d := b.disc
	d.late, d.typed = true, time.Now()
	d.asked++
}

// guard logs a panic in f: these run beside the main loop, where it would end the whole desktop.
func guard(what string, f func()) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("%s: %v\n%s", what, r, debug.Stack())
		}
	}()
	f()
}

// firstIcons reads the icons of the first page all at once. A drawing takes some hundredths of a second.
func firstIcons(found []*Choice, size int) map[*Choice]*image.RGBA {
	found = found[:min(len(found), wheel.On)]
	images := make([]*image.RGBA, len(found))
	var wg sync.WaitGroup
	for i, c := range found {
		if c.Icon != nil {
			wg.Go(func() { guard(c.Name, func() { images[i] = c.Icon(size) }) })
		}
	}
	wg.Wait()
	icons := map[*Choice]*image.RGBA{}
	for i, img := range images {
		if img != nil {
			icons[found[i]] = img
		}
	}
	return icons
}

// lookUp searches in the background, when the typing has paused. It reports whether the wheel has to wait.
func (b *Box) lookUp() bool {
	d := b.disc
	for more := true; more; {
		select {
		case a := <-d.answers:
			if a.asked == d.asked && d.late {
				d.late, d.stale = false, true
				b.found, b.icons, b.at, b.top, b.question = a.found, a.icons, 0, 0, nil
			}
		default:
			more = false
		}
	}
	if d.late && d.sent != d.asked && time.Since(d.typed) >= pause {
		d.sent = d.asked
		asked, answers, size := d.asked, d.answers, d.Px(wheel.IconSize)
		text, other, search := b.field.String(), b.other.String(), b.Search
		go func() {
			a := answer{asked: asked} // empty if the search fails, but it comes
			guard("search", func() {
				a.found = search(text, other)
				a.icons = firstIcons(a.found, size)
			})
			answers <- a
		}()
	}
	return d.late
}

// focus is the one sector that is chosen: a sign for another page under the pointer, or a thing.
func (b *Box) focus() int {
	if b.disc.hot >= wheel.On {
		return b.disc.hot
	}
	_, first := b.page()
	return b.at - first
}

// Frame draws the next moment.
func (b *Box) Frame() {
	d := b.disc
	if !b.open || d == nil {
		return
	}
	for more := true; more; {
		select {
		case one := <-d.read:
			d.waiting = max(0, d.waiting-1)
			if one.img != nil {
				d.pictures[one.key] = one.img
				d.stale = true
			}
		default:
			more = false
		}
	}
	if b.lookUp() {
		return
	}
	all := d.stale
	if d.stale {
		d.stale = false
		b.drawFace()
	}
	p, _ := b.page()
	turn, _ := p.Sector(b.focus())
	if !d.Show(b.x, b.win, b.gc, turn, b.at < len(b.found), all) && d.waiting == 0 {
		d.tick.Stop()
	}
}

// sectorAt finds the sector at a point of the window, or -1.
func (b *Box) sectorAt(x, y int16) int {
	d := b.disc
	dx, dy := float64(int(x)-d.Mid), float64(int(y)-d.Mid)
	if far := math.Hypot(dx, dy); far < d.Inner || far > d.Radius {
		return -1
	}
	p, _ := b.page()
	return p.At(dx, dy)
}

func (b *Box) pointWheel(x, y int16) {
	d := b.disc
	if at := image.Pt(int(x), int(y)).Sub(d.from); d.from != (image.Point{}) && at.X*at.X+at.Y*at.Y < 64 {
		return
	}
	d.from = image.Point{}
	d.last = image.Pt(int(x), int(y))
	if hot := b.sectorAt(x, y); hot != d.hot {
		b.aim(hot)
		b.draw()
	}
}

func (b *Box) clickWheel(e xproto.ButtonPressEvent) {
	i := b.sectorAt(e.EventX, e.EventY)
	_, first := b.page()
	switch {
	case e.Detail == 4:
		b.turn(-1)
	case e.Detail == 5:
		b.turn(1)
	case e.Detail != 1:
	case i >= wheel.On:
		b.disc.hot, b.disc.last = i, image.Pt(int(e.EventX), int(e.EventY))
		b.press()
	case i >= 0:
		b.at = first + i
		b.choose()
	case math.Hypot(float64(int(e.EventX)-b.disc.Mid), float64(int(e.EventY)-b.disc.Mid)) > b.disc.Radius:
		b.Close()
	}
}
