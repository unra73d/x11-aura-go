package files

import (
	"image"
	"strings"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

type button struct {
	label  string
	danger bool
	do     func()
}

// dialog asks something inside of the window.
type dialog struct {
	title, text string
	field       *ui.Field
	hint        string    // shown while nothing is typed
	list        *programs // to choose from; may be nil
	check       string    // a box to tick
	checked     bool
	buttons     []button // Escape is the first one, and Enter the last one unless it is dangerous
	accept      func(string) error
	bad         string
}

func (w *window) ask(d *dialog) {
	w.menu = nil
	w.preview = nil
	w.dialogs = append(w.dialogs, d)
	w.dirty = true
}

func (w *window) top() *dialog {
	if len(w.dialogs) == 0 {
		return nil
	}
	return w.dialogs[0]
}

// answer closes the dialog and runs a button.
func (w *window) answer(b button) {
	d := w.top()
	if d == nil {
		return
	}
	if d.accept != nil && b.do == nil && b.label != "Cancel" {
		if err := d.accept(strings.TrimSpace(d.field.String())); err != nil {
			d.bad = plainError(err)
			w.dirty = true
			return
		}
	}
	w.dialogs = w.dialogs[1:]
	if b.do != nil {
		b.do()
	}
	w.dirty = true
}

// prompt asks for a text. chosen is the part of it that typing replaces.
func (w *window) prompt(title, value, ok string, accept func(string) error) {
	f := ui.NewField(value)
	w.ask(&dialog{title: title, field: &f, accept: accept, buttons: []button{{"Cancel", false, nil}, {ok, false, nil}}})
}

func (w *window) drawDialog(img *image.RGBA) {
	d := w.top()
	if d == nil {
		return
	}
	ui.RoundRect(img, img.Rect, 0, w.shade())
	w.ClipSpots(0, image.Rectangle{}) // what is behind does not react
	const boxW, pad = 520, 22
	width := min(boxW, w.size.X-40)
	var lines []string
	for _, l := range strings.Split(d.text, "\n") {
		lines = append(lines, w.Thin.Wrap(l, 14, width-2*pad, 6)...)
	}
	h := 64 + 20*len(lines) + 58
	if d.field != nil {
		h += 44
	}
	if d.check != "" {
		h += 32
	}
	listH := 0
	if d.list != nil {
		listH = programH * max(1, min(8, (w.size.Y-h-40)/programH))
		h += listH + 14
	}
	at := image.Pt((w.size.X-width)/2, max(10, (w.size.Y-h)/3))
	r := image.Rectangle{Min: at, Max: at.Add(image.Pt(width, h))}
	ui.RoundRect(img, r.Inset(-1), 13, ui.Fade(w.Text, 0x40))
	ui.RoundRect(img, r, 12, w.Background)
	w.Bold.Left(img, w.Bold.Clip(d.title, 17, width-2*pad), at.X+pad, at.Y+30, 17, w.Text)
	y := at.Y + 62
	for _, l := range lines {
		w.Thin.Left(img, l, at.X+pad, y, 14, ui.Fade(w.Text, 0xd0))
		y += 20
	}
	if d.field != nil {
		box := image.Rect(at.X+pad, y-8, r.Max.X-pad, y+26)
		ui.RoundRect(img, box, 6, w.Highlight)
		if len(d.field.Text) == 0 {
			w.Thin.Left(img, d.hint, box.Min.X+16, (box.Min.Y+box.Max.Y)/2, 14, ui.Fade(w.Text, 0x70))
		}
		d.field.Draw(img, w.Thin, image.Rect(box.Min.X+10, box.Min.Y, box.Max.X-10, box.Max.Y), 15, w.Text, w.Accent)
		y += 44
	}
	if d.list != nil {
		d.list.search(d.field)
		w.drawPrograms(img, d.list, image.Rect(at.X+pad, y-8, r.Max.X-pad, y-8+listH), func() { w.answer(d.buttons[len(d.buttons)-1]) })
		y += listH + 14
	}
	if d.check != "" {
		box := image.Rect(at.X+pad, y-6, at.X+pad+18, y+12)
		w.Spot(image.Rect(box.Min.X, box.Min.Y-4, r.Max.X-pad, box.Max.Y+4), func() { d.checked = !d.checked })
		ui.RoundRect(img, box, 4, w.Highlight)
		if d.checked {
			ui.RoundRect(img, box.Inset(4), 2, w.Accent)
		}
		w.Thin.Left(img, d.check, box.Max.X+10, y+3, 14, w.Text)
		y += 32
	}
	if d.bad != "" {
		w.Thin.Left(img, w.Thin.Clip(d.bad, 13, width-2*pad), at.X+pad, r.Max.Y-58, 13, ui.Red)
	}
	x := r.Max.X - pad
	for i := len(d.buttons) - 1; i >= 0; i-- {
		b := d.buttons[i]
		bw := max(84, w.Bold.Width(b.label, 15)+28)
		col := w.Text
		if b.danger {
			col = ui.Red
		}
		w.ButtonIn(img, image.Rect(x-bw, r.Max.Y-46, x, r.Max.Y-14), b.label, col, func() { w.answer(b) })
		x -= bw + 8
	}
}

func (w *window) dialogKey(k ui.Key, t xproto.Timestamp) {
	d := w.top()
	last := d.buttons[len(d.buttons)-1]
	switch {
	case k.Sym == ui.KeyEscape:
		w.answer(d.buttons[0])
	case k.Sym == ui.KeyReturn:
		if !last.danger { // Enter alone never destroys anything
			w.answer(last)
		}
	case d.list != nil && d.list.key(k):
	case d.field != nil:
		d.bad = ""
		d.field.Press(w.x, w.win, k, t)
		if d.list != nil {
			if k.Code != codeV || !k.Ctrl {
				k.Text = k.Other
				d.list.other.Press(w.x, w.win, k, t)
			}
			d.list.search(d.field)
		}
	case d.check != "" && k.Text == ' ':
		d.checked = !d.checked
	}
}
