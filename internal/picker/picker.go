// Package picker is a window with a text field and a list to choose from.
package picker

import (
	"image"
	"log"
	"runtime/debug"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"github.com/unra73d/x11-aura-go/internal/wheel"
)

const (
	boxW     = 580
	fieldH   = 56
	rowH     = 42
	iconSize = 28
	pad      = 8
	queryPx  = 19
	namePx   = 15
	hintPx   = 12
)

// Choice is one line of the list.
type Choice struct {
	Name, Hint string
	Icon       func(size int) *image.RGBA // may run in the background; may be nil
	Key        string                     // of the picture
	Picture    func(size int) *image.RGBA // takes a while, and runs in the background; may be nil
	Confirm    string                     // asked before it runs, if not empty
	Run        func() error
	Text       string // choosing it types this instead
	Is         any    // for the owner of the list
}

// Box is the window. The keys go to it while it is open.
type Box struct {
	Theme  conf.Theme
	Key    string // the hotkey, or none
	Rows   int
	Wheel  bool                               // a circle and not a list
	Hint   string                             // shown while nothing is typed
	Search func(text, other string) []*Choice // may run in the background, also twice at once; other is the same keys in the other keyboard layout
	Opened func()                             // before the first search; may be nil
	Closed func()                             // may be nil
	Delete func(*Choice)                      // what the Delete key does; may be nil

	x          *ui.X
	win        xproto.Window
	gc         xproto.Gcontext
	bold, thin *ui.Fonts

	mods     uint16 // of the hotkey
	code     xproto.Keycode
	open     bool
	rect     image.Rectangle
	field    ui.Field
	other    ui.Field // the same keys in the other layout
	found    []*Choice
	at, top  int // the chosen line, and the first visible one
	icons    map[*Choice]*image.RGBA
	question *Choice // waits for a second Enter
	failure  string
	disc     *disc
}

func New(x *ui.X, name string) *Box {
	b := &Box{x: x, Key: "none", Rows: 8}
	b.win, b.gc = x.Window(name, true, xproto.EventMaskExposure|xproto.EventMaskPropertyChange)
	x.SetType(b.win, "DIALOG")
	return b
}

func (b *Box) Window() xproto.Window { return b.win }

func (b *Box) Open() bool { return b.open }

// Apply uses the changed settings.
func (b *Box) Apply() {
	b.Close()
	b.bold, b.thin = ui.OpenFonts(b.Theme.Font, true), ui.OpenFonts(b.Theme.Font, false)
	b.applyWheel()
	b.grab()
}

func (b *Box) grab() {
	var mods uint16
	var code xproto.Keycode
	if b.Key != "none" {
		m, sym, _ := ui.ParseHotkey(b.Key)
		mods, code = m, b.x.Code(sym)
	}
	if mods == b.mods && code == b.code && code != 0 {
		return // letting go for a moment would give the key to another program
	}
	b.x.UngrabAll()
	b.mods, b.code = mods, code
	if b.Key == "none" {
		return
	}
	if err := b.x.Grab(mods, code); err != nil {
		log.Printf("key %s: %v", b.Key, err)
	}
}

// Show opens the window. t is the time of the key press, or 0.
func (b *Box) Show(t xproto.Timestamp) {
	k, err := xproto.GrabKeyboard(b.x.Conn, true, b.x.Root, t, xproto.GrabModeAsync, xproto.GrabModeAsync).Reply()
	if err != nil || k.Status != xproto.GrabStatusSuccess {
		return // a menu of another program is open
	}
	s := b.x.PointerScreen()
	at := image.Pt((s.Min.X+s.Max.X-boxW)/2, s.Min.Y+s.Dy()/5)
	b.rect = image.Rectangle{Min: at, Max: at.Add(image.Pt(boxW, fieldH))}
	if b.disc != nil {
		b.showWheel(s)
	}
	b.field, b.other = ui.Field{}, ui.Field{}
	if b.Opened != nil {
		b.Opened()
	}
	b.icons = map[*Choice]*image.RGBA{}
	b.open = true
	b.update()
	b.x.Raise(b.win)
	b.draw()
	// The window exists now, so clicks can go to it.
	xproto.GrabPointer(b.x.Conn, false, b.win, xproto.EventMaskButtonPress|xproto.EventMaskPointerMotion,
		xproto.GrabModeAsync, xproto.GrabModeAsync, 0, 0, t).Reply()
}

func (b *Box) Close() {
	if !b.open {
		return
	}
	b.open = false
	if b.disc != nil {
		b.disc.tick.Stop()
		b.disc.pictures = nil
	}
	b.question, b.failure = nil, ""
	b.found, b.icons = nil, nil
	xproto.UngrabKeyboard(b.x.Conn, 0)
	xproto.UngrabPointer(b.x.Conn, 0)
	xproto.UnmapWindow(b.x.Conn, b.win)
	b.x.Sync()
	if b.Closed != nil {
		b.Closed()
	}
	debug.FreeOSMemory()
}

// update searches again and fits the window to the list.
func (b *Box) update() {
	if d := b.disc; d != nil {
		d.late = false
		d.asked++
	}
	b.question, b.failure = nil, ""
	b.found = b.Search(b.field.String(), b.other.String())
	b.at, b.top = 0, 0
	if b.disc != nil {
		b.icons = firstIcons(b.found, b.disc.Px(wheel.IconSize))
	}
	b.resize()
}

func (b *Box) rows() int { return min(b.Rows, len(b.found)-b.top) }

func (b *Box) resize() {
	if b.disc != nil {
		b.x.Move(b.win, b.rect)
		return
	}
	h := fieldH
	if n := min(b.Rows, len(b.found)); n > 0 {
		h += n*rowH + pad
	}
	b.rect.Max.Y = b.rect.Min.Y + h
	b.x.Move(b.win, b.rect)
}

func (b *Box) move(by int) {
	b.catchUp()
	n := len(b.found)
	if n == 0 {
		return
	}
	b.question = nil
	if by == 1 || by == -1 {
		b.at = (b.at + by + n) % n
	} else {
		b.at = max(0, min(n-1, b.at+by))
	}
	b.top = max(min(b.top, b.at), b.at-b.Rows+1)
	b.draw()
}

func (b *Box) choose() {
	b.catchUp()
	if b.at >= len(b.found) {
		return
	}
	c := b.found[b.at]
	if c.Text != "" {
		b.field, b.other = ui.Field{}, ui.Field{}
		b.field.Insert(c.Text)
		b.other.Insert(c.Text)
		b.update()
		b.draw()
		return
	}
	if c.Confirm != "" && b.question != c {
		b.question = c
		b.draw()
		return
	}
	if err := c.Run(); err != nil {
		b.failure = err.Error()
		b.draw()
		return
	}
	b.Close()
}

// shoot takes a screenshot with the window in it. The keys do not get to the
// session while the window is open, so its own hotkey cannot do this.
func (b *Box) shoot() {
	xproto.UngrabKeyboard(b.x.Conn, 0)
	xproto.UngrabPointer(b.x.Conn, 0)
	b.x.Sync()
	if err := apps.Start("", "aura-shot"); err != nil {
		log.Print(err)
	} else {
		time.Sleep(500 * time.Millisecond) // it reads the screen first
	}
	b.Close()
}

func (b *Box) icon(c *Choice) *image.RGBA {
	size := iconSize
	if b.disc != nil {
		size = b.disc.Px(wheel.IconSize)
	}
	img, ok := b.icons[c]
	if !ok {
		if c.Icon != nil {
			img = c.Icon(size)
		}
		if img == nil {
			img = ui.LetterIcon(b.bold, c.Name, size)
		}
		b.icons[c] = img
	}
	return img
}

func (b *Box) draw() {
	if b.disc != nil {
		b.drawWheel()
		return
	}
	img := image.NewRGBA(image.Rect(0, 0, b.rect.Dx(), b.rect.Dy()))
	bg := b.Theme.Background
	bg.A = max(bg.A, 0xec)
	ui.Bordered(img, img.Rect, 14, bg, b.Theme.Text)
	dim := b.Theme.Text
	dim.A = 0x90
	line := image.Rect(20, 0, boxW-20, fieldH)
	switch {
	case b.failure != "":
		b.thin.Left(img, b.thin.Clip(b.failure, namePx, line.Dx()), line.Min.X, fieldH/2, namePx, b.Theme.Accent)
	case b.question != nil:
		b.thin.Left(img, b.question.Confirm+". Enter: yes, Esc: no", line.Min.X, fieldH/2, namePx, b.Theme.Accent)
	default:
		if len(b.field.Text) == 0 {
			b.thin.Left(img, b.Hint, line.Min.X+6, fieldH/2, queryPx-2, dim)
		}
		b.field.Draw(img, b.thin, line, queryPx, b.Theme.Text, b.Theme.Accent)
	}
	for i := range b.rows() {
		c := b.found[b.top+i]
		r := image.Rect(pad, fieldH+i*rowH, boxW-pad, fieldH+(i+1)*rowH)
		if b.top+i == b.at {
			ui.RoundRect(img, r, 8, b.Theme.Highlight)
		}
		mid := (r.Min.Y + r.Max.Y) / 2
		ui.DrawIcon(img, b.icon(c), image.Rect(r.Min.X+10, mid-iconSize/2, r.Min.X+10+iconSize, mid+iconSize/2))
		x := r.Min.X + 10 + iconSize + 12
		hint := b.thin.Clip(c.Hint, hintPx, boxW/3)
		hw := b.thin.Width(hint, hintPx)
		b.thin.Left(img, b.thin.Clip(c.Name, namePx, r.Max.X-x-hw-24), x, mid, namePx, b.Theme.Text)
		if c.Hint != "" {
			b.thin.Left(img, hint, r.Max.X-hw-12, mid, hintPx, dim)
		}
	}
	b.x.Put(b.win, b.gc, img)
}

func (b *Box) rowAt(x, y int16) int {
	i := (int(y) - fieldH) / rowH
	if x < 0 || int(x) >= boxW || int(y) < fieldH || i >= b.rows() {
		return -1
	}
	return b.top + i
}

func (b *Box) key(e xproto.KeyPressEvent) {
	k := b.x.Key(e)
	switch {
	case k.Sym == ui.KeyEscape && (b.question != nil || b.failure != ""):
		b.question, b.failure = nil, ""
		b.draw()
	case k.Sym == ui.KeyEscape:
		b.Close()
	case k.Sym == ui.KeyPrint:
		b.shoot()
	case k.Sym == ui.KeyReturn && b.disc != nil && b.disc.hot >= wheel.On:
		b.press()
	case k.Sym == ui.KeyReturn:
		b.choose()
	case b.disc != nil && len(b.field.Text) == 0 && (k.Sym == ui.KeyLeft || k.Sym == ui.KeyRight):
		b.letGo()
		b.move(map[bool]int{true: 1, false: -1}[k.Sym == ui.KeyRight])
	case b.disc != nil && k.Sym == ui.KeyPageDown:
		b.letGo()
		b.turn(1)
	case b.disc != nil && k.Sym == ui.KeyPageUp:
		b.letGo()
		b.turn(-1)
	case k.Sym == ui.KeyDown, k.Sym == ui.KeyTab && !k.Shift:
		b.letGo()
		b.move(1)
	case k.Sym == ui.KeyUp, k.Sym == ui.KeyTab:
		b.letGo()
		b.move(-1)
	case k.Sym == ui.KeyDelete && b.Delete != nil && b.field.At == len(b.field.Text) && b.at < len(b.found):
		at := b.at
		b.Delete(b.found[at])
		b.update()
		b.at = max(0, min(at, len(b.found)-1))
		b.top = max(0, b.at-b.Rows+1)
		b.draw()
	case k.Sym == ui.KeyPageDown:
		b.move(b.Rows)
	case k.Sym == ui.KeyPageUp:
		b.move(-b.Rows)
	default:
		before := b.field.String()
		if !b.field.Press(b.x, b.win, k, e.Time) {
			return
		}
		if k.Code != 55 || !k.Ctrl { // a paste is the same in both
			k.Text = k.Other
			b.other.Press(b.x, b.win, k, e.Time)
		}
		changed := b.field.String() != before
		if b.disc != nil {
			if changed {
				b.typedNow()
			}
			b.drawField()
			b.disc.tick.Reset(wheel.FrameTime)
			return
		}
		if changed {
			b.update()
		}
		b.draw()
	}
}

// Handle takes the events of the X server.
func (b *Box) Handle(ev xgb.Event) {
	switch e := ev.(type) {
	case xproto.KeyPressEvent:
		if b.open {
			if e.Detail == b.code && e.State&(xproto.ModMaskShift|xproto.ModMaskControl|xproto.ModMask1|xproto.ModMask4) == b.mods {
				b.Close() // the hotkey again
				return
			}
			b.key(e)
		} else if e.Event == b.x.Root {
			b.Show(e.Time)
		}
	case xproto.SelectionNotifyEvent:
		if b.open && e.Property != 0 {
			at := len(b.field.Text)
			b.field.Paste(b.x, b.win)
			if n := len(b.field.Text) - at; n > 0 {
				b.other.Insert(string(b.field.Text[b.field.At-n : b.field.At]))
			}
			b.update()
			b.draw()
		}
	case xproto.MotionNotifyEvent:
		if b.open && b.disc != nil {
			b.pointWheel(e.EventX, e.EventY)
			return
		}
		if i := b.rowAt(e.EventX, e.EventY); b.open && i >= 0 && i != b.at {
			b.at, b.question = i, nil
			b.draw()
		}
	case xproto.ButtonPressEvent:
		if !b.open {
			return
		}
		if b.disc != nil {
			b.clickWheel(e)
			return
		}
		inside := (image.Point{X: int(e.EventX), Y: int(e.EventY)}).In(image.Rect(0, 0, boxW, b.rect.Dy()))
		switch {
		case !inside:
			b.Close()
		case e.Detail == 4 && b.at > 0:
			b.move(-1)
		case e.Detail == 5 && b.at < len(b.found)-1:
			b.move(1)
		case e.Detail == 1:
			if i := b.rowAt(e.EventX, e.EventY); i >= 0 {
				b.at = i
				b.choose()
			}
		}
	case xproto.ExposeEvent:
		if b.open && e.Count == 0 {
			b.draw()
		}
	case xproto.MappingNotifyEvent:
		if e.Request != xproto.MappingPointer {
			b.grab()
		}
	}
}
