package ui

import (
	"image"
	"unicode/utf8"

	"github.com/jezek/xgb/xproto"
)

// Secret is a one-line input for a secret text. It owns the text, the cursor,
// the editing keys and whether the text is covered.
type Secret struct {
	field  Field
	masked bool
}

// NewSecret starts an empty secret input that takes no more than limit
// characters, or as many as a Field if limit is not above zero.
func NewSecret(limit int) Secret {
	s := Secret{masked: true}
	if limit > 0 {
		s.field.max = limit
	}
	s.Wipe()
	return s
}

// SetMasked covers or shows the text.
func (s *Secret) SetMasked(on bool) { s.masked = on }

// ToggleMasked covers or shows the text.
func (s *Secret) ToggleMasked() { s.masked = !s.masked }

// SetASCII makes the input take only printable ASCII.
func (s *Secret) SetASCII(on bool) { s.field.ascii = on }

// Len is the number of characters.
func (s *Secret) Len() int { return len(s.field.Text) }

// String is the text, whether it is shown or covered.
func (s *Secret) String() string { return s.field.String() }

// Bytes is a copy of the text as UTF-8, for the caller to wipe after use.
func (s *Secret) Bytes() []byte {
	b := make([]byte, 0, len(s.field.Text)*utf8.UTFMax)
	for _, r := range s.field.Text {
		b = utf8.AppendRune(b, r)
	}
	return b
}

// Wipe clears the text and its memory.
func (s *Secret) Wipe() {
	clear(s.field.Text[:cap(s.field.Text)])
	n := max(16, s.field.limit()) + 8
	s.field.Text = make([]rune, 0, n)
	s.field.At = 0
}

// Press edits the text and reports whether the key meant something. Pasting ends in Paste.
func (s *Secret) Press(x *X, w xproto.Window, k Key, t xproto.Timestamp) bool {
	if k.Ctrl && (k.Code == 30 || k.Sym == KeyBackspace) { // Ctrl+U, in any layout, or Ctrl+Backspace
		s.Wipe()
		return true
	}
	return s.field.Press(x, w, k, t)
}

// Paste takes the text that has arrived with a SelectionNotify event.
func (s *Secret) Paste(x *X, w xproto.Window) {
	s.field.Paste(x, w)
}

// SecretBox draws the rounded box around a secret input, with a hint while it
// is empty. active shows the cursor. A click calls do, if there is one.
func (p *Paint) SecretBox(img *image.RGBA, r image.Rectangle, s *Secret, hint string, active bool, do func()) {
	in := image.Rect(r.Min.X+FieldPadLeft, r.Min.Y, r.Max.X-FieldPadRight, r.Max.Y)
	p.SecretBoxIn(img, r, in, s, hint, active, do)
}

// SecretBoxIn is SecretBox with the input drawn inside text, for a box that
// keeps room for a mark or another part of the window.
func (p *Paint) SecretBoxIn(img *image.RGBA, r, text image.Rectangle, s *Secret, hint string, active bool, do func()) {
	f := s.field
	if s.masked {
		f.Text = make([]rune, len(s.field.Text))
		for i := range f.Text {
			f.Text[i] = '•'
		}
	}
	p.fieldBoxIn(img, r, text, &f, hint, active, 0, 0, do)
}
