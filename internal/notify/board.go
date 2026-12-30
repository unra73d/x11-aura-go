package notify

import (
	"image"
	"image/color"
	"math"
	"runtime/debug"
	"slices"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/randr"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/aura"
	"github.com/unra73d/x11-aura-go/internal/part"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const (
	cardW      = 360
	cardCorner = 12
	pad        = 12
	gap        = 10
	iconSize   = 40
	bodyRow    = 18
	bodyMax    = 6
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
	paint   *ui.Paint
	inside  bool      // the pointer is on it
	end     time.Time // zero if it stays
	left    time.Duration
	total   time.Duration // all the time it has
	light   *aura.Light
}

// board holds all notes. Everything here runs in the main loop.
type board struct {
	x        *ui.X
	cfg      *Config
	controls *ui.Paint
	cards    []*card
	waiting  []*note
	timer    *time.Timer
	pulse    *time.Timer // moves the light
	posts    chan func(*board)
	closed   func(id, reason uint32)
	invoked  func(id uint32, key string)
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
	b.setConfig(cfg)
	return b, nil
}

func (b *board) setConfig(cfg *Config) {
	b.cfg = cfg
	b.controls = ui.NewPaint(cfg.Theme)
	for _, c := range b.cards {
		c.paint = ui.NewPaint(cfg.Theme)
		if c.light != nil {
			c.light.SetTheme(cfg.Theme)
		}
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
	c := &card{note: n, paint: ui.NewPaint(b.cfg.Theme)}
	c.win, c.gc = b.x.Window("aura-notify", true, xproto.EventMaskExposure|xproto.EventMaskEnterWindow|
		xproto.EventMaskLeaveWindow|xproto.EventMaskPointerMotion|
		xproto.EventMaskButtonPress|xproto.EventMaskButtonRelease) // without the press, the release would go to the window manager
	b.x.SetType(c.win, "NOTIFICATION")
	b.cards = append(b.cards, c)
	b.show(c)
}

// show lays out a new or changed card and starts its time.
func (b *board) show(c *card) {
	c.paint.Leave()
	c.end, c.left = time.Time{}, 0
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
	return ui.LetterIcon(b.controls.Bold, name, iconSize)
}

func (b *board) layout(c *card) {
	textW := cardW - iconSize - 3*pad
	c.title = b.controls.ClipText(c.summary, ui.Title, textW)
	c.lines = b.controls.WrapText(c.body, ui.Small, textW, bodyMax)
	c.h = max(iconSize, 22+len(c.lines)*bodyRow) + 2*pad
	if c.level >= 0 {
		c.h = max(c.h, pad+22+len(c.lines)*bodyRow+pad+pad)
	}
	c.buttons = nil
	if n := len(c.actions); n > 0 {
		w := (cardW - 2*pad - (n-1)*6) / n
		for i := range n {
			x := pad + i*(w+6)
			c.buttons = append(c.buttons, image.Rect(x, c.h, x+w, c.h+ui.ButtonHeight))
		}
		c.h += ui.ButtonHeight + pad
	}
}

// area is where cards may go: the main monitor without panels that keep their place free,
// and the screen that monitor is.
func (b *board) area() (work, screen image.Rectangle) {
	screens := b.x.Screens()
	screen = screens[0]
	work = screen
	if v := b.x.Prop32(b.x.Root, "_NET_WORKAREA"); len(v) >= 4 && len(screens) == 1 {
		w := image.Rect(int(v[0]), int(v[1]), int(v[0]+v[2]), int(v[1]+v[3])).Intersect(screen)
		if w.Dx() > cardW && w.Dy() > 200 {
			work = w
		}
	}
	return work, screen
}

// place stacks the cards from the corner, the oldest first.
func (b *board) place() {
	edge, gap := b.edge()
	area, screen := b.area()
	s := area.Inset(edge)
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
			b.fit(c, r, b.cards[0].win, screen)
		}
	}
	b.glow()
}

func (b *board) draw(c *card) {
	p := c.paint
	img := p.Begin(image.Pt(cardW, c.h))
	bg := b.cfg.Background
	bg.A = max(bg.A, 0xe6)
	if c.critical {
		bg.A = 0xff
		p.Card(img, img.Rect.Inset(3), ui.CardStyle{Fill: bg, Accent: ui.Red})
	} else {
		p.Card(img, img.Rect, ui.CardStyle{Fill: bg, Border: true})
	}
	ui.DrawIcon(img, c.icon, image.Rect(pad, pad, pad+iconSize, pad+iconSize))
	x := 2*pad + iconSize
	top := pad + 10
	if len(c.lines) == 0 {
		top = pad + iconSize/2
	}
	p.LabelIn(img, image.Rect(x, top-9, cardW-pad, top+9), c.title, ui.Title, ui.Left, color.NRGBA{})
	for i, l := range c.lines {
		y := pad + 31 + i*bodyRow
		p.LabelIn(img, image.Rect(x, y-9, cardW-pad, y+9), l, ui.Small, ui.Left, color.NRGBA{})
	}
	if c.level >= 0 {
		bar := image.Rect(x, pad+28+len(c.lines)*bodyRow, cardW-pad, pad+28+len(c.lines)*bodyRow+ui.ProgressHeight)
		p.ProgressBar(img, bar, float64(c.level)/100)
	}
	for i, r := range c.buttons {
		key := c.actions[i].key
		p.ButtonAs(img, r, c.actions[i].label, ui.ButtonStyle{}, func() { b.invoked(c.id, key) })
	}
	b.x.Put(c.win, c.gc, img)
}

func (b *board) auras() bool { return b.cfg.Light && aura.Available(b.x) }

// light gives the card an aura, or takes it away if they are turned off.
func (b *board) light(c *card, on bool) {
	if !on {
		if c.light != nil {
			c.light.Hide()
			c.light = nil
		}
		return
	}
	if c.light == nil {
		c.light = aura.Window(b.x, b.cfg.Theme, "aura-notify")
		if c.light == nil {
			return
		}
	}
	c.light.SetUrgent(c.critical)
}

// fit puts the aura around a card at r and below all the cards, of which lowest is the first.
func (b *board) fit(c *card, r image.Rectangle, lowest xproto.Window, screen image.Rectangle) {
	if c.light == nil {
		return
	}
	c.light.Show(aura.Place{Rect: r, Round: cardCorner, Screen: screen, Below: lowest})
}

// want is how bright the aura of a card should be now.
func (c *card) want(now time.Time) float64 {
	if c.inside || c.critical || c.end.IsZero() {
		return 1
	}
	left := math.Max(0, math.Min(1, float64(c.end.Sub(now))/float64(max(c.total, 1))))
	return math.Sqrt(left) // it stays bright for a while, and goes out at the end
}

// glow draws the auras and sets the timer for the next time. When nothing moves, nothing wakes up.
func (b *board) glow() {
	b.pulse.Stop()
	now, moving, next := time.Now(), false, time.Duration(0)
	for _, c := range b.cards {
		if c.light == nil {
			continue
		}
		keep := c.inside || !c.end.IsZero()
		d, moves := c.light.Draw(now, c.want(now), keep)
		if moves {
			moving, next = true, d
		}
	}
	if moving {
		b.pulse.Reset(next)
	}
}

func (b *board) edge() (margin, between int) {
	if b.auras() {
		return 30, 26 // room for the light
	}
	return pad, gap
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
	b.light(b.cards[i], false)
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
			if c.paint.Leave() {
				b.draw(c)
			}
			b.schedule()
			b.glow()
		}
	case xproto.MotionNotifyEvent:
		if c := b.cardOf(e.Event); c != nil {
			if c.paint.Point(e.EventX, e.EventY) {
				b.draw(c)
			}
		}
	case xproto.ButtonReleaseEvent:
		c := b.cardOf(e.Event)
		if c == nil || e.Detail > 3 || int(e.EventX) < 0 || int(e.EventY) < 0 || int(e.EventX) >= cardW || int(e.EventY) >= c.h {
			return
		}
		if e.Detail == 1 {
			if !c.paint.Click(e.EventX, e.EventY) && c.fallback {
				b.invoked(c.id, "default")
			}
		}
		b.remove(c.id, dismissed)
	case randr.ScreenChangeNotifyEvent:
		b.place()
	}
}
