package auth

import (
	"fmt"
	"image"
	"image/color"
	"strings"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/aura"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const (
	boxW     = 440
	pad      = 22
	corner   = 14
	maxTries = 3
	maxLen   = 500
)

// dialog shows a request. Everything here runs in the main loop.
type dialog struct {
	x     *ui.X
	xkb   *ui.Xkb
	paint *ui.Paint
	win   xproto.Window
	gc    xproto.Gcontext
	posts chan func(*dialog)
	group int
	caps  bool

	r     *request
	done  chan error // gets the result, once
	over  bool
	who   int // the chosen user
	tries int
	h     *helper
	size  image.Point
	lines []string

	text   []byte
	hidden bool   // show dots
	prompt string // what the helper asks, or "" while it thinks
	note   string
	bad    bool // the note is an error
	enter  bool // the password is complete, and goes out when it is asked for

	helper     func(name, cookie string) (*helper, error)
	fingers    bool    // polkit takes them
	finger     *helper // waits for one, or nil
	fingerSaid bool    // it has the reader
	wrong      int
	round      int

	light *aura.Light // or nil
	next  time.Duration
}

func newDialog(x *ui.X, t conf.Theme, r *request) *dialog {
	d := &dialog{x: x, r: r, done: make(chan error, 1), posts: make(chan func(*dialog)), helper: startHelper, fingers: fingerOn()}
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

// setTheme rebuilds the dialog and changes the light of the dialog to the new theme.
func (d *dialog) setTheme(t conf.Theme) {
	t.Background.A = 0xff
	d.paint = ui.NewPaint(t)
	if d.light != nil {
		d.light.SetTheme(t)
	}
}

func (d *dialog) show() {
	d.lines = d.paint.WrapText(d.r.Message, ui.Body, boxW-2*pad, 5)
	d.size = image.Pt(boxW, 216+20*len(d.lines))
	s := d.x.PointerScreen()
	at := s.Min.Add(s.Size().Sub(d.size).Div(2))
	box := image.Rectangle{Min: at, Max: at.Add(d.size)}
	d.x.Move(d.win, box)
	d.addAura(box, s)
	if d.light != nil {
		d.next, _ = d.shine()
	}
	d.x.Raise(d.win)
	// With the grab no other window gets the password.
	g, err := xproto.GrabKeyboard(d.x.Conn, false, d.win, 0, xproto.GrabModeAsync, xproto.GrabModeAsync).Reply()
	if err != nil || g.Status != xproto.GrabStatusSuccess {
		d.note, d.bad = "Click here to type", true
	}
	d.ask()
}

func (d *dialog) addAura(r, screen image.Rectangle) {
	a := aura.Window(d.x, d.paint.Theme, "aura-auth-light")
	if a == nil {
		return
	}
	if !a.Show(aura.Place{Rect: r, Round: corner, Screen: screen}) {
		return
	}
	d.light = a
}

// shine draws the next moment of the light and says when the next one comes.
func (d *dialog) shine() (time.Duration, bool) {
	if d.light == nil || d.over {
		return 0, false
	}
	return d.light.Draw(time.Now(), 1, true)
}

// ask starts a new check of the chosen user.
func (d *dialog) ask() {
	d.stopHelper()
	d.wipe()
	d.start()
}

func (d *dialog) start() {
	d.prompt = ""
	h, err := d.open()
	if err != nil {
		d.note, d.bad = err.Error(), true
	}
	d.h = h
	d.draw()
}

func (d *dialog) open() (*helper, error) {
	h, err := d.helper(d.r.Users[d.who], d.r.Cookie)
	if err != nil {
		if h != nil {
			h.stop()
		}
		return nil, err
	}
	go h.listen(func(kind sayKind, text string) {
		d.posts <- func(d *dialog) {
			switch h { // an older one may still speak
			case d.h:
				d.heard(kind, text)
			case d.finger:
				d.heardFinger(kind, text)
			}
		}
	})
	return h, nil
}

func (d *dialog) heard(kind sayKind, text string) {
	switch kind {
	case askHidden, askShown:
		d.hidden = kind == askHidden
		d.prompt = strings.TrimSuffix(strings.TrimSpace(text), ":")
		if d.prompt == "" {
			d.prompt = "Password"
		}
		if d.enter {
			d.send()
			return
		}
	case sayInfo, sayError:
		if d.fingers && d.finger == nil && d.prompt == "" && kind == sayInfo {
			d.watchFinger(d.h)
			return
		}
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
	if d.over {
		return
	}
	d.stopHelper()
	d.stopFinger()
	d.wipe()
	d.over = true
	if d.light != nil {
		d.light.Hide()
		d.light = nil
	}
	d.done <- err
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
	d.enter = false
}

func (d *dialog) send() {
	if d.h == nil {
		d.ask()
		return
	}
	if d.prompt == "" {
		d.enter = len(d.text) > 0
		return
	}
	d.prompt, d.note = "", ""
	d.draw()
	d.h.answer(d.text)
	d.wipe()
}

func (d *dialog) nextUser() {
	d.who = (d.who + 1) % len(d.r.Users)
	d.note = ""
	d.stopFinger()
	d.ask()
}

func (d *dialog) draw() {
	if d.over || d.win == 0 { // tests have no window
		return
	}
	r, p := d.r, d.paint
	img := p.Begin(d.size)
	p.Card(img, img.Rect.Inset(3), ui.CardStyle{Fill: p.Background, Accent: ui.Fade(p.Accent, 0xff)})
	p.LabelIn(img, image.Rect(pad, 20, boxW-pad, 44), "Permission needed", ui.Title, ui.Left, color.NRGBA{})
	y := 62
	for _, l := range d.lines {
		p.LabelIn(img, image.Rect(pad, y-10, boxW-pad, y+10), l, ui.Body, ui.Left, color.NRGBA{})
		y += 20
	}
	p.LabelIn(img, image.Rect(pad, y-9, boxW-pad, y+9), r.Action, ui.Hint, ui.Left, color.NRGBA{})
	y += 24

	label := "Checking…"
	if d.prompt != "" {
		label = fmt.Sprintf("%s for %s", d.prompt, r.Users[d.who])
		if d.fingerSaid {
			label += ", or a finger"
		}
	}
	other := 0
	if len(r.Users) > 1 {
		other = p.ButtonWidth("Other user", ui.Tonal)
	}
	room := boxW - 2*pad
	if other > 0 {
		room -= other + 10
	}
	p.LabelIn(img, image.Rect(pad, y-10, pad+room, y+10), label, ui.Small, ui.Left, color.NRGBA{})
	if other > 0 {
		p.Button(img, image.Rect(boxW-pad-other, y-ui.ButtonHeight/2, boxW-pad, y+ui.ButtonHeight/2), "Other user", d.nextUser)
	}
	y += 18
	field := image.Rect(pad, y, boxW-pad, y+36)
	text := string(d.text)
	if d.hidden {
		text = strings.Repeat("•", len([]rune(text)))
	}
	f := ui.NewField(text)
	textR := image.Rect(field.Min.X+ui.FieldPadLeft, field.Min.Y, field.Max.X-ui.FieldMarkPad, field.Max.Y)
	p.FieldBoxIn(img, field, textR, &f, "", true, nil)
	lang := d.x.LayoutName(d.group)
	p.LabelFont(img, image.Rect(field.Max.X-ui.FieldMarkPad, field.Min.Y, field.Max.X-ui.FieldPadRight, field.Max.Y), lang, p.Bold, ui.Hint, ui.Right, p.Accent)
	y += 52
	note, col := d.note, ui.Fade(p.Text, 0xb0)
	if d.bad {
		col = ui.Red
	}
	if d.caps {
		note, col = "Caps Lock is on", ui.Warn
	}
	p.LabelIn(img, image.Rect(pad, y, boxW-pad-200, y+26), note, ui.Small, ui.Left, col)
	p.Button(img, image.Rect(boxW-pad-190, y, boxW-pad-100, y+ui.ButtonHeight), "Cancel", func() { d.finish(errCancelled) })
	p.Button(img, image.Rect(boxW-pad-90, y, boxW-pad, y+ui.ButtonHeight), "OK", d.send)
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
	if d.over {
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
	case k.Sym == ui.KeyCapsLock: // Caps Lock changes with this press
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
