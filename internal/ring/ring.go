package ring

import (
	"cmp"
	"fmt"
	"image"
	"log"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/part"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"github.com/unra73d/x11-aura-go/internal/wheel"
)

const (
	radius = 300
	still  = 34 // nearer to the middle than this nothing is chosen
	iconPx = 64

	tap    = 250 * time.Millisecond // let go sooner without a choice, and the ring stays for a click
	linger = 250 * time.Millisecond // on a sign, before it turns the page: a quick move only passes it
	again  = 800 * time.Millisecond // staying there goes on, slowly
)

// thing is what can be chosen.
type thing struct {
	name string
	icon *image.RGBA
	app  *apps.App
	win  xproto.Window // or 0 for a program that does not run
}

type page struct {
	name   string
	things []*thing // at most as many as fit in the circle
}

type ring struct {
	p    *part.Part
	x    *ui.X
	cfg  *Config
	win  xproto.Window
	gc   xproto.Gcontext
	tick *time.Ticker

	bold, thin *ui.Fonts
	mods       uint16
	code       xproto.Keycode
	icons      map[string]*image.RGBA

	open   bool
	sticky bool // a click chooses, and not letting go of the keys
	born   time.Time
	up     xproto.Timestamp // when the hotkey was last let go
	pages  []page
	page   int
	at     int         // the chosen one, or -1
	hot    int         // the sign for another page under the pointer, or -1
	since  time.Time   // when the pointer came there
	last   image.Point // the pointer, seen from the middle
	dial   wheel.Dial
	stale  bool // the face has to be drawn again
}

func newRing(p *part.Part, x *ui.X) *ring {
	r := &ring{p: p, x: x, icons: map[string]*image.RGBA{}, at: -1, hot: -1}
	r.win, r.gc = x.Window("aura-ring", true, xproto.EventMaskExposure)
	x.SetType(r.win, "DIALOG")
	return r
}

func (r *ring) apply(cfg *Config) {
	r.close()
	r.cfg = cfg
	r.icons = map[string]*image.RGBA{}
	r.bold, r.thin = ui.OpenFonts(cfg.Font, true), ui.OpenFonts(cfg.Font, false)
	r.dial = wheel.Dial{}
	r.grab()
	r.read() // the icons, so that the first time is as quick as the others
}

func (r *ring) grab() {
	r.x.UngrabAll()
	r.mods, r.code = 0, 0
	if r.cfg.Key == "none" {
		return
	}
	m, sym, _ := ui.ParseHotkey(r.cfg.Key)
	r.mods, r.code = m, r.x.Code(sym)
	if err := r.x.Grab(r.mods, r.code); err != nil {
		log.Printf("key %s: %v", r.cfg.Key, err)
	}
	r.x.Sync()
}

// --- what is in it ---

// favourites are the programs of the dock, in its order, so each one always has the same place.
func favourites() (list []*apps.App, icons map[string]string) {
	icons = map[string]string{}
	conf.Load(conf.Path("dock"), func(k, v string) error {
		if id, ok := strings.CutPrefix(k, "icon."); ok {
			icons[id] = conf.Expand(v)
		}
		if k == "item" {
			if a := apps.Find(v); a != nil {
				list = append(list, a)
			}
		}
		return nil
	})
	return list, icons
}

func (r *ring) icon(a *apps.App, name string) *image.RGBA {
	if r.icons[a.ID] == nil {
		img := ui.LoadIcon(apps.FindIcon(cmp.Or(name, a.Icon), r.cfg.IconTheme, iconPx), iconPx)
		if img == nil {
			img = ui.LetterIcon(r.bold, a.Name, iconPx)
		}
		r.icons[a.ID] = img
	}
	return r.icons[a.ID]
}

func (r *ring) read() {
	list, icons := favourites()
	var fixed, open []*thing
	byID := map[string]*thing{}
	for _, a := range list {
		t := &thing{name: a.Local, app: a, icon: r.icon(a, icons[a.ID])}
		fixed = append(fixed, t)
		byID[a.ID] = t
	}
	known := map[string]*apps.App{}
	for _, v := range slices.Backward(r.x.Prop32(r.x.Root, "_NET_CLIENT_LIST_STACKING")) {
		w := xproto.Window(v)
		if r.x.Skip(w) {
			continue
		}
		instance, class := r.x.Class(w)
		key := instance + "\x00" + class
		a, ok := known[key]
		if !ok {
			a = apps.ForWindow(instance, class)
			known[key] = a
		}
		t := &thing{name: cmp.Or(r.x.Title(w), class), win: w, app: a}
		if a != nil {
			t.icon = r.icon(a, icons[a.ID])
			if f := byID[a.ID]; f != nil && f.win == 0 { // the one that was used last
				f.win = w
			}
		} else if t.icon = r.x.WindowIcon(w, iconPx); t.icon == nil {
			t.icon = ui.LetterIcon(r.bold, t.name, iconPx)
		}
		open = append(open, t)
	}
	r.pages = pages(fixed, open)
}

// pages has the programs first, so that each one always has the same place.
func pages(fixed, open []*thing) (list []page) {
	n := wheel.PerPage(len(fixed) + len(open))
	if len(fixed) > 0 && len(open) > 0 {
		n = wheel.PerPage(wheel.Slots + 1) // the signs for the other page need room
	}
	for p := range slices.Chunk(fixed, n) {
		list = append(list, page{"Favourites", p})
	}
	for p := range slices.Chunk(open, n) {
		list = append(list, page{"Windows", p})
	}
	return list
}

func (r *ring) sectors() wheel.Page {
	return wheel.Page{Things: len(r.pages[r.page].things), Turns: len(r.pages) > 1}
}

// look finds what is in the direction of the pointer.
func (r *ring) look() (at, hot int) {
	dx, dy := float64(r.last.X), float64(r.last.Y)
	if math.Hypot(dx, dy) < still {
		return -1, -1
	}
	if i := r.sectors().At(dx, dy); i >= wheel.On {
		return -1, i
	} else {
		return i, -1
	}
}

// --- opening and choosing ---

func (r *ring) show(t xproto.Timestamp, sticky bool) {
	if r.open {
		return
	}
	r.read()
	if len(r.pages) == 0 {
		return
	}
	k, err := xproto.GrabKeyboard(r.x.Conn, false, r.x.Root, t, xproto.GrabModeAsync, xproto.GrabModeAsync).Reply()
	if err != nil || k.Status != xproto.GrabStatusSuccess {
		return // a menu of another program is open
	}
	r.open, r.sticky, r.born = true, sticky, time.Now()
	r.page, r.at, r.hot, r.last = 0, -1, -1, image.Point{}

	at := image.Point{}
	if q, err := xproto.QueryPointer(r.x.Conn, r.x.Root).Reply(); err == nil {
		at = image.Pt(int(q.RootX), int(q.RootY))
	}
	s := r.x.PointerScreen()
	r.dial.Fit(r.cfg.Theme, s, radius)
	far := int(r.dial.Radius) + 20
	c := image.Pt(min(max(at.X, s.Min.X+far), s.Max.X-far), min(max(at.Y, s.Min.Y+far), s.Max.Y-far))
	if c != at { // the direction counts from the middle
		xproto.WarpPointer(r.x.Conn, 0, r.x.Root, 0, 0, 0, 0, int16(c.X), int16(c.Y))
	}
	from := c.Sub(image.Pt(r.dial.Mid, r.dial.Mid))
	r.x.Move(r.win, image.Rectangle{Min: from, Max: from.Add(image.Pt(r.dial.Side, r.dial.Side))})
	r.dial.Open(r.x, r.win)
	r.x.Raise(r.win)
	r.draw()
	xproto.GrabPointer(r.x.Conn, false, r.win, xproto.EventMaskButtonPress|xproto.EventMaskPointerMotion,
		xproto.GrabModeAsync, xproto.GrabModeAsync, 0, 0, t).Reply()
}

func (r *ring) close() {
	if !r.open {
		return
	}
	r.open = false
	r.tick.Stop()
	xproto.UngrabKeyboard(r.x.Conn, 0)
	xproto.UngrabPointer(r.x.Conn, 0)
	xproto.UnmapWindow(r.x.Conn, r.win)
	r.x.Sync()
}

// released reports whether the keys that hold the ring open are up.
func (r *ring) released() bool {
	p, err := xproto.QueryPointer(r.x.Conn, r.x.Root).Reply()
	return err != nil || p.Mask&r.mods == 0
}

func (r *ring) chosen() *thing {
	if t := r.pages[r.page].things; r.at >= 0 && r.at < len(t) {
		return t[r.at]
	}
	return nil
}

func (r *ring) choose(t xproto.Timestamp) {
	c := r.chosen()
	r.close()
	switch {
	case c == nil:
	case c.win != 0:
		active := uint32(0)
		if v := r.x.Prop32(r.x.Root, "_NET_ACTIVE_WINDOW"); len(v) > 0 {
			active = v[0]
		}
		r.x.Ask(c.win, "_NET_ACTIVE_WINDOW", 2, uint32(t), active)
		r.x.Sync()
	default:
		if err := c.app.Launch(); err != nil {
			log.Print(err)
		}
	}
}

func (r *ring) turn(by int) {
	n := len(r.pages)
	r.page = ((r.page+by)%n + n) % n
	r.since = time.Now().Add(again)
	r.at, r.hot = r.look() // the sectors of another page can be wider
	r.draw()
}

// press turns the page at one of the signs.
func (r *ring) press() {
	if r.hot == wheel.On {
		r.turn(1)
	} else {
		r.turn(-1)
	}
}

func (r *ring) point(x, y int16) {
	r.last = image.Pt(int(x)-r.dial.Mid, int(y)-r.dial.Mid)
	at, hot := r.look()
	if at == r.at && hot == r.hot {
		return
	}
	if hot != r.hot {
		r.since = time.Now().Add(linger)
	}
	r.at, r.hot = at, hot
	r.draw()
}

// --- drawing ---

func (r *ring) draw() {
	r.stale = true
	r.tick.Reset(wheel.FrameTime)
	if !r.dial.Busy() {
		r.frame()
	}
}

func (r *ring) drawFace() {
	d := &r.dial
	d.Clear()
	p, sectors := r.pages[r.page], r.sectors()
	for _, i := range sectors.Sectors() {
		turn, wide := sectors.Sector(i)
		if i == r.at || i == r.hot {
			d.Mark(turn, wide)
		}
		if i >= wheel.On {
			d.Turner(r.bold, i, turn)
			continue
		}
		t := p.things[i]
		at := d.Thing(r.bold, turn, t.icon, false, t.name)
		if t.win != 0 && p.name == "Favourites" { // it runs
			c := image.Pt(at.Max.X+4, at.Min.Y+2)
			ui.RoundRect(d.Face, image.Rect(c.X-4, c.Y-4, c.X+4, c.Y+4), 4, r.cfg.Accent)
		}
	}

	name, hint := p.name, ""
	if n := len(r.pages); n > 1 {
		hint = fmt.Sprintf("%d of %d", r.page+1, n)
	}
	if r.hot >= 0 {
		name = map[int]string{wheel.On: "Next page", wheel.Back: "Previous page"}[r.hot]
	}
	if t := r.chosen(); t != nil {
		name, hint = t.name, p.name
	}
	px := d.Px(24)
	lines := r.bold.Wrap(name, px, d.Px(270), 3)
	y := d.Mid - (len(lines)-1)*(px+6)/2 - d.Px(8)
	for i, l := range lines {
		r.bold.Center(d.Face, l, d.Mid, y+i*(px+6), px, d.Px(280), r.cfg.Text)
	}
	r.thin.Center(d.Face, hint, d.Mid, y+len(lines)*(px+6), d.Px(17), d.Px(240), d.Dim())
}

// frame draws the next moment. The light is strongest where the mouse points.
func (r *ring) frame() {
	if !r.open {
		return
	}
	if r.hot >= 0 && time.Now().After(r.since) {
		r.press()
	}
	fresh := r.stale
	if fresh {
		r.stale = false
		r.drawFace()
	}
	toward := max(r.at, r.hot)
	turn := 0.
	if toward >= 0 {
		turn, _ = r.sectors().Sector(toward)
	}
	if !r.dial.Show(r.x, r.win, r.gc, turn, toward >= 0, fresh) && r.hot < 0 {
		r.tick.Stop()
	}
}

// --- input ---

func (r *ring) key(e xproto.KeyPressEvent) {
	k := r.x.Key(e)
	n := len(r.pages[r.page].things)
	switch {
	case k.Sym == ui.KeyEscape:
		r.close()
		return
	case k.Sym == ui.KeyReturn:
		r.choose(e.Time)
		return
	case e.Detail >= 10 && int(e.Detail) < 10+n: // the digits, in any layout
		r.at, r.hot = int(e.Detail)-10, -1
		r.choose(e.Time)
		return
	case k.Sym == ui.KeyTab && k.Shift, k.Sym == ui.KeyUp:
		r.turn(-1)
	case e.Detail == r.code && e.Time == r.up: // the keyboard repeats a key that is held
		return
	case k.Sym == ui.KeyTab, k.Sym == ui.KeyDown, e.Detail == r.code:
		r.turn(1)
	case k.Sym == ui.KeyRight:
		r.at, r.hot = (r.at+1)%n, -1
	case k.Sym == ui.KeyLeft:
		r.at, r.hot = (max(r.at, 0)+n-1)%n, -1
	default:
		return
	}
	r.draw()
}

func (r *ring) handle(ev xgb.Event) {
	switch e := ev.(type) {
	case xproto.KeyPressEvent:
		if r.open {
			r.key(e)
		} else {
			r.show(e.Time, false)
		}
	case xproto.KeyReleaseEvent:
		if e.Detail == r.code {
			r.up = e.Time
		}
		if !r.open || r.sticky || !r.released() {
			return
		}
		if r.chosen() == nil && time.Since(r.born) < tap {
			r.sticky = true
			return
		}
		r.choose(e.Time)
	case xproto.MotionNotifyEvent:
		if r.open {
			r.point(e.EventX, e.EventY)
		}
	case xproto.ButtonPressEvent:
		switch {
		case !r.open:
		case e.Detail == 4:
			r.turn(-1)
		case e.Detail == 5:
			r.turn(1)
		case e.Detail == 1 && r.hot >= 0:
			r.press()
		case e.Detail == 1:
			r.choose(e.Time)
		default:
			r.close()
		}
	case xproto.MappingNotifyEvent:
		if e.Request != xproto.MappingPointer && !r.open {
			r.grab()
		}
	}
}
