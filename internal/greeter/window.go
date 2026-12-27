package greeter

import (
	"errors"
	"image"
	"image/color"
	"log"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/dpms"
	"github.com/jezek/xgb/randr"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/light"
	"github.com/unra73d/x11-aura-go/internal/part"
	"github.com/unra73d/x11-aura-go/internal/sky"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"github.com/unra73d/x11-aura-go/internal/wheel"
	"golang.org/x/image/draw"
)

const (
	radius    = 236 // of the disc
	inner     = 132 // of its middle, where the password goes
	orbit     = 183 // where the people are
	reach     = 72  // of the light
	facePx    = 52
	chipH     = 34
	maxLen    = 500 // of a password
	frameTime = 70 * time.Millisecond
	awake     = 2 * time.Minute // without input the light stops and the screen goes dark
)

var smallSize = image.Pt(960, 860)

// window covers the whole screen. Everything here runs in the main loop.
type window struct {
	p        *part.Part
	x        *ui.X
	xkb      *ui.Xkb
	cfg      *Config
	paint    *ui.Paint
	s        *server
	demo     bool
	extra    []user // only for the demo
	small    bool   // the demo is in a window of its own
	quiet    bool   // tests have no screen
	heardPAM bool   // it has said something during this check, such as to put a finger on the reader
	ready    bool   // the check has passed by itself; the session waits for Enter
	win      xproto.Window
	gc       xproto.Gcontext
	keys     bool // the keyboard is ours

	all    image.Rectangle
	screen image.Rectangle // the monitor with the card
	card   image.Rectangle // around the disc
	back   *image.RGBA     // the picture behind all
	top    *image.RGBA     // the disc, for the light to go around
	light  light.Circle
	glow   *image.RGBA   // the light, from the corner of around
	around *image.RGBA   // the disc with its light, as it is on the screen
	sides  []*image.RGBA // the parts of it that change with the light
	aim    wheel.Aim
	page   int
	hot    int // the sector under the pointer, or -1
	faces  map[string]*image.RGBA
	born   time.Time
	used   time.Time // the last input
	minute int
	posts  chan func()

	users    []user
	who      int // -1 when the name is asked for
	sessions []session
	what     int
	powers   []power
	menu     bool
	sure     string // which way to turn it off was clicked once

	// The talk about one user.
	ask      []question // what is still to be answered
	replies  [][]byte
	answered bool // something in this check
	enter    bool // the password is complete, and goes out when it is asked for
	busy     bool // a session starts
	over     bool // the check has ended
	text     []byte
	note     string
	bad      bool
	group    int
	caps     bool
}

func newWindow(p *part.Part, x *ui.X, cfg *Config, s *server, demo, small bool) *window {
	cfg.Background.A = 0xff
	w := &window{p: p, x: x, cfg: cfg, s: s, demo: demo, small: small, paint: ui.NewPaint(cfg.Theme), who: -1, posts: make(chan func()), minute: -1, hot: -1,
		born: time.Now(), used: time.Now()}
	w.xkb, _ = ui.NewXkb(x.Conn)
	if w.xkb != nil {
		w.group = w.xkb.Group()
	}
	if x.HasRandr {
		randr.SelectInput(x.Conn, x.Root, randr.NotifyMaskScreenChange)
	}
	w.win, w.gc = x.Window("aura-greeter", !small, xproto.EventMaskExposure|xproto.EventMaskKeyPress|xproto.EventMaskButtonPress|xproto.EventMaskPointerMotion)
	xproto.ChangeWindowAttributes(x.Conn, w.win, xproto.CwCursor, []uint32{uint32(x.Cursor(68, "left_ptr", "default"))})
	w.sessions = readSessions("/usr/share/lightdm/sessions", "/usr/share/xsessions", "/usr/share/wayland-sessions")
	// Debian has a session that starts whatever else is installed, which on a small system is nothing.
	real := slices.DeleteFunc(slices.Clone(w.sessions[1:]), func(s session) bool { return s.id == "lightdm-xsession" })
	if len(real) == 1 {
		w.what = slices.Index(w.sessions, real[0])
	}
	w.wipe()
	return w
}

func (w *window) run() error {
	x := w.x
	events := w.p.Events(x)
	talk := make(chan message)
	w.p.Go(func() {
		for {
			m, err := w.s.next()
			if err != nil {
				if !w.demo { // LightDM is gone, or does not need this program any more
					os.Exit(0)
				}
				return
			}
			part.Post(w.p, talk, m)
		}
	})
	if !w.demo {
		xproto.SetScreenSaver(x.Conn, int16(awake/time.Second), 0, xproto.BlankingPreferred, xproto.ExposuresNotAllowed)
		if ui.Extension(x.Conn, "DPMS") == nil {
			off := uint16(awake / time.Second)
			dpms.SetTimeouts(x.Conn, off, off, off)
			dpms.Enable(x.Conn)
		}
	}
	if w.small {
		size := []uint32{uint32(smallSize.X), uint32(smallSize.Y)}
		hints := make([]uint32, 18)
		hints[0] = 1<<4 | 1<<5 // the smallest and the largest size
		copy(hints[5:], append(size, size...))
		x.Set32(w.win, "WM_NORMAL_HINTS", xproto.AtomWmSizeHints, hints...)
		x.Set32(w.win, "WM_PROTOCOLS", xproto.AtomAtom, uint32(x.Atom("WM_DELETE_WINDOW")))
		x.Set32(w.win, "_NET_WM_USER_TIME", xproto.AtomCardinal, 0) // it does not take the keyboard from what is in use
		x.SetStr(w.win, "_NET_WM_NAME", "UTF8_STRING", "Login window (demo)")
	}
	w.layout()
	x.Raise(w.win)
	w.takeKeys()
	w.askPowers()
	if err := w.s.connect(); err != nil {
		return err
	}
	tick := time.NewTicker(frameTime)
	defer tick.Stop()
	slow := time.NewTicker(time.Second)
	defer slow.Stop()
	for {
		select {
		case <-w.p.Done():
			return w.p.Err()
		case f := <-w.posts:
			f()
		case m := <-talk:
			w.heard(m)
		case <-tick.C:
			if time.Since(w.used) < awake {
				w.shine()
			}
		case <-slow.C:
			if !w.keys {
				w.takeKeys()
			}
			if now := time.Now().Minute(); now != w.minute {
				w.draw()
			}
		case ev, ok := <-events:
			if !ok { // the X server ends with the login window
				if w.demo {
					return errors.New("lost the X connection")
				}
				os.Exit(0)
			}
			w.handle(ev)
		}
	}
}

func (w *window) post(f func()) {
	select {
	case w.posts <- f:
	case <-w.p.Done():
	}
}

func (w *window) takeKeys() {
	if w.small {
		w.keys = true
		return
	}
	xproto.SetInputFocus(w.x.Conn, xproto.InputFocusPointerRoot, w.win, 0)
	g, err := xproto.GrabKeyboard(w.x.Conn, false, w.win, 0, xproto.GrabModeAsync, xproto.GrabModeAsync).Reply()
	w.keys = err == nil && g.Status == xproto.GrabStatusSuccess
}

// layout is for the start and for new monitors.
func (w *window) layout() {
	screens := w.x.Screens()
	if w.small {
		screens = []image.Rectangle{{Max: smallSize}}
	}
	w.all, w.screen = image.Rectangle{}, screens[0]
	for _, s := range screens {
		w.all = w.all.Union(s)
	}
	w.all.Min = image.Point{}
	if !w.small || w.back == nil {
		w.x.Move(w.win, w.all)
	}
	c := image.Pt((w.screen.Min.X+w.screen.Max.X)/2, w.screen.Min.Y+max(w.screen.Dy()*11/20, min(w.screen.Dy()-radius-76, 460)))
	w.card = image.Rect(c.X-radius, c.Y-radius, c.X+radius, c.Y+radius)
	w.light = light.Circle{Radius: radius, Out: reach, Colors: light.Of(w.cfg.Theme), Rays: light.Rays(w.cfg.Theme)}
	out := w.card.Inset(-reach)
	w.glow = image.NewRGBA(image.Rectangle{Max: out.Size()})
	in := image.Rect(c.X-radius*7/10, c.Y-radius*7/10, c.X+radius*7/10, c.Y+radius*7/10) // inside of the disc
	w.around = image.NewRGBA(out)
	w.sides = nil
	for _, r := range []image.Rectangle{image.Rect(out.Min.X, out.Min.Y, out.Max.X, in.Min.Y), image.Rect(out.Min.X, in.Max.Y, out.Max.X, out.Max.Y),
		image.Rect(out.Min.X, in.Min.Y, in.Min.X, in.Max.Y), image.Rect(in.Max.X, in.Min.Y, out.Max.X, in.Max.Y)} {
		w.sides = append(w.sides, w.around.SubImage(r).(*image.RGBA))
	}
	w.back = image.NewRGBA(w.all)
	draw.Draw(w.back, w.all, image.NewUniform(color.RGBA{8, 8, 10, 255}), image.Point{}, draw.Src)
	w.draw()
	all, theme, name := w.all, w.cfg.Theme, w.cfg.Wallpaper
	w.p.Go(func() { // the window is there before its picture
		img := image.NewRGBA(all)
		draw.Draw(img, all, image.NewUniform(color.RGBA{8, 8, 10, 255}), image.Point{}, draw.Src)
		var src image.Image
		if !sky.Is(name) && name != "" {
			var err error
			if src, err = ui.ReadImage(name); err != nil {
				log.Print(err)
				name = "aura"
			}
		}
		for _, s := range screens {
			if src != nil {
				draw.CatmullRom.Scale(img, s, src, ui.Cover(src.Bounds(), s.Size()), draw.Over, nil)
			} else if name != "" {
				draw.Draw(img, s, sky.Draw(name, sky.Own(), light.Of(theme), s.Size()), image.Point{}, draw.Src)
			}
		}
		w.post(func() {
			if w.all == all {
				w.back = img
				w.draw()
				w.show(w.all, nil)
				w.draw()
			}
		})
	})
}

// --- the talk ---

func (w *window) heard(m message) {
	switch {
	case m.hints != nil:
		w.greet(m.hints)
	case m.refused:
		w.busy = false
		w.say("The session does not start", true)
		w.begin()
	case m.turn != w.s.turn: // about a user who is not chosen any more
	case m.ended && m.good:
		if w.small {
			w.say("Welcome", false)
			w.begin()
			break
		}
		// An account without a password passes without a word. Choosing it must not log in yet.
		if !w.answered && !w.enter && !w.heardPAM {
			w.ready = true
			if w.note == "" || !w.bad { // why it came back is more to read
				w.say("Press Enter to log in", false)
			}
			break
		}
		w.say("Welcome", false)
		w.login()
	case m.ended:
		w.over = true
		w.ask = nil
		w.wipe()
		w.say("Wrong password. Try again", true)
		if w.answered { // or it would go on for ever, without anybody there
			w.begin()
		}
	default:
		w.replies = nil
		w.heardPAM = w.heardPAM || len(m.questions) > 0
		for _, q := range m.questions {
			switch q.style {
			case askHidden, askShown:
				w.ask = append(w.ask, q)
			default:
				w.say(q.text, q.style == sayError)
			}
		}
		if w.enter && len(w.ask) > 0 {
			w.send()
		}
	}
	w.draw()
}

// login starts the session once the check has passed.
func (w *window) login() {
	w.ready, w.busy = false, true
	if w.who >= 0 {
		rememberUser(w.users[w.who].name)
	}
	if err := w.s.start(w.sessions[w.what].id); err != nil {
		w.say(err.Error(), true)
	}
}

// greet chooses who is asked first.
func (w *window) greet(hints map[string]string) {
	list := w.cfg.Users == "list" || w.cfg.Users == "auto" && hints["hide-users"] != "true"
	if list {
		w.users = append(readUsers("/etc/passwd"), w.extra...)
	}
	first := hints["select-user"]
	if first == "" && list {
		first = lastUser()
	}
	w.who = slices.IndexFunc(w.users, func(u user) bool { return u.name == first })
	if w.who < 0 && hints["select-user"] != "" { // the one who has locked the screen
		w.users = append(w.users, user{name: first})
		w.who = len(w.users) - 1
	}
	if w.who < 0 && len(w.users) > 0 {
		w.who = 0
	}
	w.page = max(w.who, 0) / w.perPage()
	w.begin()
}

// begin starts a new check of the chosen user.
func (w *window) begin() {
	w.ask, w.replies = nil, nil
	w.answered, w.enter, w.over = false, false, false
	w.heardPAM, w.ready = false, false
	w.wipe()
	name := ""
	if w.who >= 0 {
		name = w.users[w.who].name
	}
	if err := w.s.authenticate(name); err != nil {
		w.say(err.Error(), true)
	}
}

func (w *window) choose(i int) {
	if w.busy || i == w.who {
		return
	}
	w.who = i
	if i < 0 {
		i = len(w.users)
	}
	w.page = i / w.perPage()
	w.note = ""
	w.begin()
}

func (w *window) send() {
	switch {
	case w.busy:
	case w.ready:
		w.wipe()
		w.say("Welcome", false)
		w.login()
	case w.over:
		w.begin()
	case len(w.ask) == 0:
		w.enter = len(w.text) > 0
	default:
		w.replies = append(w.replies, slices.Clone(w.text))
		w.ask = w.ask[1:]
		w.wipe()
		w.enter = false
		if len(w.ask) > 0 {
			return
		}
		w.note = ""
		w.answered = true
		if err := w.s.answer(w.replies); err != nil {
			w.say(err.Error(), true)
		}
		for _, r := range w.replies {
			clear(r)
		}
		w.replies = nil
	}
}

func (w *window) wipe() {
	clear(w.text[:cap(w.text)])
	w.text = make([]byte, 0, maxLen+8) // never grows, so no copy of it stays behind
}

func (w *window) say(text string, bad bool) { w.note, w.bad = text, bad }

// --- drawing ---

func (w *window) draw() {
	if w.quiet {
		return
	}
	p := w.paint
	p.Begin(image.Point{}) // forgets the places that react to a click
	img := image.NewRGBA(w.all)
	clock := w.drawClock(img)
	w.drawCard(img)
	menu := w.drawMenu(img)
	w.top = img.SubImage(w.around.Rect).(*image.RGBA)
	for _, r := range []image.Rectangle{clock, menu} {
		w.show(r, img)
	}
	w.put(w.around)
}

// show puts a part of the picture on the screen, with what is over it.
func (w *window) show(r image.Rectangle, over *image.RGBA) {
	r = r.Intersect(w.all)
	out := image.NewRGBA(image.Rectangle{Max: r.Size()})
	draw.Draw(out, out.Rect, w.back, r.Min, draw.Src)
	draw.Draw(out, w.around.Rect.Sub(r.Min), w.glow, image.Point{}, draw.Over)
	if over != nil {
		draw.Draw(out, out.Rect, over, r.Min, draw.Over)
	}
	w.x.PutAt(w.win, w.gc, out, r.Min)
}

// shine draws the edge of the disc with the next moment of the light, which is strongest at the chosen user.
func (w *window) shine() {
	if w.top == nil {
		return
	}
	age := time.Since(w.born).Seconds()
	power := 1.
	if age < .9 {
		power += 1.2 * (1 - age/.9) * (1 - age/.9)
	}
	turn, at := 0., slices.Index(w.spots(), w.who)
	if at >= 0 {
		turn, _ = w.circle().Sector(at)
	}
	weight := w.aim.Move(turn, at >= 0)
	w.light.Set(age+3, power, 1)
	clear(w.glow.Pix)
	w.light.Draw(w.glow, w.glow.Rect.Max.Div(2), &weight)
	for _, img := range w.sides {
		w.put(img)
	}
	w.x.Sync()
}

// put draws a part of the disc and of its light, together, so that no moment without the light can be seen.
func (w *window) put(img *image.RGBA) {
	draw.Draw(img, img.Rect, w.back, img.Rect.Min, draw.Src)
	draw.Draw(img, img.Rect, w.glow, img.Rect.Min.Sub(w.around.Rect.Min), draw.Over)
	draw.Draw(img, img.Rect, w.top, img.Rect.Min, draw.Over)
	out := img
	if img.Stride != 4*img.Rect.Dx() {
		out = image.NewRGBA(img.Rect)
		draw.Draw(out, out.Rect, img, img.Rect.Min, draw.Src)
	}
	w.x.PutAt(w.win, w.gc, out, img.Rect.Min)
}

// --- the circle ---

func (w *window) perPage() int { return wheel.PerPage(len(w.users) + 1) }

func (w *window) pages() int { return wheel.Pages(len(w.users) + 1) }

// spots are the people on this page. The last one of all is -1, for a name that is typed.
func (w *window) spots() []int {
	if len(w.users) == 0 {
		return nil // one name after another is typed
	}
	var all []int
	for i := range w.users {
		all = append(all, i)
	}
	all = append(all, -1)
	n := w.perPage()
	return all[min(w.page*n, len(all)):min((w.page+1)*n, len(all))]
}

func (w *window) circle() wheel.Page { return wheel.Page{Things: len(w.spots()), Turns: w.pages() > 1} }

// sectorAt finds the sector at a point, or -1.
func (w *window) sectorAt(p image.Point) int {
	mid := w.card.Min.Add(w.card.Size().Div(2))
	dx, dy := float64(p.X-mid.X), float64(p.Y-mid.Y)
	if d := math.Hypot(dx, dy); w.menu || d < inner || d > radius {
		return -1
	}
	return w.circle().At(dx, dy)
}

func (w *window) press(i int) {
	switch spots := w.spots(); {
	case i < len(spots):
		w.choose(spots[i])
	case i == wheel.On:
		w.turn(1)
	case i == wheel.Back:
		w.turn(-1)
	}
}

func (w *window) turn(by int) { w.page = (w.page + by + w.pages()) % w.pages() }

func (w *window) drawClock(img *image.RGBA) image.Rectangle {
	now := time.Now()
	w.minute = now.Minute()
	mid := (w.screen.Min.X + w.screen.Max.X) / 2
	y := max(w.screen.Min.Y+56, min(w.screen.Min.Y+w.screen.Dy()/5, w.card.Min.Y-reach-96)) // above the light
	w.paint.Thin.Center(img, now.Format("15:04"), mid, y, 92, w.screen.Dx(), w.paint.Text)
	w.paint.Thin.Center(img, now.Format("Monday, 2 January"), mid, y+74, 20, w.screen.Dx(), ui.Fade(w.paint.Text, 0xb0))
	return image.Rect(mid-260, y-70, mid+260, y+92)
}

func (w *window) drawCard(img *image.RGBA) {
	p, c := w.paint, w.card
	mid := c.Min.Add(c.Size().Div(2))
	ui.Disc(img, mid, radius, inner, p.Background, .86, .22)
	w.drawUsers(img, mid)

	name := "Log in"
	if w.who >= 0 {
		name = w.users[w.who].label()
	}
	p.Bold.Center(img, p.Bold.Clip(name, 20, 190), mid.X, mid.Y-50, 20, 200, p.Text)

	field := image.Rect(mid.X-112, mid.Y-20, mid.X+112, mid.Y+20)
	ui.RoundRect(img, field, 20, ui.Fade(p.Highlight, p.Highlight.A/2))
	inside := image.Rect(field.Min.X+18, field.Min.Y, field.Max.X-44, field.Max.Y)
	text, hidden := string(w.text), len(w.ask) == 0 || w.ask[0].style == askHidden
	if hidden {
		text = strings.Repeat("•", len([]rune(text)))
	}
	if text == "" {
		hint := "Password"
		if len(w.ask) > 0 {
			hint = strings.TrimSuffix(strings.TrimSpace(w.ask[0].text), ":")
		}
		if hint == "login" {
			hint = "User name"
		}
		if w.busy {
			hint = "…"
		}
		if w.ready {
			hint = "Log in"
			p.Spot(field, w.send) // a click does what Enter does
		}
		p.Thin.Left(img, p.Thin.Clip(hint, 15, inside.Dx()-10), inside.Min.X+8, mid.Y, 15, ui.Fade(p.Text, 0x70))
	}
	f := ui.NewField(text)
	f.Draw(img, p.Thin, inside, 17, p.Text, p.Accent)
	lang := w.x.LayoutName(w.group)
	if n := len(w.x.Layouts()); n > 1 && w.xkb != nil {
		r := image.Rect(field.Max.X-44, field.Min.Y+7, field.Max.X-7, field.Max.Y-7)
		if p.Spot(r, func() { w.xkb.Lock((w.group + 1) % n) }) {
			ui.RoundRect(img, r, 13, p.Highlight)
		}
	}
	p.Bold.Left(img, lang, field.Max.X-16-p.Bold.Width(lang, 12), mid.Y, 12, p.Accent)

	note, col := w.note, ui.Fade(p.Text, 0xb0)
	if w.bad {
		col = ui.Red
	}
	if w.caps {
		note, col = "Caps Lock is on", color.NRGBA{R: 0xff, G: 0xc1, B: 0x6b, A: 0xff}
	}
	if note == "" && w.demo {
		note = "A demo. Escape ends it"
		if w.small {
			note = "Ctrl and the wheel change the number of people"
		}
	}
	for i, l := range p.Thin.Wrap(note, 13, 180, 2) {
		p.Thin.Center(img, l, mid.X, mid.Y+46+18*i, 13, 190, col)
	}
}

// drawUsers puts the people around the middle.
func (w *window) drawUsers(img *image.RGBA, mid image.Point) {
	p, spots := w.paint, w.spots()
	for _, i := range w.circle().Sectors() {
		way := i >= wheel.On
		turn, wide := w.circle().Sector(i)
		c := mid.Add(wheel.Place(turn, orbit))
		chosen := !way && spots[i] == w.who
		if back := p.Highlight; i == w.hot || chosen {
			if i != w.hot {
				back.A /= 2
			}
			ui.Sector(img, mid, inner+2, radius-2, turn-wide/2, turn+wide/2, 4, back)
		}
		if way {
			p.Bold.Center(img, map[int]string{wheel.On: "›", wheel.Back: "‹"}[i], c.X, c.Y-2, 40, 60, p.Text)
			continue
		}
		name, letter := "Other", "+"
		if who := spots[i]; who >= 0 {
			name = w.users[who].label()
			letter = strings.ToUpper(string([]rune(name)[:1]))
			if pic := w.picture(w.users[who].name); pic != nil {
				at := image.Rect(c.X-facePx/2, c.Y-facePx/2-9, c.X+facePx/2, c.Y+facePx/2-9)
				draw.CatmullRom.Scale(img, at, pic, pic.Rect, draw.Over, nil)
				letter = ""
			}
		}
		w.halo(img, c.Sub(image.Pt(0, 9)), turn, chosen)
		text := ui.Fade(p.Text, 0xd8)
		if chosen {
			text = p.Text
		}
		p.Bold.Center(img, letter, c.X, c.Y-9, 25, facePx, text)
		p.Bold.Center(img, p.Bold.Clip(name, 13, 92), c.X, c.Y+facePx/2+11, 13, 96, text)
	}
}

// halo is a thin circle in the accent colour with a light that stands still.
func (w *window) halo(img *image.RGBA, mid image.Point, from float64, chosen bool) {
	const r, wide = facePx / 2, 13.
	strong := .5
	if chosen {
		strong = .95
	}
	colors := light.Around(light.Of(w.cfg.Theme))
	for y := -r - 30; y < r+30; y++ {
		for x := -r - 30; x < r+30; x++ {
			dx, dy := float64(x)+.5, float64(y)+.5
			d := math.Hypot(dx, dy) - r
			if d < -r/2 || d > 30 {
				continue
			}
			f := math.Exp(-d * d / (2 * wide * wide / 4))
			if d < 0 { // less of it inside, where the letter is
				f = .6 * math.Exp(-d*d/(2*4*4))
			}
			c := colors[int(256*(light.Turn(dx, dy)+from+1))%256]
			f *= .75 + .25*math.Sin(2*math.Pi*(2*light.Turn(dx, dy)+3*from))
			ui.Blend(img, mid.X+x, mid.Y+y, c, f*strong)
		}
	}
	line := w.paint.Accent
	if chosen {
		line = w.paint.Text
	}
	ui.Sector(img, mid, r-1, r+1, 0, 1, 0, line)
}

// picture is the round one that AccountsService keeps for a user, if there is one.
func (w *window) picture(name string) *image.RGBA {
	if img, known := w.faces[name]; known {
		return img
	}
	if w.faces == nil {
		w.faces = map[string]*image.RGBA{}
	}
	w.faces[name] = nil
	src, err := ui.ReadImage("/var/lib/AccountsService/icons/" + name)
	if err != nil {
		return nil
	}
	const px = 2 * facePx
	img := image.NewRGBA(image.Rect(0, 0, px, px))
	draw.CatmullRom.Scale(img, img.Rect, src, ui.Cover(src.Bounds(), img.Rect.Size()), draw.Src, nil)
	mask := image.NewRGBA(img.Rect)
	ui.RoundRect(mask, mask.Rect, px/2, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
	out := image.NewRGBA(img.Rect)
	draw.DrawMask(out, out.Rect, img, image.Point{}, mask, image.Point{}, draw.Src)
	w.faces[name] = out
	return out
}

// askPowers is also for each time the menu opens: what is allowed depends on who else is logged in.
func (w *window) askPowers() {
	w.p.Go(func() {
		list := powers()
		w.post(func() {
			if !slices.Equal(list, w.powers) {
				w.powers = list
				w.show(w.all, nil) // the menu has another size
				w.draw()
			}
		})
	})
}

// drawMenu has the session and the ways to turn the computer off, behind a button at the lower right. It returns
// the area that can change.
func (w *window) drawMenu(img *image.RGBA) image.Rectangle {
	p, s := w.paint, w.screen
	button := image.Rect(s.Max.X-24-chipH, s.Max.Y-24-chipH, s.Max.X-24, s.Max.Y-24)
	const row, gap, wide = 32, 13, 250
	high := 20 + row*(len(w.sessions)+len(w.powers))
	if len(w.powers) > 0 {
		high += gap
	}
	box := image.Rect(button.Max.X-wide, button.Min.Y-10-high, button.Max.X, button.Min.Y-10)
	if w.menu {
		p.Spot(w.all, func() { w.menu = false })
	}
	w.chip(img, button, "", false, func() {
		if w.menu = !w.menu; w.menu {
			w.askPowers()
		}
	})
	mid := button.Min.Add(button.Size().Div(2))
	for y := -5; y <= 5; y += 5 {
		ui.RoundRect(img, image.Rect(mid.X-8, mid.Y+y-1, mid.X+8, mid.Y+y+1), 1, p.Text)
	}
	if w.menu {
		p.Spot(box, func() {})
		ui.RoundRect(img, box, 12, color.NRGBA{R: 0x50, G: 0x50, B: 0x54, A: 0xff})
		ui.RoundRect(img, box.Inset(1), 11, p.Background)
		y := box.Min.Y + 10
		line := func(label string, on bool, do func()) {
			r := image.Rect(box.Min.X+6, y, box.Max.X-6, y+row)
			if p.Spot(r, do) {
				ui.RoundRect(img, r, 7, p.Highlight)
			}
			if on {
				ui.RoundRect(img, image.Rect(r.Min.X+2, r.Min.Y+8, r.Min.X+5, r.Max.Y-8), 1, p.Accent)
			}
			p.Bold.Left(img, p.Bold.Clip(label, 15, wide-46), r.Min.X+16, y+row/2, 15, p.Text)
			y += row
		}
		for i, one := range w.sessions {
			line(one.name, i == w.what, func() { w.what, w.menu = i, false })
		}
		if len(w.powers) > 0 {
			ui.RoundRect(img, image.Rect(box.Min.X+16, y+gap/2, box.Max.X-16, y+gap/2+1), 0, p.Highlight)
			y += gap
		}
		for _, one := range w.powers {
			label := one.label
			if w.sure == label {
				label += "? Click again"
			}
			line(label, false, func() { w.turnOff(one) })
		}
	}
	return box.Union(button)
}

func (w *window) chip(img *image.RGBA, r image.Rectangle, label string, on bool, do func()) {
	p := w.paint
	back, text := ui.Fade(p.Background, 0x90), ui.Fade(p.Text, 0xd0)
	if p.Spot(r, do) || on {
		back, text = ui.Fade(p.Background, 0xe0), p.Text
	}
	ui.RoundRect(img, r, 8, back)
	if on {
		ui.RoundRect(img, image.Rect(r.Min.X+12, r.Max.Y-3, r.Max.X-12, r.Max.Y-1), 1, p.Accent)
	}
	p.Bold.Center(img, label, (r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2, 15, r.Dx()-12, text)
}

func (w *window) turnOff(p power) {
	if p.method != "Suspend" && w.sure != p.label { // a second click is needed
		w.sure = p.label
		return
	}
	w.sure, w.menu = "", false
	if w.demo {
		w.say("Not in the demo", false)
		return
	}
	w.p.Go(func() {
		if err := p.run(); err != nil {
			w.post(func() { w.say(err.Error(), true); w.draw() })
		}
	})
}

// --- input ---

func (w *window) handle(ev xgb.Event) {
	switch e := ev.(type) {
	case ui.XkbEvent:
		if e.Kind == ui.XkbStateNotify && int(e.Group) != w.group {
			w.group = int(e.Group)
			w.draw()
		}
	case randr.ScreenChangeNotifyEvent:
		w.layout()
	case xproto.ExposeEvent:
		if e.Count == 0 {
			w.show(w.all, nil)
			w.draw()
		}
	case xproto.MotionNotifyEvent:
		w.used = time.Now()
		changed := w.paint.Point(e.EventX, e.EventY)
		if hot := w.sectorAt(image.Pt(int(e.EventX), int(e.EventY))); hot != w.hot {
			w.hot, changed = hot, true
		}
		if changed {
			w.draw()
		}
	case xproto.ButtonPressEvent:
		w.used = time.Now()
		at := image.Pt(int(e.EventX), int(e.EventY))
		if w.small {
			xproto.SetInputFocus(w.x.Conn, xproto.InputFocusPointerRoot, w.win, e.Time)
		}
		switch by := map[xproto.Button]int{4: -1, 5: 1}[e.Detail]; {
		case w.small && e.State&xproto.ModMaskControl != 0 && by != 0: // to see it with fewer and with more people
			w.more(-by)
			w.draw()
		case by != 0:
			w.turn(by)
			w.draw()
		case e.Detail == 1 && w.sectorAt(at) >= 0:
			w.sure = ""
			w.press(w.sectorAt(at))
			w.hot = w.sectorAt(at)
			w.draw()
		case e.Detail == 1:
			if was := w.sure; w.paint.Click(e.EventX, e.EventY) && w.sure == was || w.sure == was {
				w.sure = ""
			}
			w.draw()
		}
	case xproto.ClientMessageEvent:
		if w.small && e.Type == w.x.Atom("WM_PROTOCOLS") && e.Data.Data32[0] == uint32(w.x.Atom("WM_DELETE_WINDOW")) {
			os.Exit(0)
		}
	case xproto.KeyPressEvent:
		w.used = time.Now()
		w.key(e)
		w.draw()
	}
}

func (w *window) key(e xproto.KeyPressEvent) {
	k := w.x.Key(e)
	w.caps = e.State&xproto.ModMaskLock != 0
	w.sure = ""
	switch {
	case k.Sym == ui.KeyCapsLock: // Caps Lock changes with this press
		w.caps = !w.caps
	case k.Sym == ui.KeyEscape && w.menu:
		w.menu = false
	case k.Sym == ui.KeyEscape:
		if w.demo && !w.small {
			os.Exit(0)
		}
		w.wipe()
	case k.Sym == ui.KeyReturn:
		w.send()
	case k.Sym == ui.KeyDown, k.Sym == ui.KeyRight, k.Sym == ui.KeyTab, k.Sym == ui.KeyUp, k.Sym == ui.KeyLeft:
		if len(w.users) > 0 {
			n, step := len(w.users)+1, 1
			if k.Sym == ui.KeyUp || k.Sym == ui.KeyLeft {
				step = n - 1
			}
			w.choose((w.who+1+step)%n - 1)
		}
	case k.Sym == ui.KeyBackspace && k.Ctrl, k.Ctrl && k.Code == 30: // Ctrl+U
		w.wipe()
	case k.Sym == ui.KeyBackspace:
		if r := []rune(string(w.text)); len(r) > 0 {
			n := len(w.text) - len(string(r[len(r)-1]))
			clear(w.text[n:])
			w.text = w.text[:n]
		}
	case k.Text != 0 && !w.busy && len(w.text) < maxLen:
		w.text = append(w.text, string(k.Text)...)
	}
}

// more adds or takes away people in the demo.
func (w *window) more(by int) {
	n := len(w.users) + by
	if n < 1 || n > 40 {
		return
	}
	if by > 0 {
		w.users = append(w.users, somebody(len(w.users)))
	} else {
		w.users = w.users[:n]
		w.who = min(w.who, n-1)
	}
	w.page = max(w.who, 0) / w.perPage()
	w.hot = -1
	w.begin()
}

func somebody(i int) user {
	names := []string{"Anna", "Boris", "Clara", "Denys", "Emma", "Felix", "Greta", "Hugo", "Iris", "Jonas", "Klara", "Leo"}
	return user{name: names[i%len(names)]}
}
