package view

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"math"
	"path/filepath"
	"slices"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/fileops"
	"github.com/unra73d/x11-aura-go/internal/light"
	"github.com/unra73d/x11-aura-go/internal/pic"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const (
	winW, winH = 1180, 800
	headH      = 48
	stripH     = 88
	thumb      = 64
	gap        = 8
	margin     = 44 // around the picture, for the light
	reach      = 110
	pulse      = 80 * time.Millisecond

	// The light must not draw the eye away from the picture: it is dim, comes slowly and hardly moves.
	glow = .24
	calm = .16
	dawn = 600 * time.Millisecond

	awake = 15 * time.Second // the light then rests until something happens
	idle  = 2500 * time.Millisecond
)

type window struct {
	*ui.Paint
	x     *ui.X
	win   xproto.Window
	gc    xproto.Gcontext
	size  image.Point
	clip  *ui.Clipboard
	posts chan func()
	beat  *time.Timer // moves the light
	frame *time.Timer // moves a moving picture

	closed, full, bare bool // bare hides the controls on a full screen

	dir     string // empty when the files were given one by one
	list    []string
	cur     int
	ahead   int // the direction of the last step
	pic     *pic.Picture
	path    string // of the picture that is shown
	err     string
	ready   map[string]*pic.Picture
	loading map[string]bool
	thumbs  map[string]*image.RGBA
	making  int
	slide   int // how far the strip was moved by hand

	fit  bool
	zoom float64
	mid  [2]float64 // the point of the picture in the middle of the stage

	ring       light.Ring
	phase      float64
	last, born time.Time
	seen       time.Time
	said       string
	saidUntil  time.Time
	gone       []thrown

	pan       bool
	from      image.Point
	lastClick xproto.Timestamp

	below, above     *image.RGBA
	newBelow, redraw bool
}

type thrown struct {
	path string
	t    *fileops.Trashed
}

func newWindow(x *ui.X, t conf.Theme) *window {
	w := &window{x: x, posts: make(chan func(), 64), beat: time.NewTimer(time.Hour), frame: time.NewTimer(time.Hour), fit: true, zoom: 1, ahead: 1,
		ready: map[string]*pic.Picture{}, loading: map[string]bool{}, thumbs: map[string]*image.RGBA{}, ring: light.Ring{Out: reach}, seen: time.Now()}
	w.beat.Stop()
	w.frame.Stop()
	w.setTheme(t)
	w.win, w.gc = x.Window("aura-view", false, xproto.EventMaskExposure|xproto.EventMaskButtonPress|xproto.EventMaskButtonRelease|
		xproto.EventMaskPointerMotion|xproto.EventMaskLeaveWindow|xproto.EventMaskKeyPress|xproto.EventMaskStructureNotify|xproto.EventMaskPropertyChange)
	x.SetType(w.win, "NORMAL")
	x.Solid(w.win, w.Background)
	x.SetIcon(w.win, ui.LoadIcon(apps.FindIcon("aura-view", "", 48), 48))
	x.Set32(w.win, "WM_PROTOCOLS", xproto.AtomAtom, uint32(x.Atom("WM_DELETE_WINDOW")))
	s := x.PointerScreen()
	w.size = image.Pt(min(winW, s.Dx()-60), min(winH, s.Dy()-90))
	x.Move(w.win, image.Rectangle{Max: w.size})
	hints := make([]uint32, 18)
	hints[0] = 1<<3 | 1<<4
	hints[3], hints[4], hints[5], hints[6] = uint32(w.size.X), uint32(w.size.Y), 520, 360
	x.Set32(w.win, "WM_NORMAL_HINTS", xproto.AtomWmSizeHints, hints...)
	w.clip = ui.NewClipboard(x, w.win)
	xproto.MapWindow(x.Conn, w.win)
	return w
}

func (w *window) setTheme(t conf.Theme) {
	t.Background.A = 0xff
	w.Paint = ui.NewPaint(t)
	w.x.Solid(w.win, t.Background)
	w.newBelow, w.redraw = true, true
}

// --- which picture ---

func (w *window) show(i int) {
	w.redraw = true
	if len(w.list) == 0 {
		w.pic, w.path, w.cur, w.err, w.newBelow = nil, "", 0, "There are no pictures here", true
		w.x.SetStr(w.win, "_NET_WM_NAME", "UTF8_STRING", "Pictures")
		return
	}
	i = (i%len(w.list) + len(w.list)) % len(w.list)
	w.cur, w.slide = i, 0
	path := w.list[i]
	w.x.SetStr(w.win, "_NET_WM_NAME", "UTF8_STRING", filepath.Base(path))
	w.stir()
	if p := w.ready[path]; p != nil {
		w.put(path, p, nil)
	} else {
		w.load(path)
	}
}

func (w *window) load(path string) {
	if w.loading[path] {
		return
	}
	w.loading[path] = true
	go func() {
		p, err := pic.Load(path)
		w.posts <- func() {
			delete(w.loading, path)
			if len(w.list) > 0 && w.list[w.cur] == path {
				w.put(path, p, err)
			} else if err == nil && w.next() == path {
				w.ready[path] = p
			}
		}
	}()
}

func (w *window) next() string {
	if n := len(w.list); n > 1 {
		return w.list[(w.cur+w.ahead+n)%n]
	}
	return ""
}

// put shows a picture that is ready, and prepares the next one.
func (w *window) put(path string, p *pic.Picture, err error) {
	w.frame.Stop()
	w.pic, w.path, w.err = p, path, ""
	if err != nil {
		w.pic, w.err = nil, "This picture cannot be shown: "+err.Error()
	} else {
		w.ring.Edge = light.EdgeOf(p.Small())
		if p.Moves() {
			w.frame.Reset(p.Step())
		}
	}
	w.fit, w.born = true, time.Now()
	w.newBelow, w.redraw = true, true
	next := w.next()
	for k := range w.ready {
		if k != next {
			delete(w.ready, k)
		}
	}
	if next != "" && w.ready[next] == nil {
		w.load(next)
	}
}

func (w *window) step() {
	if w.pic != nil && w.pic.Moves() {
		w.frame.Reset(w.pic.Step())
		w.newBelow, w.redraw = true, true
	}
}

func (w *window) move(by int) {
	if len(w.list) == 0 {
		return
	}
	w.ahead = by
	if w.dir != "" { // there may be new files
		at := w.list[w.cur]
		if l := pictures(w.dir, ""); slices.Contains(l, at) {
			w.list, w.cur = l, slices.Index(l, at)
		}
	}
	w.show(w.cur + by)
}

func (w *window) trash() {
	if w.pic == nil && w.err == "" || len(w.list) == 0 || w.path != w.list[w.cur] {
		return // it must be the one on the screen
	}
	path := w.path
	t, err := fileops.Trash(path)
	if err != nil {
		w.say("Not deleted: " + err.Error())
		return
	}
	w.gone = append(w.gone, thrown{path, t})
	w.list = slices.Delete(slices.Clone(w.list), w.cur, w.cur+1)
	w.show(min(w.cur, max(0, len(w.list)-1)))
	w.say("Moved to the trash. Ctrl+Z brings it back")
}

func (w *window) undo() {
	n := len(w.gone)
	if n == 0 {
		return
	}
	g := w.gone[n-1]
	if err := g.t.Restore(); err != nil {
		w.say("Not restored: " + err.Error())
		return
	}
	w.gone = w.gone[:n-1]
	i := 0
	for i < len(w.list) && fileops.Natural(w.list[i], g.path) < 0 {
		i++
	}
	w.list = slices.Insert(w.list, i, g.path)
	w.show(i)
	w.say("It is back")
}

func (w *window) copy() {
	if w.pic == nil {
		return
	}
	img, path := w.pic.Whole(), w.path
	w.say("Copying…")
	go func() {
		var b bytes.Buffer
		enc := png.Encoder{CompressionLevel: png.BestSpeed}
		err := enc.Encode(&b, img)
		w.posts <- func() {
			if err != nil || !w.clip.Own(map[string][]byte{"image/png": b.Bytes(), "text/uri-list": ui.URIList([]string{path})}, 0) {
				w.say("Not copied")
				return
			}
			w.say("Copied")
		}
	}()
}

func (w *window) turn(right bool) {
	if w.pic == nil {
		return
	}
	w.pic.Turn(right)
	w.ring.Edge = light.EdgeOf(w.pic.Small())
	w.fit = true
	w.newBelow, w.redraw = true, true
}

func (w *window) say(s string) {
	w.said, w.saidUntil, w.redraw = s, time.Now().Add(4*time.Second), true
	w.stir()
}

func (w *window) fullScreen() {
	w.x.Ask(w.win, "_NET_WM_STATE", 2, uint32(w.x.Atom("_NET_WM_STATE_FULLSCREEN")), 0, 1)
}

// --- where it is ---

// stage is the part of the window for the picture.
func (w *window) stage() image.Rectangle {
	r := image.Rectangle{Max: w.size}
	if !w.full {
		r.Min.Y += headH
		r.Max.Y -= stripH
	}
	return r
}

func (w *window) fitZoom() float64 {
	s := w.stage()
	if !w.full {
		s = s.Inset(margin)
	}
	k := min(float64(s.Dx())/float64(w.pic.Size.X), float64(s.Dy())/float64(w.pic.Size.Y))
	if !w.pic.Vector {
		k = min(k, 1)
	}
	return max(k, .001)
}

// place is where the picture is, also outside of the stage.
func (w *window) place() image.Rectangle {
	if w.pic == nil {
		return image.Rectangle{}
	}
	s := w.stage()
	if w.fit {
		w.zoom = w.fitZoom()
		w.mid = [2]float64{float64(w.pic.Size.X) / 2, float64(w.pic.Size.Y) / 2}
	}
	long := func(n, room, i int) (from, size int) {
		size = max(1, int(float64(n)*w.zoom+.5))
		if size <= room {
			w.mid[i] = float64(n) / 2
			return (room - size) / 2, size
		}
		half := float64(room) / 2 / w.zoom
		w.mid[i] = min(max(w.mid[i], half), float64(n)-half)
		return int(math.Round(float64(room)/2 - w.mid[i]*w.zoom)), size
	}
	x, dx := long(w.pic.Size.X, s.Dx(), 0)
	y, dy := long(w.pic.Size.Y, s.Dy(), 1)
	return image.Rect(x, y, x+dx, y+dy).Add(s.Min)
}

// zoomTo changes the size and keeps the point under p where it is.
func (w *window) zoomTo(z float64, p image.Point) {
	if w.pic == nil {
		return
	}
	r, s := w.place(), w.stage()
	z = min(max(z, min(.05, w.fitZoom())), 32)
	c := s.Min.Add(s.Size().Div(2))
	qx, qy := float64(p.X-r.Min.X)/w.zoom, float64(p.Y-r.Min.Y)/w.zoom
	w.mid = [2]float64{qx + float64(c.X-p.X)/z, qy + float64(c.Y-p.Y)/z}
	w.zoom, w.fit = z, false
	w.newBelow, w.redraw = true, true
}

func (w *window) center() image.Point { s := w.stage(); return s.Min.Add(s.Size().Div(2)) }

// whole switches between the full size and the whole picture.
func (w *window) whole(p image.Point) {
	if w.pic == nil {
		return
	}
	if !w.fit {
		w.fit = true
	} else {
		w.zoomTo(1, p)
	}
	w.newBelow, w.redraw = true, true
}

// --- input ---

// stir wakes the light, and the controls on a full screen.
func (w *window) stir() {
	now := time.Now()
	if now.Sub(w.seen) > awake || w.last.IsZero() {
		w.last = now
	}
	w.seen = now
	if w.bare {
		w.bare, w.redraw = false, true
	}
	w.beat.Reset(pulse)
}

func (w *window) handle(ev xgb.Event) {
	if w.clip.Handle(ev) {
		return
	}
	switch e := ev.(type) {
	case xproto.ExposeEvent:
		w.redraw = true
	case xproto.ConfigureNotifyEvent:
		if s := image.Pt(int(e.Width), int(e.Height)); s != w.size {
			w.size, w.newBelow, w.redraw = s, true, true
		}
	case xproto.PropertyNotifyEvent:
		if e.Atom == w.x.Atom("_NET_WM_STATE") {
			if f := w.x.HasAtom(w.win, "_NET_WM_STATE", "_NET_WM_STATE_FULLSCREEN"); f != w.full {
				w.full, w.newBelow, w.redraw = f, true, true
				w.stir()
			}
		}
	case xproto.ClientMessageEvent:
		if e.Type == w.x.Atom("WM_PROTOCOLS") && e.Data.Data32[0] == uint32(w.x.Atom("WM_DELETE_WINDOW")) {
			w.closed = true
		}
	case xproto.MotionNotifyEvent:
		w.stir()
		p := image.Pt(int(e.EventX), int(e.EventY))
		if w.pan {
			d := p.Sub(w.from)
			w.from = p
			w.mid[0] -= float64(d.X) / w.zoom
			w.mid[1] -= float64(d.Y) / w.zoom
			w.newBelow, w.redraw = true, true
		} else if w.Point(e.EventX, e.EventY) {
			w.redraw = true
		}
	case xproto.LeaveNotifyEvent:
		if w.Leave() {
			w.redraw = true
		}
	case xproto.ButtonReleaseEvent:
		if e.Detail == 1 {
			w.pan = false
		}
	case xproto.ButtonPressEvent:
		w.stir()
		w.button(e)
	case xproto.KeyPressEvent:
		w.stir()
		w.key(w.x.Key(e))
	}
}

func (w *window) button(e xproto.ButtonPressEvent) {
	p := image.Pt(int(e.EventX), int(e.EventY))
	onStrip := p.Y >= w.size.Y-stripH && !w.bare
	switch e.Detail {
	case 1:
		if w.Click(e.EventX, e.EventY) || !p.In(w.stage()) {
			w.lastClick = 0
			return
		}
		if w.lastClick != 0 && e.Time-w.lastClick < ui.DoubleClick {
			w.lastClick = 0
			w.whole(p)
			return
		}
		w.lastClick = e.Time
		w.pan, w.from = !w.fit, p
	case 4, 5:
		up := e.Detail == 4
		if onStrip {
			w.slide += map[bool]int{true: -2, false: 2}[up] * (thumb + gap)
			w.redraw = true
			return
		}
		w.zoomTo(w.zoom*map[bool]float64{true: 1.2, false: 1 / 1.2}[up], p)
	case 8:
		w.move(-1)
	case 9:
		w.move(1)
	}
}

func (w *window) key(k ui.Key) {
	is := func(r rune) bool { return ui.Rune(k.Sym) == r || k.Other == r } // in both layouts
	switch {
	case k.Ctrl && is('c'):
		w.copy()
	case k.Ctrl && is('z'):
		w.undo()
	case k.Ctrl && (is('q') || is('w')):
		w.closed = true
	case k.Ctrl:
	case k.Sym == ui.KeyEscape:
		if w.full {
			w.fullScreen()
		} else {
			w.closed = true
		}
	case k.Sym == ui.KeyRight, k.Sym == ui.KeyDown, k.Sym == ui.KeyPageDown, k.Text == ' ':
		w.move(1)
	case k.Sym == ui.KeyLeft, k.Sym == ui.KeyUp, k.Sym == ui.KeyPageUp, k.Sym == ui.KeyBackspace:
		w.move(-1)
	case k.Sym == ui.KeyHome:
		w.show(0)
	case k.Sym == ui.KeyEnd:
		w.show(len(w.list) - 1)
	case k.Sym == ui.KeyDelete:
		w.trash()
	case k.Sym == ui.KeyReturn, k.Sym == keyF11, is('f'):
		w.fullScreen()
	case k.Text == '+', k.Text == '=':
		w.zoomTo(w.zoom*1.2, w.center())
	case k.Text == '-':
		w.zoomTo(w.zoom/1.2, w.center())
	case k.Text == '1':
		w.zoomTo(1, w.center())
	case k.Text == '0':
		w.fit, w.newBelow, w.redraw = true, true, true
	case is('r'):
		w.turn(true)
	case is('R'):
		w.turn(false)
	}
}

const keyF11 = 0xffc8

func (w *window) info() string {
	if w.pic == nil {
		return ""
	}
	return fmt.Sprintf("%d of %d   ·   %d × %d   ·   %.0f %%", w.cur+1, len(w.list), w.pic.Size.X, w.pic.Size.Y, w.zoom*100)
}
