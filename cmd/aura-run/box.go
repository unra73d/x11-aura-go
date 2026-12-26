package main

import (
	"image"
	"log"
	"runtime/debug"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/ui"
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

// box is the window with the text field and the list.
type box struct {
	x          *ui.X
	cfg        *Config
	win        xproto.Window
	gc         xproto.Gcontext
	bold, thin *ui.Fonts

	open     bool
	rect     image.Rectangle
	field    ui.Field
	other    ui.Field // the same keys in the other layout
	all      []*choice
	found    []*choice
	at, top  int // the chosen line, and the first visible one
	used     map[string]int
	icons    map[*choice]*image.RGBA
	question *choice // waits for a second Enter
	failure  string
}

func newBox(x *ui.X, cfg *Config) *box {
	b := &box{x: x}
	b.win, b.gc = x.Window("aura-run", true, xproto.EventMaskExposure)
	x.SetType(b.win, "DIALOG")
	b.setConfig(cfg)
	return b
}

func (b *box) setConfig(cfg *Config) {
	b.cfg = cfg
	b.bold, b.thin = ui.OpenFonts(cfg.Font, true), ui.OpenFonts(cfg.Font, false)
}

func (b *box) grab() {
	b.x.UngrabAll()
	if b.cfg.Key == "none" {
		return
	}
	mods, sym, _ := ui.ParseHotkey(b.cfg.Key)
	if err := b.x.Grab(mods, sym); err != nil {
		log.Printf("key %s: %v", b.cfg.Key, err)
	}
}

func (b *box) show(t xproto.Timestamp) {
	k, err := xproto.GrabKeyboard(b.x.Conn, true, b.x.Root, t, xproto.GrabModeAsync, xproto.GrabModeAsync).Reply()
	if err != nil || k.Status != xproto.GrabStatusSuccess {
		return // a menu of another program is open
	}
	s := b.x.PointerScreen()
	at := image.Pt((s.Min.X+s.Max.X-boxW)/2, s.Min.Y+s.Dy()/5)
	b.rect = image.Rectangle{Min: at, Max: at.Add(image.Pt(boxW, fieldH))}
	b.field, b.other = ui.Field{}, ui.Field{}
	b.all = append(appChoices(), sessionChoices()...)
	b.used = loadUsed()
	b.icons = map[*choice]*image.RGBA{}
	b.open = true
	b.update()
	b.x.Raise(b.win)
	b.draw()
	// The window exists now, so clicks can go to it.
	xproto.GrabPointer(b.x.Conn, false, b.win, xproto.EventMaskButtonPress|xproto.EventMaskPointerMotion,
		xproto.GrabModeAsync, xproto.GrabModeAsync, 0, 0, t).Reply()
}

func (b *box) close() {
	if !b.open {
		return
	}
	b.open = false
	b.question, b.failure = nil, ""
	b.all, b.found, b.icons = nil, nil, nil
	xproto.UngrabKeyboard(b.x.Conn, 0)
	xproto.UngrabPointer(b.x.Conn, 0)
	xproto.UnmapWindow(b.x.Conn, b.win)
	b.x.Sync()
	debug.FreeOSMemory()
}

// update searches again and fits the window to the list.
func (b *box) update() {
	b.question, b.failure = nil, ""
	b.found = search(b.all, b.field.String(), b.other.String(), b.used)
	if c := commandChoice(b.field.String()); c != nil {
		b.found = append(b.found, c)
	}
	b.at, b.top = 0, 0
	b.resize()
}

func (b *box) rows() int { return min(b.cfg.Rows, len(b.found)-b.top) }

func (b *box) resize() {
	h := fieldH
	if n := min(b.cfg.Rows, len(b.found)); n > 0 {
		h += n*rowH + pad
	}
	b.rect.Max.Y = b.rect.Min.Y + h
	b.x.Move(b.win, b.rect)
}

func (b *box) move(by int) {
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
	b.top = max(min(b.top, b.at), b.at-b.cfg.Rows+1)
	b.draw()
}

func (b *box) choose() {
	if b.at >= len(b.found) {
		return
	}
	c := b.found[b.at]
	if c.confirm != "" && b.question != c {
		b.question = c
		b.draw()
		return
	}
	if err := c.run(); err != nil {
		b.failure = err.Error()
		b.draw()
		return
	}
	if c.id != "" {
		if err := saveUsed(b.used, c.id); err != nil {
			log.Print(err)
		}
	}
	b.close()
}

func (b *box) icon(c *choice) *image.RGBA {
	img, ok := b.icons[c]
	if !ok {
		img = ui.LoadIcon(apps.FindIcon(c.icon, b.cfg.IconTheme, iconSize), iconSize)
		if img == nil {
			img = ui.LetterIcon(b.bold, c.name, iconSize)
		}
		b.icons[c] = img
	}
	return img
}

func (b *box) draw() {
	img := image.NewRGBA(image.Rect(0, 0, b.rect.Dx(), b.rect.Dy()))
	bg := b.cfg.Background
	bg.A = max(bg.A, 0xec)
	ui.RoundRect(img, img.Rect, 14, bg)
	dim := b.cfg.Text
	dim.A = 0x90
	line := image.Rect(20, 0, boxW-20, fieldH)
	switch {
	case b.failure != "":
		b.thin.Left(img, b.thin.Clip(b.failure, namePx, line.Dx()), line.Min.X, fieldH/2, namePx, b.cfg.Accent)
	case b.question != nil:
		b.thin.Left(img, b.question.confirm+". Enter: yes, Esc: no", line.Min.X, fieldH/2, namePx, b.cfg.Accent)
	default:
		if len(b.field.Text) == 0 {
			b.thin.Left(img, "Find a program or type a command", line.Min.X+6, fieldH/2, queryPx-2, dim)
		}
		b.field.Draw(img, b.thin, line, queryPx, b.cfg.Text, b.cfg.Accent)
	}
	for i := range b.rows() {
		c := b.found[b.top+i]
		r := image.Rect(pad, fieldH+i*rowH, boxW-pad, fieldH+(i+1)*rowH)
		if b.top+i == b.at {
			ui.RoundRect(img, r, 8, b.cfg.Highlight)
		}
		mid := (r.Min.Y + r.Max.Y) / 2
		ui.DrawIcon(img, b.icon(c), image.Rect(r.Min.X+10, mid-iconSize/2, r.Min.X+10+iconSize, mid+iconSize/2))
		x := r.Min.X + 10 + iconSize + 12
		hint := b.thin.Clip(c.hint, hintPx, boxW/3)
		hw := b.thin.Width(hint, hintPx)
		b.thin.Left(img, b.thin.Clip(c.name, namePx, r.Max.X-x-hw-24), x, mid, namePx, b.cfg.Text)
		if c.hint != "" {
			b.thin.Left(img, hint, r.Max.X-hw-12, mid, hintPx, dim)
		}
	}
	b.x.Put(b.win, b.gc, img)
}

func (b *box) rowAt(x, y int16) int {
	i := (int(y) - fieldH) / rowH
	if x < 0 || int(x) >= boxW || int(y) < fieldH || i >= b.rows() {
		return -1
	}
	return b.top + i
}

func (b *box) key(e xproto.KeyPressEvent) {
	k := b.x.Key(e)
	switch {
	case k.Sym == ui.KeyEscape && (b.question != nil || b.failure != ""):
		b.question, b.failure = nil, ""
		b.draw()
	case k.Sym == ui.KeyEscape:
		b.close()
	case k.Sym == ui.KeyReturn:
		b.choose()
	case k.Sym == ui.KeyDown, k.Sym == ui.KeyTab && !k.Shift:
		b.move(1)
	case k.Sym == ui.KeyUp, k.Sym == ui.KeyTab:
		b.move(-1)
	case k.Sym == ui.KeyPageDown:
		b.move(b.cfg.Rows)
	case k.Sym == ui.KeyPageUp:
		b.move(-b.cfg.Rows)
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

func (b *box) handle(ev xgb.Event) {
	switch e := ev.(type) {
	case xproto.KeyPressEvent:
		if b.open {
			if name := ui.HotkeyName(e.State, b.x.Key(e).Sym); name != "" && name == b.cfg.Key {
				b.close() // the hotkey again
				return
			}
			b.key(e)
		} else {
			b.show(e.Time)
		}
	case xproto.ClientMessageEvent:
		if e.Type == b.x.Atom(showMsg) && !b.open {
			b.show(0)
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
		if i := b.rowAt(e.EventX, e.EventY); b.open && i >= 0 && i != b.at {
			b.at, b.question = i, nil
			b.draw()
		}
	case xproto.ButtonPressEvent:
		if !b.open {
			return
		}
		inside := (image.Point{X: int(e.EventX), Y: int(e.EventY)}).In(image.Rect(0, 0, boxW, b.rect.Dy()))
		switch {
		case !inside:
			b.close()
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
