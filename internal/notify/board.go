package notify

import (
	"image"
	"image/color"
	"runtime/debug"
	"slices"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/randr"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/part"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const (
	cardW    = 360
	pad      = 12
	gap      = 10
	iconSize = 40
	titlePx  = 15
	bodyPx   = 13
	bodyRow  = 18
	bodyMax  = 6
	buttonH  = 28
)

// card is a note on the screen.
type card struct {
	*note
	win     xproto.Window
	gc      xproto.Gcontext
	h       int
	icon    *image.RGBA
	title   string
	lines   []string
	buttons []image.Rectangle
	hover   int       // a button, or -1
	inside  bool      // the pointer is on it
	end     time.Time // zero if it stays
	left    time.Duration
	total   time.Duration // all the time it has
	aura    *aura
}

// board holds all notes. Everything here runs in the main loop.
type board struct {
	x          *ui.X
	cfg        *Config
	bold, thin *ui.Fonts
	cards      []*card
	waiting    []*note
	timer      *time.Timer
	pulse      *time.Timer // moves the light
	canGlow    bool
	posts      chan func(*board)
	closed     func(id, reason uint32)
	invoked    func(id uint32, key string)
}

func newBoard(p *part.Part, cfg *Config) (*board, error) {
	x, err := p.Open()
	if err != nil {
		return nil, err
	}
	if x.HasRandr {
		randr.SelectInput(x.Conn, x.Root, randr.NotifyMaskScreenChange)
	}
	b := &board{x: x, posts: make(chan func(*board)), timer: time.NewTimer(time.Hour), pulse: time.NewTimer(time.Hour),
		closed: func(uint32, uint32) {}, invoked: func(uint32, string) {}}
	b.timer.Stop()
	b.pulse.Stop()
	b.canGlow = ui.Extension(x.Conn, "SHAPE") == nil
	b.setConfig(cfg)
	return b, nil
}

func (b *board) setConfig(cfg *Config) {
	b.cfg = cfg
	b.bold, b.thin = ui.OpenFonts(cfg.Font, true), ui.OpenFonts(cfg.Font, false)
	for _, c := range b.cards {
		b.layout(c)
	}
	b.place()
}

func (b *board) add(n *note) {
	if i := slices.IndexFunc(b.cards, func(c *card) bool { return c.id == n.id }); i >= 0 {
		c := b.cards[i]
		c.note = n
		b.show(c)
		return
	}
	if i := slices.IndexFunc(b.waiting, func(w *note) bool { return w.id == n.id }); i >= 0 {
		b.waiting[i] = n
		return
	}
	if b.cfg.Quiet && !n.critical {
		b.closed(n.id, dismissed)
		return
	}
	if len(b.cards) >= b.cfg.Max && !n.critical {
		b.waiting = append(b.waiting, n)
		if len(b.waiting) > 50 { // some program has gone wild
			b.closed(b.waiting[0].id, expired)
			b.waiting = b.waiting[1:]
		}
		return
	}
	c := &card{note: n}
	c.win, c.gc = b.x.Window("aura-notify", true, xproto.EventMaskExposure|xproto.EventMaskEnterWindow|
		xproto.EventMaskLeaveWindow|xproto.EventMaskPointerMotion|
		xproto.EventMaskButtonPress|xproto.EventMaskButtonRelease) // without the press, the release would go to the window manager
	b.x.SetType(c.win, "NOTIFICATION")
	b.cards = append(b.cards, c)
	b.show(c)
}

// show lays out a new or changed card and starts its time.
func (b *board) show(c *card) {
	c.hover, c.end, c.left = -1, time.Time{}, 0
	c.icon = b.noteIcon(c.note)
	b.layout(c)
	if c.timeout >= 0 {
		t := c.timeout
		if t == 0 {
			t = b.cfg.Timeout
			if c.low {
				t /= 2
			}
		}
		c.total = t
		if c.inside {
			c.left = t
		} else {
			c.end = time.Now().Add(t)
		}
	}
	b.place()
	b.schedule()
}

func (b *board) noteIcon(n *note) *image.RGBA {
	if n.image != nil {
		return ui.Fit(n.image, iconSize)
	}
	if n.icon != "" {
		if img := ui.LoadIcon(apps.FindIcon(n.icon, b.cfg.IconTheme, iconSize), iconSize); img != nil {
			return img
		}
	}
	name := n.app
	if name == "" {
		name = n.summary
	}
	return ui.LetterIcon(b.bold, name, iconSize)
}

func (b *board) layout(c *card) {
	textW := cardW - iconSize - 3*pad
	c.title = b.bold.Clip(c.summary, titlePx, textW)
	c.lines = b.thin.Wrap(c.body, bodyPx, textW, bodyMax)
	c.h = max(iconSize, 22+len(c.lines)*bodyRow) + 2*pad
	if c.level >= 0 {
		c.h = max(c.h, pad+22+len(c.lines)*bodyRow+pad+pad)
	}
	c.buttons = nil
	if n := len(c.actions); n > 0 {
		w := (cardW - 2*pad - (n-1)*6) / n
		for i := range n {
			x := pad + i*(w+6)
			c.buttons = append(c.buttons, image.Rect(x, c.h, x+w, c.h+buttonH))
		}
		c.h += buttonH + pad
	}
}

// area is where cards may go: the main monitor without panels that keep their place free.
func (b *board) area() image.Rectangle {
	screens := b.x.Screens()
	s := screens[0]
	if v := b.x.Prop32(b.x.Root, "_NET_WORKAREA"); len(v) >= 4 && len(screens) == 1 {
		w := image.Rect(int(v[0]), int(v[1]), int(v[0]+v[2]), int(v[1]+v[3])).Intersect(s)
		if w.Dx() > cardW && w.Dy() > 200 {
			s = w
		}
	}
	return s
}

// place stacks the cards from the corner, the oldest first.
func (b *board) place() {
	edge, gap := b.edge()
	s := b.area().Inset(edge)
	glows := b.auras()
	left := b.cfg.Corner == "top-left" || b.cfg.Corner == "bottom-left"
	bottom := b.cfg.Corner == "bottom-left" || b.cfg.Corner == "bottom-right"
	y := s.Min.Y
	if bottom {
		y = s.Max.Y
	}
	for _, c := range b.cards {
		r := image.Rect(s.Max.X-cardW, y, s.Max.X, y+c.h)
		if left {
			r = image.Rect(s.Min.X, y, s.Min.X+cardW, y+c.h)
		}
		if bottom {
			r = r.Sub(image.Pt(0, c.h))
			y -= c.h + gap
		} else {
			y += c.h + gap
		}
		b.x.Move(c.win, r)
		b.x.Raise(c.win)
		b.draw(c)
		b.light(c, glows)
		if glows {
			b.fit(c, r, b.cards[0].win)
		}
	}
	b.glow()
}

func (b *board) draw(c *card) {
	img := image.NewRGBA(image.Rect(0, 0, cardW, c.h))
	bg := b.cfg.Background
	bg.A = max(bg.A, 0xe6)
	if c.critical {
		ui.RoundRect(img, img.Rect, 12, color.NRGBA{R: 0xe5, G: 0x48, B: 0x4d, A: 0xff})
		bg.A = 0xff
		ui.RoundRect(img, img.Rect.Inset(2), 10, bg)
	} else {
		ui.Bordered(img, img.Rect, 12, bg, b.cfg.Text)
	}
	ui.DrawIcon(img, c.icon, image.Rect(pad, pad, pad+iconSize, pad+iconSize))
	x := 2*pad + iconSize
	top := pad + 10
	if len(c.lines) == 0 {
		top = pad + iconSize/2
	}
	b.bold.Left(img, c.title, x, top, titlePx, b.cfg.Text)
	dim := b.cfg.Text
	dim.A = 0xd0
	for i, l := range c.lines {
		b.thin.Left(img, l, x, pad+31+i*bodyRow, bodyPx, dim)
	}
	if c.level >= 0 {
		bar := image.Rect(x, pad+28+len(c.lines)*bodyRow, cardW-pad, pad+34+len(c.lines)*bodyRow)
		ui.RoundRect(img, bar, 3, b.cfg.Highlight)
		bar.Max.X = bar.Min.X + bar.Dx()*c.level/100
		ui.RoundRect(img, bar, 3, b.cfg.Accent)
	}
	for i, r := range c.buttons {
		h := b.cfg.Highlight
		if i != c.hover {
			h.A /= 2
		}
		ui.RoundRect(img, r, 6, h)
		b.bold.Center(img, b.bold.Clip(c.actions[i].label, bodyPx, r.Dx()-12), (r.Min.X+r.Max.X)/2,
			(r.Min.Y+r.Max.Y)/2, bodyPx, r.Dx(), b.cfg.Text)
	}
	b.x.Put(c.win, c.gc, img)
}

func (b *board) remove(id, reason uint32) {
	if i := slices.IndexFunc(b.waiting, func(n *note) bool { return n.id == id }); i >= 0 {
		b.waiting = slices.Delete(b.waiting, i, i+1)
		b.closed(id, reason)
		return
	}
	i := slices.IndexFunc(b.cards, func(c *card) bool { return c.id == id })
	if i < 0 {
		return
	}
	b.douse(b.cards[i])
	xproto.FreeGC(b.x.Conn, b.cards[i].gc)
	xproto.DestroyWindow(b.x.Conn, b.cards[i].win)
	b.cards = slices.Delete(b.cards, i, i+1)
	b.closed(id, reason)
	if len(b.waiting) > 0 && len(b.cards) < b.cfg.Max {
		n := b.waiting[0]
		b.waiting = b.waiting[1:]
		b.add(n)
	} else {
		b.place()
		b.schedule()
	}
	if len(b.cards) == 0 {
		debug.FreeOSMemory()
	}
}

// expire closes the cards whose time is over.
func (b *board) expire(now time.Time) {
	for _, c := range slices.Clone(b.cards) {
		if !c.end.IsZero() && !now.Before(c.end) {
			b.remove(c.id, expired)
		}
	}
	b.schedule()
}

// schedule sets the timer for the next card to close. Without cards nothing wakes up.
func (b *board) schedule() {
	b.timer.Stop()
	var next time.Time
	for _, c := range b.cards {
		if !c.end.IsZero() && (next.IsZero() || c.end.Before(next)) {
			next = c.end
		}
	}
	if !next.IsZero() {
		b.timer.Reset(max(0, time.Until(next)))
	}
}

func (b *board) cardOf(w xproto.Window) *card {
	for _, c := range b.cards {
		if c.win == w {
			return c
		}
	}
	return nil
}

func (c *card) buttonAt(x, y int16) int {
	return slices.IndexFunc(c.buttons, func(r image.Rectangle) bool { return (image.Point{X: int(x), Y: int(y)}).In(r) })
}

func (b *board) handle(ev xgb.Event) {
	switch e := ev.(type) {
	case xproto.ExposeEvent:
		if c := b.cardOf(e.Window); c != nil && e.Count == 0 {
			b.draw(c)
		}
	case xproto.EnterNotifyEvent: // time stops while the pointer is there
		if c := b.cardOf(e.Event); c != nil && !c.inside {
			c.inside = true
			if !c.end.IsZero() {
				c.left, c.end = max(time.Second, time.Until(c.end)), time.Time{}
			}
			b.schedule()
			b.glow()
		}
	case xproto.LeaveNotifyEvent:
		if c := b.cardOf(e.Event); c != nil {
			c.inside = false
			if c.left > 0 {
				c.end, c.left = time.Now().Add(c.left), 0
			}
			if c.hover >= 0 {
				c.hover = -1
				b.draw(c)
			}
			b.schedule()
			b.glow()
		}
	case xproto.MotionNotifyEvent:
		if c := b.cardOf(e.Event); c != nil {
			if i := c.buttonAt(e.EventX, e.EventY); i != c.hover {
				c.hover = i
				b.draw(c)
			}
		}
	case xproto.ButtonReleaseEvent:
		c := b.cardOf(e.Event)
		if c == nil || e.Detail > 3 || int(e.EventX) < 0 || int(e.EventY) < 0 || int(e.EventX) >= cardW || int(e.EventY) >= c.h {
			return
		}
		if e.Detail == 1 {
			if i := c.buttonAt(e.EventX, e.EventY); i >= 0 {
				b.invoked(c.id, c.actions[i].key)
			} else if c.fallback {
				b.invoked(c.id, "default")
			}
		}
		b.remove(c.id, dismissed)
	case randr.ScreenChangeNotifyEvent:
		b.place()
	}
}
