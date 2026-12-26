package main

import (
	"fmt"
	"image"
	"image/color"
	"strings"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const (
	boxW     = 440
	pad      = 22
	maxTries = 3
	maxLen   = 500
)

// dialog shows one request at a time. Everything here runs in the main loop.
type dialog struct {
	x     *ui.X
	xkb   *ui.Xkb
	paint *ui.Paint
	win   xproto.Window
	gc    xproto.Gcontext
	posts chan func(*dialog)
	group int
	caps  bool

	queue []*request // the first one is on the screen
	who   int        // the chosen user
	tries int
	h     *helper
	size  image.Point
	lines []string

	text   []byte
	hidden bool   // show dots
	prompt string // what the helper asks, or "" while it thinks
	note   string
	bad    bool // the note is an error
}

func newDialog(x *ui.X, t conf.Theme) *dialog {
	d := &dialog{x: x, posts: make(chan func(*dialog))}
	d.xkb, _ = ui.NewXkb(x.Conn)
	if d.xkb != nil {
		d.group = d.xkb.Group()
	}
	d.win, d.gc = x.Window("aura-auth", true, xproto.EventMaskExposure|xproto.EventMaskButtonPress|
		xproto.EventMaskPointerMotion|xproto.EventMaskLeaveWindow)
	x.SetType(d.win, "DIALOG")
	d.setTheme(t)
	return d
}

func (d *dialog) setTheme(t conf.Theme) {
	t.Background.A = 0xff
	d.paint = ui.NewPaint(t)
}

func (d *dialog) add(r *request) {
	d.queue = append(d.queue, r)
	if len(d.queue) == 1 {
		d.next()
	}
}

func (d *dialog) cancel(cookie string) {
	for i, r := range d.queue {
		if r.cookie == cookie {
			if i == 0 {
				d.finish(errCancelled)
			} else {
				r.done <- errCancelled
				d.queue = append(d.queue[:i], d.queue[i+1:]...)
			}
			return
		}
	}
}

// next shows the first request of the queue.
func (d *dialog) next() {
	if len(d.queue) == 0 {
		xproto.UngrabKeyboard(d.x.Conn, 0)
		xproto.UnmapWindow(d.x.Conn, d.win)
		d.x.Sync()
		return
	}
	r := d.queue[0]
	d.who, d.tries, d.note = 0, 0, ""
	d.lines = d.paint.Thin.Wrap(r.message, 15, boxW-2*pad, 5)
	d.size = image.Pt(boxW, 216+20*len(d.lines))
	s := d.x.PointerScreen()
	at := s.Min.Add(s.Size().Sub(d.size).Div(2))
	d.x.Move(d.win, image.Rectangle{Min: at, Max: at.Add(d.size)})
	d.x.Raise(d.win)
	// With the grab no other window gets the password.
	g, err := xproto.GrabKeyboard(d.x.Conn, false, d.win, 0, xproto.GrabModeAsync, xproto.GrabModeAsync).Reply()
	if err != nil || g.Status != xproto.GrabStatusSuccess {
		d.note, d.bad = "Click here to type", true
	}
	d.ask()
}

// ask starts a new check of the chosen user.
func (d *dialog) ask() {
	d.stopHelper()
	r := d.queue[0]
	d.wipe()
	d.prompt = ""
	h, err := startHelper(r.users[d.who], r.cookie)
	if err != nil {
		if h != nil {
			h.stop()
		}
		d.note, d.bad = err.Error(), true
		d.draw()
		return
	}
	d.h = h
	go h.listen(func(kind sayKind, text string) {
		d.posts <- func(d *dialog) {
			if d.h == h { // an older one may still speak
				d.heard(kind, text)
			}
		}
	})
	d.draw()
}

func (d *dialog) heard(kind sayKind, text string) {
	switch kind {
	case askHidden, askShown:
		d.hidden = kind == askHidden
		d.prompt = strings.TrimSuffix(strings.TrimSpace(text), ":")
		if d.prompt == "" {
			d.prompt = "Password"
		}
	case sayInfo, sayError:
		d.note, d.bad = text, kind == sayError
	case sayYes:
		d.finish(nil)
		return
	case sayNo:
		if d.tries++; d.tries >= maxTries {
			d.finish(errCancelled)
			return
		}
		d.note, d.bad = "Wrong password. Try again", true
		d.ask()
		return
	}
	d.draw()
}

func (d *dialog) finish(err error) {
	d.stopHelper()
	d.wipe()
	d.queue[0].done <- err
	d.queue = d.queue[1:]
	d.next()
}

func (d *dialog) stopHelper() {
	if d.h != nil {
		d.h.stop()
		d.h = nil
	}
}

func (d *dialog) wipe() {
	clear(d.text[:cap(d.text)])
	d.text = make([]byte, 0, maxLen+8) // never grows, so no copy of it stays behind
}

func (d *dialog) send() {
	if d.h == nil {
		d.ask()
		return
	}
	if d.prompt == "" {
		return
	}
	d.prompt, d.note = "", ""
	d.draw()
	d.h.answer(d.text)
	d.wipe()
}

func (d *dialog) nextUser() {
	d.who = (d.who + 1) % len(d.queue[0].users)
	d.note = ""
	d.ask()
}

func (d *dialog) draw() {
	if len(d.queue) == 0 {
		return
	}
	r, p := d.queue[0], d.paint
	img := p.Begin(d.size)
	ui.RoundRect(img, img.Rect, 14, ui.Fade(p.Accent, 0xff))
	ui.RoundRect(img, img.Rect.Inset(2), 12, p.Background)
	p.Bold.Left(img, "Permission needed", pad, 32, 19, p.Text)
	y := 62
	for _, l := range d.lines {
		p.Thin.Left(img, l, pad, y, 15, p.Text)
		y += 20
	}
	p.Thin.Left(img, p.Thin.Clip(r.action, 11, boxW-2*pad), pad, y, 11, ui.Fade(p.Text, 0x80))
	y += 24

	label := "Checking…"
	if d.prompt != "" {
		label = fmt.Sprintf("%s for %s", d.prompt, r.users[d.who])
	}
	p.Thin.Left(img, p.Thin.Clip(label, 13, boxW-2*pad-110), pad, y, 13, p.Text)
	if len(r.users) > 1 {
		p.Button(img, image.Rect(boxW-pad-100, y-11, boxW-pad, y+11), "Other user", d.nextUser)
	}
	y += 18
	field := image.Rect(pad, y, boxW-pad, y+36)
	ui.RoundRect(img, field, 6, ui.Fade(p.Highlight, p.Highlight.A/2))
	text := string(d.text)
	if d.hidden {
		text = strings.Repeat("•", len([]rune(text)))
	}
	f := ui.NewField(text)
	f.Draw(img, p.Thin, image.Rect(field.Min.X+10, field.Min.Y, field.Max.X-44, field.Max.Y), 16, p.Text, p.Accent)
	lang := d.x.LayoutName(d.group)
	p.Bold.Left(img, lang, field.Max.X-10-p.Bold.Width(lang, 12), y+18, 12, p.Accent)
	y += 52
	note, col := d.note, ui.Fade(p.Text, 0xb0)
	if d.bad {
		col = ui.Red
	}
	if d.caps {
		note, col = "Caps Lock is on", color.NRGBA{R: 0xff, G: 0xc1, B: 0x6b, A: 0xff}
	}
	p.Thin.Left(img, p.Thin.Clip(note, 13, boxW-2*pad-200), pad, y+13, 13, col)
	p.Button(img, image.Rect(boxW-pad-190, y, boxW-pad-100, y+32), "Cancel", func() { d.finish(errCancelled) })
	p.Button(img, image.Rect(boxW-pad-90, y, boxW-pad, y+32), "OK", d.send)
	d.x.Put(d.win, d.gc, img)
}

func (d *dialog) handle(ev xgb.Event) {
	if e, ok := ev.(ui.XkbEvent); ok {
		if e.Kind == ui.XkbStateNotify && int(e.Group) != d.group {
			d.group = int(e.Group)
			d.draw()
		}
		return
	}
	if len(d.queue) == 0 {
		return
	}
	switch e := ev.(type) {
	case xproto.ExposeEvent:
		if e.Count == 0 {
			d.draw()
		}
	case xproto.MotionNotifyEvent:
		if d.paint.Point(e.EventX, e.EventY) {
			d.draw()
		}
	case xproto.LeaveNotifyEvent:
		if d.paint.Leave() {
			d.draw()
		}
	case xproto.ButtonPressEvent:
		g, err := xproto.GrabKeyboard(d.x.Conn, false, d.win, e.Time, xproto.GrabModeAsync, xproto.GrabModeAsync).Reply()
		if err == nil && g.Status == xproto.GrabStatusSuccess && d.note == "Click here to type" {
			d.note = ""
		}
		if e.Detail == 1 {
			d.paint.Click(e.EventX, e.EventY)
			d.draw()
		}
	case xproto.KeyPressEvent:
		d.key(e)
	}
}

func (d *dialog) key(e xproto.KeyPressEvent) {
	k := d.x.Key(e)
	d.caps = e.State&xproto.ModMaskLock != 0
	switch {
	case k.Sym == 0xffe5: // Caps Lock changes with this press
		d.caps = !d.caps
	case k.Sym == ui.KeyEscape:
		d.finish(errCancelled)
		return
	case k.Sym == ui.KeyReturn:
		d.send()
		return
	case k.Sym == ui.KeyBackspace && k.Ctrl, k.Ctrl && k.Code == 30: // Ctrl+U
		d.wipe()
	case k.Sym == ui.KeyBackspace:
		r := []rune(string(d.text))
		if len(r) > 0 {
			n := len(d.text) - len(string(r[len(r)-1]))
			clear(d.text[n:])
			d.text = d.text[:n]
		}
	case k.Text != 0 && len(d.text) < maxLen:
		d.text = append(d.text, string(k.Text)...)
	}
	d.draw()
}
