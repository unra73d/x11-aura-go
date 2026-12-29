package dock

import (
	"fmt"
	"image"
	"image/color"
	"log"
	"os"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/composite"
	"github.com/jezek/xgb/randr"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/part"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"golang.org/x/image/draw"
)

// Item is one slot: an app, a widget (clock, battery, keyboard, wifi, volume), or a tray icon.
type Item struct {
	id     string // the name in the config
	widget string
	app    *apps.App
	tray   *trayIcon
	name   string
	icon   *image.RGBA
	pinned bool
	class  string // for unpinned apps with no .desktop file
	wins   []xproto.Window
	urgent bool
}

type client struct {
	instance, class string
	skip, urgent    bool
}

type Dock struct {
	p    *part.Part
	x    *ui.X
	xkb  *ui.Xkb
	xi   *ui.XInput
	cfg  *Config
	path string

	win, edge, tip, menuWin xproto.Window
	gc, tipGC, menuGC       xproto.Gcontext
	screen                  image.Rectangle
	w, h                    int
	fonts, thin             *ui.Fonts // bold and regular

	items   []*Item
	clients map[xproto.Window]*client
	order   []xproto.Window
	stack   []xproto.Window
	active  xproto.Window

	shown bool
	rect  image.Rectangle // where the dock is
	other *Config         // for the dock: the panel, if there is one
	drag  *drag

	previewWin   xproto.Window
	previewGC    xproto.Gcontext
	hasComposite bool
	preview      *preview
	previewWant  *Item
	thumbs       map[xproto.Window]*image.RGBA

	hover     int
	group     int
	lastWheel time.Time
	menu      *Menu // nil when closed

	wifi     wifiState
	wifiSeen wifiLook
	volume   volumeState
	tray     *Tray // nil when it is off or not ready
	trayBusy bool
	trayTry  int
	posts    chan func() // results of background work

	showT, hideT, tickT, wifiT, volumeT, previewT *time.Timer
}

func newTimer() *time.Timer { t := time.NewTimer(time.Hour); t.Stop(); return t }

func newDock(p *part.Part, cfg *Config, path string) (*Dock, error) {
	x, err := p.Open()
	if err != nil {
		return nil, err
	}
	c := x.Conn
	d := &Dock{p: p, x: x, cfg: cfg, path: path, hover: -1,
		clients: map[xproto.Window]*client{}, showT: newTimer(), hideT: newTimer(), tickT: newTimer(), wifiT: newTimer(),
		volumeT: newTimer(), previewT: newTimer(), thumbs: map[xproto.Window]*image.RGBA{}, posts: make(chan func())}
	if d.xkb, err = ui.NewXkb(c); err != nil {
		log.Print("keyboard widget disabled: ", err)
	}
	if d.xi, err = ui.NewXInput(x); err != nil {
		log.Print("wheel direction disabled: ", err)
	}
	if x.HasRandr {
		randr.SelectInput(c, x.Root, randr.NotifyMaskScreenChange)
	}
	xproto.ChangeWindowAttributes(c, x.Root, xproto.CwEventMask,
		[]uint32{xproto.EventMaskPropertyChange | xproto.EventMaskStructureNotify})

	d.win, d.gc = x.Window("aura-dock", false, xproto.EventMaskExposure|xproto.EventMaskEnterWindow|xproto.EventMaskLeaveWindow|
		xproto.EventMaskPointerMotion|xproto.EventMaskButtonPress|xproto.EventMaskButtonRelease)
	d.tip, d.tipGC = x.Window("aura-dock", true, 0)
	d.menuWin, d.menuGC = x.Window("aura-dock", true, xproto.EventMaskExposure)
	d.previewWin, d.previewGC = x.Window("aura-dock", true, xproto.EventMaskExposure|xproto.EventMaskEnterWindow|
		xproto.EventMaskLeaveWindow|xproto.EventMaskPointerMotion|xproto.EventMaskButtonPress)
	if ui.Extension(c, "Composite") == nil {
		v, err := composite.QueryVersion(c, 0, 4).Reply()
		d.hasComposite = err == nil && (v.MajorVersion > 0 || v.MinorVersion >= 2)
	}
	d.edge, _ = xproto.NewWindowId(c)
	xproto.CreateWindow(c, 0, d.edge, x.Root, 0, 0, 1, 1, 0, xproto.WindowClassInputOnly, 0,
		xproto.CwOverrideRedirect|xproto.CwEventMask,
		[]uint32{1, xproto.EventMaskEnterWindow | xproto.EventMaskLeaveWindow})

	x.SetType(d.win, "DOCK")
	x.SetType(d.tip, "TOOLTIP")
	x.SetType(d.menuWin, "POPUP_MENU")
	x.SetType(d.previewWin, "TOOLTIP")
	d.x.Set32(d.win, "WM_HINTS", xproto.AtomWmHints, 1, 0, 0, 0, 0, 0, 0, 0, 0) // never takes focus
	d.apply()
	return d, nil
}

// apply builds everything that depends on the config.
func (d *Dock) apply() {
	d.fonts, d.thin = ui.OpenFonts(d.cfg.Font, true), ui.OpenFonts(d.cfg.Font, false)
	d.items = nil
	apps.ForgetIcons()
	d.other = nil
	if d.cfg.Panel {
		if d.cfg.MenuButton {
			d.items = append(d.items, &Item{widget: "menu", pinned: true})
		}
		if d.cfg.Title {
			d.items = append(d.items, &Item{widget: "title", pinned: true})
		}
	} else {
		d.other = usedPanel()
	}
	for _, s := range d.cfg.Items {
		if d.other != nil && FindWidget(s) != nil && slices.Contains(d.other.Items, s) {
			continue
		}
		it := &Item{id: s, pinned: true}
		if FindWidget(s) != nil {
			it.widget = s
		} else {
			it.app = apps.Find(s)
			if it.app == nil {
				log.Printf("item %q: no such .desktop file", s)
				continue
			}
			it.name = it.app.Name
			it.icon = d.appIcon(it.app, 0)
		}
		d.items = append(d.items, it)
	}
	if d.xkb != nil {
		d.group = d.xkb.Group()
	}
	d.syncVolume()
	d.setupTray()
	d.readClients()
	d.readActive()
	d.hide()
	if !d.cfg.Autohide {
		d.show()
	}
	debug.FreeOSMemory()
}

func (d *Dock) appIcon(a *apps.App, w xproto.Window) *image.RGBA {
	name := a.Icon
	if o := d.cfg.Icons[a.ID]; o != "" {
		name = o
	}
	if img := ui.LoadIcon(apps.FindIcon(name, d.cfg.IconTheme, d.cfg.IconSize), d.cfg.IconSize); img != nil {
		return img
	}
	if w != 0 {
		if img := d.x.WindowIcon(w, d.cfg.IconSize); img != nil {
			return img
		}
	}
	return ui.LetterIcon(d.fonts, a.Name, d.cfg.IconSize)
}

// --- windows ---

func (d *Dock) readClients() {
	d.stack = nil
	for _, v := range d.x.Prop32(d.x.Root, "_NET_CLIENT_LIST_STACKING") {
		d.stack = append(d.stack, xproto.Window(v))
	}
	d.order = nil
	seen := map[xproto.Window]bool{}
	for _, v := range d.x.Prop32(d.x.Root, "_NET_CLIENT_LIST") {
		w := xproto.Window(v)
		if w == d.win {
			continue
		}
		seen[w] = true
		d.order = append(d.order, w)
		if d.clients[w] == nil {
			xproto.ChangeWindowAttributes(d.x.Conn, w, xproto.CwEventMask, []uint32{xproto.EventMaskPropertyChange})
			d.readClient(w)
		}
	}
	for w := range d.clients {
		if !seen[w] {
			delete(d.clients, w)
		}
	}
	d.assign()
	d.syncPreview()
}

func (d *Dock) readClient(w xproto.Window) {
	in, cl := d.x.Class(w)
	d.clients[w] = &client{in, cl, d.x.Skip(w), d.x.Urgent(w)}
}

func (d *Dock) readActive() {
	d.active = 0
	if v := d.x.Prop32(d.x.Root, "_NET_ACTIVE_WINDOW"); len(v) > 0 {
		d.active = xproto.Window(v[0])
	}
}

// assign gives every window to a pinned app, or to a temporary item.
func (d *Dock) assign() {
	if d.cfg.Panel {
		return
	}
	for _, it := range d.items {
		it.wins, it.urgent = nil, false
	}
	for _, w := range d.order {
		c := d.clients[w]
		if c.skip {
			continue
		}
		it := d.itemFor(c)
		if it == nil {
			it = d.newItem(w, c)
			d.items = append(d.items, it)
		}
		it.wins = append(it.wins, w)
		it.urgent = it.urgent || c.urgent
	}
	d.items = slices.DeleteFunc(d.items, func(it *Item) bool { return !it.pinned && len(it.wins) == 0 })
}

func (d *Dock) itemFor(c *client) (best *Item) {
	top := 0
	for _, it := range d.items {
		s := 0
		if it.app != nil {
			s = it.app.Score(c.instance, c.class)
		} else if it.widget == "" && it.tray == nil && strings.EqualFold(it.class, c.class) {
			s = 1
		}
		if s > top {
			best, top = it, s
		}
	}
	return best
}

func (d *Dock) newItem(w xproto.Window, c *client) *Item {
	if a := apps.ForWindow(c.instance, c.class); a != nil {
		return &Item{app: a, name: a.Name, icon: d.appIcon(a, w)}
	}
	it := &Item{class: c.class, name: c.class, icon: d.x.WindowIcon(w, d.cfg.IconSize)}
	if it.name == "" {
		it.name = "?"
	}
	if it.icon == nil {
		it.icon = ui.LetterIcon(d.fonts, it.name, d.cfg.IconSize)
	}
	return it
}

// --- geometry ---

func (d *Dock) vertical() bool { return d.cfg.Position == "left" || d.cfg.Position == "right" }

func (d *Dock) thickness() int {
	if d.cfg.Panel {
		return d.cfg.Height
	}
	return d.cfg.IconSize + 2*(d.cfg.IconSize/5)
}

// place finds the screen and moves the dock and the edge trigger to it.
func (d *Dock) place() {
	screens := d.x.Screens()
	d.screen = screens[0]
	if p := d.other; p != nil && !p.Autohide { // the panel keeps its place
		if p.Position == "top" {
			d.screen.Min.Y += p.Height
		} else {
			d.screen.Max.Y -= p.Height
		}
	}
	s, t := d.screen, d.thickness()
	long := s.Dx()
	if d.vertical() {
		long = s.Dy()
	}
	if !d.cfg.Fill {
		long = min(long, d.wantLen())
	}
	r := s
	switch d.cfg.Position {
	case "left":
		r.Max.X = s.Min.X + t
	case "right":
		r.Min.X = s.Max.X - t
	case "top":
		r.Max.Y = s.Min.Y + t
	case "bottom":
		r.Min.Y = s.Max.Y - t
	}
	if d.vertical() {
		r.Min.Y += (s.Dy() - long) / 2
		r.Max.Y = r.Min.Y + long
	} else {
		r.Min.X += (s.Dx() - long) / 2
		r.Max.X = r.Min.X + long
	}
	d.rect, d.w, d.h = r, r.Dx(), r.Dy()
	d.x.Move(d.win, r)
	d.x.Move(d.edge, trigger(d.cfg.Position, r))
	// WM_NORMAL_HINTS: user and program position and size, so the WM keeps ours.
	n := make([]uint32, 18)
	n[0], n[1], n[2], n[3], n[4] = 1|2|4|8, uint32(r.Min.X), uint32(r.Min.Y), uint32(d.w), uint32(d.h)
	d.x.Set32(d.win, "WM_NORMAL_HINTS", xproto.AtomWmSizeHints, n...)
	d.x.Set32(d.win, "_NET_WM_DESKTOP", xproto.AtomCardinal, 0xffffffff)
	v := strut(d.cfg.Position, r, d.x.Whole(), screens)
	if d.cfg.Autohide || v == nil {
		xproto.DeleteProperty(d.x.Conn, d.win, d.x.Atom("_NET_WM_STRUT"))
		xproto.DeleteProperty(d.x.Conn, d.win, d.x.Atom("_NET_WM_STRUT_PARTIAL"))
	} else {
		d.x.Set32(d.win, "_NET_WM_STRUT", xproto.AtomCardinal, v[:4]...)
		d.x.Set32(d.win, "_NET_WM_STRUT_PARTIAL", xproto.AtomCardinal, v...)
	}
}

// strut is the space that windows leave free for the dock at r: how far it reaches from the edge of
// the whole desktop, and along which part of that edge. It is nil if another monitor is in between.
func strut(position string, r, whole image.Rectangle, screens []image.Rectangle) []uint32 {
	v := make([]uint32, 12)
	between := r
	side, from, to, size := 0, r.Min.Y, r.Max.Y, 0
	switch position {
	case "left":
		size, between.Min.X, between.Max.X = r.Max.X-whole.Min.X, whole.Min.X, r.Min.X
	case "right":
		side, size, between.Min.X, between.Max.X = 1, whole.Max.X-r.Min.X, r.Max.X, whole.Max.X
	case "top":
		side, from, to = 2, r.Min.X, r.Max.X
		size, between.Min.Y, between.Max.Y = r.Max.Y-whole.Min.Y, whole.Min.Y, r.Min.Y
	default:
		side, from, to = 3, r.Min.X, r.Max.X
		size, between.Min.Y, between.Max.Y = whole.Max.Y-r.Min.Y, r.Max.Y, whole.Max.Y
	}
	for _, s := range screens {
		if !r.In(s) && s.Overlaps(between) {
			return nil
		}
	}
	v[side], v[4+2*side], v[5+2*side] = uint32(size), uint32(from), uint32(to-1)
	return v
}

// trigger is the line at the edge of the screen that shows the dock. It is as long as the dock:
// beside it the dock would hide at once, and the line would show it again, without end.
func trigger(position string, r image.Rectangle) image.Rectangle {
	switch position {
	case "left":
		r.Max.X = r.Min.X + 1
	case "right":
		r.Min.X = r.Max.X - 1
	case "top":
		r.Max.Y = r.Min.Y + 1
	default:
		r.Min.Y = r.Max.Y - 1
	}
	return r
}

func (d *Dock) cell() int { return d.cfg.IconSize + d.cfg.IconSize/4 }

func (d *Dock) itemAt(x, y int16) int {
	for i, s := range d.layout().slots {
		if (image.Point{int(x), int(y)}).In(s) {
			return i
		}
	}
	return -1
}

// --- show and hide ---

func (d *Dock) show() {
	d.showT.Stop()
	if d.shown {
		return
	}
	d.shown = true
	d.place()
	xproto.UnmapWindow(d.x.Conn, d.edge)
	xproto.MapWindow(d.x.Conn, d.win)
	d.animate(true)
	d.schedule()
	if d.hasWidget("wifi") {
		d.refreshWifi()
		d.pollWifi()
	}
	d.pollVolume()
	if d.cfg.Autohide {
		d.hideT.Reset(d.cfg.HideDelay) // in case the pointer has already gone
	}
}

func (d *Dock) hide() {
	d.closeMenu()
	d.closePreview()
	d.drag = nil
	d.hideT.Stop()
	d.tickT.Stop()
	d.wifiT.Stop()
	d.volumeT.Stop()
	d.setHover(-1)
	if d.shown {
		d.animate(false)
	}
	d.shown = false
	xproto.UnmapWindow(d.x.Conn, d.win)
	d.place()
	if d.cfg.Autohide {
		xproto.MapWindow(d.x.Conn, d.edge)
		d.raiseEdge()
	}
	debug.FreeOSMemory()
}

func (d *Dock) raiseEdge() {
	xproto.ConfigureWindow(d.x.Conn, d.edge, xproto.ConfigWindowStackMode, []uint32{xproto.StackModeAbove})
}

func (d *Dock) animate(in bool) {
	img := d.render()
	steps := int(d.cfg.Animation / (16 * time.Millisecond))
	frame := image.NewRGBA(img.Rect)
	for i := 1; i <= steps; i++ {
		p := float64(i) / float64(steps)
		if in {
			p = 1 - p
		}
		off := int(p * p * float64(d.thickness()))
		var pt image.Point
		switch d.cfg.Position {
		case "left":
			pt.X = off
		case "right":
			pt.X = -off
		case "top":
			pt.Y = off
		case "bottom":
			pt.Y = -off
		}
		clear(frame.Pix)
		draw.Draw(frame, frame.Rect, img, pt, draw.Src)
		d.x.Put(d.win, d.gc, frame)
		d.x.Sync()
		time.Sleep(16 * time.Millisecond)
	}
	if in {
		d.x.Put(d.win, d.gc, img)
	}
}

func (d *Dock) pointerInside() bool {
	r, err := xproto.QueryPointer(d.x.Conn, d.x.Root).Reply()
	if err != nil {
		return false
	}
	p := image.Pt(int(r.RootX), int(r.RootY))
	return p.In(d.rect) || d.preview != nil && p.In(d.preview.rect)
}

// schedule wakes the dock for the next minute. A hidden dock never wakes up on its own.
func (d *Dock) schedule() {
	now := time.Now()
	d.tickT.Reset(now.Truncate(time.Minute).Add(time.Minute + 50*time.Millisecond).Sub(now))
}

// --- drawing ---

func (d *Dock) redraw() {
	if d.shown {
		d.x.Put(d.win, d.gc, d.render())
	}
}

func (d *Dock) render() *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, d.w, d.h))
	rad := float64(d.cfg.IconSize) / 4
	if d.cfg.Fill {
		rad = 0
	}
	ui.RoundRect(img, img.Rect, rad, d.cfg.Background)
	lay := d.layout()
	if lay.tray >= 0 {
		d.shade(img, lay.tray)
	}
	order := make([]int, 0, len(d.items))
	held := -1
	for i, it := range d.items {
		if d.drag != nil && d.drag.moved && d.drag.item == it {
			held = i
		} else {
			order = append(order, i)
		}
	}
	if held >= 0 { // above the others
		order = append(order, held)
	}
	for _, i := range order {
		it, s, size := d.items[i], lay.slots[i], d.cfg.IconSize
		if s.Empty() {
			continue
		}
		if i == held && !d.drag.out {
			s = d.heldSlot(s)
		}
		small := d.inTray(it)
		if small {
			size = d.smallIcon()
		}
		size = min(size, s.Dx(), s.Dy())
		c := s.Min.Add(s.Size().Div(2))
		at := image.Rect(c.X-size/2, c.Y-size/2, c.X-size/2+size, c.Y-size/2+size)
		mark := at.Inset(-size / 12)
		if small {
			mark = s.Inset(1)
			if it.widget == "clock" {
				at = s.Inset(3)
			}
		}
		active := slices.Contains(it.wins, d.active)
		if active {
			ui.RoundRect(img, mark, float64(size)/6, d.cfg.Highlight)
		}
		if i == d.hover && it.widget != "title" {
			h := d.cfg.Highlight
			h.A /= 2
			ui.RoundRect(img, mark, float64(size)/6, h)
		}
		switch w := FindWidget(it.widget); {
		case it.widget == "title":
			d.panelTitle(img, s)
		case it.widget == "menu":
			d.panelMenu(img, at)
		case w == nil:
			icon := it.icon
			if i == held && d.drag.out {
				icon = fadedIcon(icon)
			}
			ui.DrawIcon(img, icon, at)
			if it.tray != nil && it.tray.props.status == "NeedsAttention" {
				d.drawAttention(img, at)
			}
		case d.cfg.Panel && w.panel != nil:
			w.panel(d, img, s)
		case small:
			w.small(d, img, at)
		default:
			w.draw(d, img, at)
		}
		d.drawMarks(img, s, it, active)
	}
	return img
}

// drawMarks draws a bar for the active app and a dot per window (up to three) for the others.
func (d *Dock) drawMarks(img *image.RGBA, s image.Rectangle, it *Item, active bool) {
	n := min(len(it.wins), 3)
	if n == 0 {
		return
	}
	size, col := max(3, d.cfg.IconSize/12), d.cfg.Accent
	if it.urgent {
		col = color.NRGBA{0xff, 0x9f, 0x43, 0xff}
	}
	long, step := size, size*2
	if active {
		n, long = 1, d.cfg.IconSize/2
	}
	c := s.Min.Add(s.Size().Div(2))
	for i := range n {
		o := (2*i-(n-1))*step/2 - long/2
		var r image.Rectangle
		switch d.cfg.Position {
		case "left":
			r = image.Rect(1, c.Y+o, 1+size, c.Y+o+long)
		case "right":
			r = image.Rect(d.w-1-size, c.Y+o, d.w-1, c.Y+o+long)
		case "top":
			r = image.Rect(c.X+o, 1, c.X+o+long, 1+size)
		case "bottom":
			r = image.Rect(c.X+o, d.h-1-size, c.X+o+long, d.h-1)
		}
		ui.RoundRect(img, r, float64(size)/2, col)
	}
}

func (d *Dock) drawClock(img *image.RGBA, r image.Rectangle) {
	now, s := time.Now(), r.Dx()
	cx := r.Min.X + s/2
	d.fonts.Center(img, now.Format("15:04"), cx, r.Min.Y+s*38/100, s*42/100, s+s/6, d.cfg.Text)
	d.fonts.Center(img, now.Format("02.01"), cx, r.Min.Y+s*78/100, s*27/100, s, d.cfg.Text)
}

// PowerSupply is where the kernel tells about the batteries.
const PowerSupply = "/sys/class/power_supply"

// Battery adds up the batteries of the computer; those of mice and the like do not count. It is plugged in when
// none of them is discharging and one says that it charges or is full.
func Battery(dir string) (pct int, plugged, discharging, ok bool) {
	dirs, _ := filepath.Glob(filepath.Join(dir, "BAT*"))
	sum, n := 0, 0
	for _, d := range dirs {
		b, err := os.ReadFile(filepath.Join(d, "capacity"))
		if err != nil {
			continue
		}
		c, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil {
			continue
		}
		st, _ := os.ReadFile(filepath.Join(d, "status"))
		switch strings.TrimSpace(string(st)) {
		case "Discharging":
			discharging = true
		case "Charging", "Full", "Not charging":
			plugged = true
		}
		sum, n = sum+min(c, 100), n+1
	}
	if n == 0 {
		return 0, false, false, false
	}
	return sum / n, plugged && !discharging, discharging, true
}

func battery() (percent int, charging, ok bool) {
	percent, charging, _, ok = Battery(PowerSupply)
	return
}

// plate is the dark face of a drawn icon.
var plate = color.NRGBA{0x2e, 0x34, 0x36, 0xff}

func (d *Dock) drawBattery(img *image.RGBA, r image.Rectangle) {
	pct, charging, ok := battery()
	s := r.Dx()
	body := image.Rect(r.Min.X+s*4/100, r.Min.Y+s*26/100, r.Max.X-s*10/100, r.Max.Y-s*26/100)
	line := max(2, s/20)
	ui.RoundRect(img, image.Rect(body.Max.X, r.Min.Y+s*41/100, body.Max.X+s*7/100, r.Max.Y-s*41/100), 1, d.cfg.Text)
	ui.RoundRect(img, body, float64(s)/9, d.cfg.Text)
	in := body.Inset(line)
	ui.RoundRect(img, in, float64(s)/9-float64(line), plate)
	text := "?"
	if ok {
		col := color.NRGBA{0x5a, 0x6b, 0x7d, 0xff}
		switch {
		case charging:
			col = color.NRGBA{0x3d, 0x99, 0x50, 0xff}
		case pct <= 15:
			col = color.NRGBA{0xc8, 0x3c, 0x3c, 0xff}
		}
		fill := in
		fill.Max.X = in.Min.X + in.Dx()*pct/100
		ui.RoundRect(img, fill, float64(s)/9-float64(line), col)
		text = strconv.Itoa(pct)
	}
	d.fonts.Center(img, text, (body.Min.X+body.Max.X)/2, r.Min.Y+s/2, s*32/100, in.Dx(), color.White)
}

// pollWifi repaints the icon if the connection has changed, and runs only while the dock is visible.
func (d *Dock) pollWifi() {
	if !d.shown {
		return
	}
	if now := d.wifiLook(); now != d.wifiSeen {
		d.wifiSeen = now
		d.refreshWifi()
	}
	d.wifiT.Reset(d.pollEvery(2 * time.Second))
}

type wifiLook struct{ on, connected bool }

func (d *Dock) wifiLook() wifiLook { return wifiLook{readRadio().on, wifiConnected()} }

func (d *Dock) drawWifi(img *image.RGBA, r image.Rectangle) {
	look, s := d.wifiLook(), float64(r.Dx())
	col := d.cfg.Text
	switch {
	case d.wifi.busy != "" && look.on:
		col = d.cfg.Accent
	case !look.on || !look.connected:
		col.A = uint8(int(col.A) * 2 / 5)
	}
	ui.Fan(img, float64(r.Min.X)+s/2, float64(r.Min.Y)+s*.76, s, col)
	if !look.on {
		ui.Slash(img, r, s*.05, d.cfg.Text)
	}
	if d.wifi.err != "" {
		q := r.Dx() / 5
		ui.RoundRect(img, image.Rect(r.Max.X-q-2, r.Max.Y-q-4, r.Max.X-2, r.Max.Y-4), float64(q), color.NRGBA{0xe5, 0x48, 0x4d, 0xff})
	}
}

func (d *Dock) drawKeyboard(img *image.RGBA, r image.Rectangle) {
	text, s := d.x.LayoutName(d.group), r.Dx()
	key := image.Rect(r.Min.X+s*6/100, r.Min.Y+s*18/100, r.Max.X-s*6/100, r.Max.Y-s*18/100)
	line := max(2, s/20)
	ui.RoundRect(img, key, float64(s)*.14, d.cfg.Text)
	ui.RoundRect(img, key.Inset(line), float64(s)*.14-float64(line), plate)
	d.fonts.Center(img, text, r.Min.X+s/2, r.Min.Y+s/2, s*38/100, key.Dx()-2*line, d.cfg.Text)
}

// --- tooltip ---

func (d *Dock) setHover(i int) {
	if d.drag != nil && d.drag.moved {
		i = -1
	}
	if i == d.hover {
		return
	}
	d.hover = i
	xproto.UnmapWindow(d.x.Conn, d.tip)
	d.redraw()
	if i < 0 {
		d.planPreview(nil)
		return
	}
	it := d.items[i]
	if d.canPreview(it) {
		d.planPreview(it)
		if d.preview != nil {
			return
		}
	} else {
		d.closePreview()
	}
	if !d.cfg.Tooltips {
		return
	}
	text := it.name
	switch it.widget {
	case "menu":
		text = "Menu"
	case "title":
		return
	case "clock":
		text = time.Now().Format("Monday, 2 January 2006")
	case "battery":
		text = "No battery"
		if p, charging, ok := battery(); ok {
			text = fmt.Sprintf("Battery %d%%", p)
			if charging {
				text += ", plugged in"
			}
		}
	case "keyboard":
		text = "Keyboard layout"
	case "volume":
		text = d.volume.describe()
	case "wifi":
		look := d.wifiLook()
		switch {
		case d.wifi.busy != "":
			text = "Connecting to " + ui.Printable(d.wifi.busy) + "…"
		case d.wifi.err != "":
			text = "Wi-Fi: " + d.wifi.err
		case !look.on:
			text = "Wi-Fi is off"
		case !look.connected:
			text = "Wi-Fi: not connected"
		case d.wifi.ssid != "":
			text = "Wi-Fi: " + ui.Printable(d.wifi.ssid)
		default:
			text = "Wi-Fi: connected"
		}
	default:
		if len(it.wins) == 1 {
			text = d.x.Title(it.wins[0])
		} else if len(it.wins) > 1 {
			text = fmt.Sprintf("%s (%d)", it.name, len(it.wins))
		}
	}
	d.showTip(text, i)
}

func (d *Dock) showTip(text string, i int) {
	const px, pad = 14, 8
	text = d.fonts.Clip(text, px, d.screen.Dx()/3)
	w, h := d.fonts.Width(text, px)+2*pad, px+2*pad
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	bg := d.cfg.Background
	bg.A = 0xe6
	ui.RoundRect(img, img.Rect, 6, bg)
	d.fonts.Center(img, text, w/2, h/2, px, w, d.cfg.Text)

	d.x.Move(d.tip, d.beside(i, w, h))
	xproto.ConfigureWindow(d.x.Conn, d.tip, xproto.ConfigWindowStackMode, []uint32{xproto.StackModeAbove})
	xproto.MapWindow(d.x.Conn, d.tip)
	d.x.Put(d.tip, d.tipGC, img)
}

// beside returns a w x h area next to item i, kept on the screen.
func (d *Dock) beside(i, w, h int) image.Rectangle {
	sl, s, r := d.layout().slots[i], d.screen, d.rect
	mid := sl.Min.Add(sl.Size().Div(2))
	p := r.Min.Add(mid).Sub(image.Pt(w/2, h/2))
	switch d.cfg.Position {
	case "left":
		p.X = r.Max.X + 6
	case "right":
		p.X = r.Min.X - 6 - w
	case "top":
		p.Y = r.Max.Y + 6
	case "bottom":
		p.Y = r.Min.Y - 6 - h
	}
	p.X = max(s.Min.X, min(p.X, s.Max.X-w))
	p.Y = max(s.Min.Y, min(p.Y, s.Max.Y-h))
	return image.Rect(p.X, p.Y, p.X+w, p.Y+h)
}

// --- input ---

func (d *Dock) click(e xproto.ButtonPressEvent) {
	i := d.itemAt(e.EventX, e.EventY)
	if i < 0 || d.drag != nil {
		return
	}
	it := d.items[i]
	if it.tray != nil {
		d.clickTray(i, e)
		return
	}
	if it.widget == "menu" || it.widget == "title" {
		d.clickPanel(it, e)
		return
	}
	if e.Detail == 1 && !d.inTray(it) {
		at := image.Pt(int(e.EventX), int(e.EventY))
		d.drag = &drag{item: it, from: at, at: at} // the click comes when the button is let go
		return
	}
	d.press(it, byte(e.Detail), e.Time)
}

// hand is the direction of the hand on the wheel: 1 for up, -1 for down, and 0 for any other button.
// It follows the natural scrolling setting of the slave device that sent the step.
func (d *Dock) hand(button byte) int {
	if button != 4 && button != 5 {
		return 0
	}
	if (button == 4) != d.xi.Natural() {
		return 1
	}
	return -1
}

// press does what a mouse button does on an item.
func (d *Dock) press(it *Item, button byte, t xproto.Timestamp) {
	if button == 3 || (button == 1 && it.widget == "wifi") {
		d.openMenu(d.indexOf(it), t)
		return
	}
	switch it.widget {
	case "":
	case "clock":
		if button == 1 {
			d.openCalendar(d.indexOf(it), t)
		}
		return
	case "keyboard":
		if button == 1 {
			if n := len(d.x.Layouts()); n > 0 && d.xkb != nil {
				d.xkb.Lock((d.group + 1) % n)
			}
		} else if dir := d.hand(button); dir != 0 {
			d.scrollLayout(dir)
		}
		return
	case "volume":
		d.clickVolume(button)
		return
	default:
		return
	}
	d.closePreview()
	switch {
	case button == 2 || (button == 1 && len(it.wins) == 0):
		if it.app != nil {
			d.launch(it)
		}
	case button == 1 || button == 4 || button == 5:
		if len(it.wins) == 0 {
			return
		}
		at := slices.Index(it.wins, d.active)
		switch {
		case at < 0:
			d.activate(d.topmost(it.wins), t)
		case len(it.wins) > 1:
			step := 1
			if button == 4 {
				step = len(it.wins) - 1
			}
			d.activate(it.wins[(at+step)%len(it.wins)], t)
		case button == 1:
			d.x.Ask(d.active, "WM_CHANGE_STATE", 3) // iconify
		}
	}
}

// scrollLayout goes to the next layout when the hand goes down and to the one before when it goes up.
// Steps of one quick swipe switch it only once.
func (d *Dock) scrollLayout(dir int) {
	if d.xkb == nil {
		return
	}
	now := time.Now()
	if !d.lastWheel.IsZero() && now.Sub(d.lastWheel) < 200*time.Millisecond {
		d.lastWheel = now
		return
	}
	d.lastWheel = now
	if n := len(d.x.Layouts()); n > 1 {
		next := ((d.group-dir)%n + n) % n
		d.xkb.Lock(next)
	}
}

func (d *Dock) topmost(wins []xproto.Window) xproto.Window {
	for _, w := range slices.Backward(d.stack) {
		if slices.Contains(wins, w) {
			return w
		}
	}
	return wins[0]
}

func (d *Dock) activate(w xproto.Window, t xproto.Timestamp) {
	d.x.Ask(w, "_NET_ACTIVE_WINDOW", 2, uint32(t), uint32(d.active))
}

func (d *Dock) handle(ev xgb.Event) {
	if d.menuEvent(ev) {
		return
	}
	if d.previewEvent(ev) {
		return
	}
	switch e := ev.(type) {
	case xproto.EnterNotifyEvent:
		if e.Event == d.edge {
			if !d.x.HasAtom(d.active, "_NET_WM_STATE", "_NET_WM_STATE_FULLSCREEN") {
				d.showT.Reset(d.cfg.ShowDelay)
			}
		} else {
			d.hideT.Stop()
			d.setHover(d.itemAt(e.EventX, e.EventY))
		}
	case xproto.LeaveNotifyEvent:
		if e.Event == d.edge {
			d.showT.Stop()
		} else if e.Mode == xproto.NotifyModeNormal {
			d.setHover(-1)
			if d.cfg.Autohide {
				d.hideT.Reset(d.cfg.HideDelay)
			}
		}
	case xproto.MotionNotifyEvent:
		d.hideT.Stop()
		if d.drag != nil {
			d.dragTo(image.Pt(int(e.EventX), int(e.EventY)))
			return
		}
		d.setHover(d.itemAt(e.EventX, e.EventY))
	case xproto.ButtonPressEvent:
		d.click(e)
	case xproto.ButtonReleaseEvent:
		if e.Detail == 1 && d.drag != nil {
			d.drop(e.Time)
		}
	case xproto.ExposeEvent:
		if e.Count == 0 {
			d.redraw()
		}
	case xproto.PropertyNotifyEvent:
		d.property(e)
	case ui.XkbEvent:
		if e.Kind == ui.XkbStateNotify && int(e.Group) != d.group {
			d.group = int(e.Group)
			d.redraw()
			if d.menu != nil && d.menu.prompt != nil {
				d.drawMenu()
			}
		}
	case randr.ScreenChangeNotifyEvent:
		d.relayout()
	case xproto.ConfigureNotifyEvent:
		if e.Window == d.x.Root {
			d.relayout()
		}
	}
}

func (d *Dock) relayout() {
	d.place()
	d.redraw()
}

func (d *Dock) property(e xproto.PropertyNotifyEvent) {
	switch e.Atom {
	case d.x.Atom("_NET_CLIENT_LIST"), d.x.Atom("_NET_CLIENT_LIST_STACKING"):
		n := len(d.items)
		d.readClients()
		if len(d.items) != n {
			d.setHover(-1)
			if !d.cfg.Fill {
				d.place()
			}
		}
		if !d.shown && d.cfg.Autohide {
			d.raiseEdge()
		}
	case d.x.Atom("_NET_ACTIVE_WINDOW"):
		d.readActive()
		if d.preview != nil {
			d.drawPreview()
		}
	case xproto.AtomWmName, d.x.Atom("_NET_WM_NAME"):
		if !d.cfg.Panel || e.Window != d.active {
			return
		}
	case d.x.Atom("_XKB_RULES_NAMES"):
	case xproto.AtomWmClass, xproto.AtomWmHints, d.x.Atom("_NET_WM_STATE"), d.x.Atom("_NET_WM_WINDOW_TYPE"):
		if d.clients[e.Window] == nil {
			return
		}
		d.readClient(e.Window)
		d.assign()
	default:
		return
	}
	d.redraw()
}
