package dock

import (
	"fmt"
	"image"
	"image/color"
	"log"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/composite"
	"github.com/jezek/xgb/randr"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/part"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"github.com/unra73d/x11-aura-go/internal/widget"
	"golang.org/x/image/draw"
)

// Item is one slot: an app, a widget, or a tray icon.
type Item struct {
	id     string // the name in the config
	widget string
	zone   string // left, center or right in the panel
	app    *apps.App
	tray   *trayIcon
	wgt    *wstate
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
	paint                   *ui.Paint
	fonts                   *ui.Fonts // bold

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

	hover int
	group int
	menu  *Menu // nil when closed
	popup *wpopup

	tray     *Tray // nil when it is off or not ready
	trayBusy bool
	trayTry  int
	posts    chan func() // results of background work

	mouse       image.Point
	base, frame *image.RGBA
	frameValid  bool

	showT, hideT, previewT *time.Timer
}

func newTimer() *time.Timer { t := time.NewTimer(time.Hour); t.Stop(); return t }

func newDock(p *part.Part, cfg *Config, path string) (*Dock, error) {
	x, err := p.Open()
	if err != nil {
		return nil, err
	}
	c := x.Conn
	d := &Dock{p: p, x: x, cfg: cfg, path: path, hover: -1,
		clients: map[xproto.Window]*client{}, showT: newTimer(), hideT: newTimer(),
		previewT: newTimer(), thumbs: map[xproto.Window]*image.RGBA{}, posts: make(chan func(), 256)}
	if d.xkb, err = ui.NewXkb(c); err != nil {
		log.Print("layout support disabled: ", err)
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
	d.closePopup()
	d.closeMenu()
	d.paint = ui.NewPaint(d.cfg.Theme)
	d.fonts = d.paint.Bold
	host := widget.Shared()
	host.Reload()
	host.SetFont(d.cfg.Font)
	for _, it := range d.items {
		if it.wgt != nil {
			host.RemoveCopy(it.wgt.copy)
		}
	}
	d.items = nil
	d.frame, d.base, d.frameValid = nil, nil, false
	apps.ForgetIcons()
	d.other = nil
	if d.cfg.Panel {
		d.addPanelWidgets()
	} else {
		d.other = usedPanel()
		for _, s := range d.cfg.Items {
			if host.Has(s) {
				if it := d.newWidgetItem(s, ""); it != nil {
					d.items = append(d.items, it)
				}
				continue
			}
			it := &Item{id: s, pinned: true}
			it.app = apps.Find(s)
			if it.app == nil {
				log.Printf("item %q: no such .desktop file or widget", s)
				continue
			}
			it.name = it.app.Name
			it.icon = d.appIcon(it.app, 0)
			d.items = append(d.items, it)
		}
	}
	if d.xkb != nil {
		d.group = d.xkb.Group()
	}
	d.setupTray()
	d.readClients()
	d.readActive()
	d.hide()
	if !d.cfg.Autohide {
		d.show()
	}
	debug.FreeOSMemory()
}

func (d *Dock) addPanelWidgets() {
	if d.cfg.MenuButton {
		d.items = append(d.items, &Item{widget: "menu", pinned: true})
	}
	for _, s := range d.cfg.Left {
		if it := d.newWidgetItem(s, "left"); it != nil {
			d.items = append(d.items, it)
		}
	}
	if d.cfg.Title {
		d.items = append(d.items, &Item{widget: "title", pinned: true})
	}
	for _, s := range d.cfg.Center {
		if it := d.newWidgetItem(s, "center"); it != nil {
			d.items = append(d.items, it)
		}
	}
	for _, s := range d.cfg.Right {
		if it := d.newWidgetItem(s, "right"); it != nil {
			d.items = append(d.items, it)
		}
	}
	panelSort(d.items)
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
	d.setWidgetsVisible(true)
	d.animate(true)
	d.refreshWidgets()
	if d.cfg.Autohide {
		d.hideT.Reset(d.cfg.HideDelay) // in case the pointer has already gone
	}
}

func (d *Dock) hide() {
	d.closePopup()
	d.closeMenu()
	d.closePreview()
	d.drag = nil
	d.hideT.Stop()
	d.setHover(-1)
	d.setWidgetsVisible(false)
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

// --- drawing ---

func (d *Dock) redraw() {
	if d.shown {
		d.paintAll()
	}
}

// render paints the whole bar and gives the picture, for the animation.
func (d *Dock) render() *image.RGBA {
	d.paintAll()
	if d.frame == nil {
		return image.NewRGBA(image.Rect(0, 0, max(1, d.w), max(1, d.h)))
	}
	return d.frame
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

// --- tooltip ---

func (d *Dock) setHover(i int) {
	if d.drag != nil && d.drag.moved {
		i = -1
	}
	if i == d.hover {
		d.hoverWidgetPart(i, d.mouse)
		return
	}
	if d.hover >= 0 && d.hover < len(d.items) && d.items[d.hover].wgt != nil {
		d.leaveWidget(d.items[d.hover])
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
	if it.wgt != nil {
		d.hoverWidgetPart(i, d.mouse)
		return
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
	p := d.paint
	text = p.ClipText(text, ui.Body, d.screen.Dx()/3)
	w, h := p.TextWidth(text, ui.Body)+2*ui.TipPad, p.LabelLineHeight(ui.Body)+2*ui.TipPad
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	bg := d.cfg.Background
	bg.A = max(bg.A, 0xe6)
	p.Card(img, img.Rect, ui.CardStyle{Fill: bg, Border: true})
	p.LabelIn(img, img.Rect, text, ui.Body, ui.Center, ui.Fade(p.Text, 0xff))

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
	d.mouse = image.Pt(int(e.EventX), int(e.EventY))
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
	if e.Detail == 1 {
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
	if it.wgt != nil {
		d.pressWidget(it, button)
		return
	}
	if button == 3 {
		d.openMenu(d.indexOf(it), t)
		return
	}
	if it.widget != "" {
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
	if d.popupEvent(ev) {
		return
	}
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
			d.mouse = image.Pt(int(e.EventX), int(e.EventY))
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
		d.mouse = image.Pt(int(e.EventX), int(e.EventY))
		if d.drag != nil {
			d.dragTo(d.mouse)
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
			if d.menu != nil {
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
