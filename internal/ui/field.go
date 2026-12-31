package ui

import (
	"image"
	"image/color"
	"slices"
	"strings"
	"unicode"

	"github.com/jezek/xgb/xproto"
)

// Field is a line of text being edited.
type Field struct {
	Text  []rune
	At    int  // the cursor
	max   int  // characters, or 0 for the default
	ascii bool // takes only printable ASCII
}

func NewField(s string) Field { r := []rune(s); return Field{Text: r, At: len(r)} }

func (f *Field) limit() int {
	if f.max > 0 {
		return f.max
	}
	return 1000
}

func (f *Field) String() string { return string(f.Text) }

// Insert adds what can be shown on one line.
func (f *Field) Insert(s string) {
	add := []rune(strings.Map(func(r rune) rune {
		if f.ascii {
			if r < ' ' || r > '~' {
				return -1
			}
			return r
		}
		if r == '\n' || r == '\t' {
			return ' '
		}
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, strings.TrimRight(s, "\r\n")))
	add = add[:min(len(add), max(0, f.limit()-len(f.Text)))]
	f.Text = slices.Insert(f.Text, f.At, add...)
	f.At += len(add)
}

func (f *Field) word(back bool) int {
	i, step, at := f.At, 1, func(i int) rune { return f.Text[i] }
	if back {
		step, at = -1, func(i int) rune { return f.Text[i-1] }
	}
	in := func(i int) bool { return back && i > 0 || !back && i < len(f.Text) }
	for in(i) && at(i) == ' ' {
		i += step
	}
	for in(i) && at(i) != ' ' {
		i += step
	}
	return i
}

// Press edits the text and reports whether the key meant something. Pasting ends in Paste.
func (f *Field) Press(x *X, w xproto.Window, k Key, t xproto.Timestamp) bool {
	left, right := max(0, f.At-1), min(len(f.Text), f.At+1)
	if k.Ctrl {
		left, right = f.word(true), f.word(false)
	}
	switch {
	case k.Sym == KeyBackspace:
		f.Text = slices.Delete(f.Text, left, f.At)
		f.At = left
	case k.Sym == KeyDelete:
		f.Text = slices.Delete(f.Text, f.At, right)
	case k.Sym == KeyLeft:
		f.At = left
	case k.Sym == KeyRight:
		f.At = right
	case k.Sym == KeyHome:
		f.At = 0
	case k.Sym == KeyEnd:
		f.At = len(f.Text)
	case k.Ctrl && k.Code == 55: // V, in any layout
		xproto.ConvertSelection(x.Conn, w, x.Atom("CLIPBOARD"), x.Atom("UTF8_STRING"), x.Atom("AURA_PASTE"), t)
	case k.Ctrl && k.Code == 30: // U
		f.Text, f.At = f.Text[f.At:], 0
	case k.Text != 0:
		f.Insert(string(k.Text))
	default:
		return false
	}
	return true
}

// Paste takes the text that has arrived with a SelectionNotify event.
func (f *Field) Paste(x *X, w xproto.Window) {
	f.Insert(string(x.Prop(w, "AURA_PASTE", 1024)))
	xproto.DeleteProperty(x.Conn, w, x.Atom("AURA_PASTE"))
}

// Draw shows the text in r, moved so that the cursor is visible.
func (f *Field) Draw(img *image.RGBA, fs *Fonts, r image.Rectangle, px int, text, cursor color.NRGBA) {
	f.DrawSel(img, fs, r, px, text, cursor, color.NRGBA{}, 0, 0)
}

// DrawSel shows the text in r, moved so that the cursor is visible, with the
// runes between from and to marked as chosen.
func (f *Field) DrawSel(img *image.RGBA, fs *Fonts, r image.Rectangle, px int, text, cursor, mark color.NRGBA, from, to int) {
	if r.Empty() {
		return
	}
	start := 0
	for start < f.At && fs.Width(string(f.Text[start:f.At]), px) > r.Dx()-4 {
		start++
	}
	part, _ := img.SubImage(r).(*image.RGBA)
	mid := (r.Min.Y + r.Max.Y) / 2
	if mark.A > 0 && to > from {
		lo, hi := max(from, start), min(to, len(f.Text))
		if hi > lo {
			x0 := r.Min.X + fs.Width(string(f.Text[start:lo]), px)
			x1 := x0 + fs.Width(string(f.Text[lo:hi]), px)
			RoundRect(part, image.Rect(x0-2, mid-px*2/3, x1+1, mid+px*2/3), 2, mark)
		}
	}
	fs.Left(part, string(f.Text[start:]), r.Min.X, mid, px, text)
	if cursor.A > 0 {
		x := r.Min.X + fs.Width(string(f.Text[start:f.At]), px)
		RoundRect(img, image.Rect(x, mid-px*2/3, x+2, mid+px*2/3), 0, cursor)
	}
}
