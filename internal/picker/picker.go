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
)

const (
	boxW   = 580
	fieldH = 56
	rowH   = ui.ChoiceHeight
	pad    = 8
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
	Hint   string                             // shown while nothing is typed
	Search func(text, other string) []*Choice // other is the same keys in the other keyboard layout
	Opened func()                             // before the first search; may be nil
	Closed func()                             // may be nil
	Delete func(*Choice)                      // what the Delete key does; may be nil

	x     *ui.X
	win   xproto.Window
	gc    xproto.Gcontext
	paint *ui.Paint

	held     ui.Hotkey // the hotkey that is grabbed
	open     bool
	rect     image.Rectangle
	field    ui.Field
	other    ui.Field // the same keys in the other layout
	found    []*Choice
	at, top  int // the chosen line, and the first visible one
	icons    map[*Choice]*image.RGBA
	question *Choice // waits for a second Enter
	failure  string
}

func New(x *ui.X, name string) *Box {
	b := &Box{x: x, Key: "none", Rows: 8}
	b.paint = ui.NewPaint(b.Theme)
	b.win, b.gc = x.Window(name, true, xproto.EventMaskExposure|xproto.EventMaskPropertyChange)
	x.SetType(b.win, "DIALOG")
	return b
}

func (b *Box) Window() xproto.Window { return b.win }

// Apply uses the changed settings.
func (b *Box) Apply() {
	b.Close()
	b.paint = ui.NewPaint(b.Theme)
	b.grab()
}

func (b *Box) grab() { b.held.Hold(b.x, b.Key, false) }

// Show opens the window. t is the time of the key press, or 0.
func (b *Box) Show(t xproto.Timestamp) {
	k, err := xproto.GrabKeyboard(b.x.Conn, true, b.x.Root, t, xproto.GrabModeAsync, xproto.GrabModeAsync).Reply()
	if err != nil || k.Status != xproto.GrabStatusSuccess {
		return // a menu of another program is open
	}
	s := b.x.PointerScreen()
	at := image.Pt((s.Min.X+s.Max.X-boxW)/2, s.Min.Y+s.Dy()/5)
	b.rect = image.Rectangle{Min: at, Max: at.Add(image.Pt(boxW, fieldH))}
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
	b.question, b.failure = nil, ""
	b.found = b.Search(b.field.String(), b.other.String())
	b.at, b.top = 0, 0
	b.resize()
}

func (b *Box) rows() int { return min(b.Rows, len(b.found)-b.top) }

func (b *Box) resize() {
	h := fieldH
	if n := min(b.Rows, len(b.found)); n > 0 {
		h += n*rowH + pad
	}
	b.rect.Max.Y = b.rect.Min.Y + h
	b.x.Move(b.win, b.rect)
}

func (b *Box) move(by int) {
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
	img, ok := b.icons[c]
	if !ok {
		if c.Icon != nil {
			img = c.Icon(ui.ChoiceIcon)
		}
		if img == nil {
			img = ui.LetterIcon(b.paint.Bold, c.Name, ui.ChoiceIcon)
		}
		b.icons[c] = img
	}
	return img
}

func (b *Box) draw() {
	p := b.paint
	img := p.Begin(image.Pt(b.rect.Dx(), b.rect.Dy()))
	bg := b.Theme.Background
	bg.A = max(bg.A, 0xec)
	p.Card(img, img.Rect, ui.CardStyle{Fill: bg, Border: true})
	head := image.Rect(20, 0, boxW-20, fieldH)
	switch {
	case b.failure != "":
		p.LabelIn(img, head, b.failure, ui.Body, ui.Left, b.Theme.Accent)
	case b.question != nil:
		p.LabelIn(img, head, b.question.Confirm+". Enter: yes, Esc: no", ui.Body, ui.Left, b.Theme.Accent)
	default:
		box := image.Rect(20, (fieldH-ui.ControlHeight)/2, boxW-20, (fieldH+ui.ControlHeight)/2)
		p.FieldBox(img, box, &b.field, b.Hint, true, nil)
	}
	from := p.Count()
	for i := range b.rows() {
		c := b.found[b.top+i]
		r := image.Rect(pad, fieldH+i*rowH, boxW-pad, fieldH+(i+1)*rowH)
		idx := b.top + i
		p.Choice(img, r, ui.ChoiceItem{Label: c.Name, Hint: c.Hint, Icon: b.icon(c), Selected: idx == b.at,
			Hit: image.Rect(0, fieldH+i*rowH, boxW, fieldH+(i+1)*rowH)}, func() {
			b.at = idx
			b.choose()
		})
	}
	p.ClipSpots(from, image.Rect(0, fieldH, boxW, fieldH+b.rows()*rowH))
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
	case k.Sym == ui.KeyReturn:
		b.choose()
	case k.Sym == ui.KeyDown, k.Sym == ui.KeyTab && !k.Shift:
		b.move(1)
	case k.Sym == ui.KeyUp, k.Sym == ui.KeyTab:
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
		if b.field.String() != before {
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
			if e.Detail == b.held.Code && e.State&(xproto.ModMaskShift|xproto.ModMaskControl|xproto.ModMask1|xproto.ModMask4) == b.held.Mods {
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
		if b.open {
			changed := b.paint.Point(e.EventX, e.EventY)
			if i := b.rowAt(e.EventX, e.EventY); i >= 0 && i != b.at {
				b.at, b.question = i, nil
				changed = true
			}
			if changed {
				b.draw()
			}
		}
	case xproto.ButtonPressEvent:
		if !b.open {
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
			b.paint.Click(e.EventX, e.EventY)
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
