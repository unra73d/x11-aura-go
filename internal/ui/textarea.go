package ui

import "image"

// TextSpan is a piece of a row, at X from the left of the text area, between tabs.
type TextSpan struct {
	X    int
	Text string
	Px   int
}

// TextRow is one laid-out row of a text area. Its places are relative to the
// rectangle of the area.
type TextRow struct {
	Y     int
	Spans []TextSpan
	Sel   image.Rectangle // where the row is selected, or empty
	Caret int             // the caret in the row, or -1
}

// TextBar is how far a text area is scrolled: the first row that is seen, the
// rows that fit and all of them.
type TextBar struct {
	Top, Seen, All int
}

// TextArea is the picture of a text: the lines that a window laid out, its
// selection, its caret and its scroll bar. The control draws it and owns no
// editing.
type TextArea struct {
	Font *Fonts // regular face; Thin when nil
	Px   int    // text size, for the caret
	RowH int
	Rows []TextRow
	Bar  TextBar
}

// TextArea draws the laid-out rows inside r, clipped to r, with the selection,
// the caret and the scroll bar.
func (p *Paint) TextArea(img *image.RGBA, r image.Rectangle, ta TextArea) {
	if r.Empty() {
		return
	}
	fs := ta.Font
	if fs == nil {
		fs = p.Thin
	}
	part, _ := img.SubImage(r).(*image.RGBA)
	for _, row := range ta.Rows {
		y := r.Min.Y + row.Y
		if !row.Sel.Empty() {
			RoundRect(part, row.Sel.Add(r.Min), 2, Fade(p.Accent, fadeTextAreaSel))
		}
		mid := y + ta.RowH/2
		for _, s := range row.Spans {
			if s.Text != "" {
				fs.Left(part, s.Text, r.Min.X+s.X, mid, s.Px, p.Text)
			}
		}
		if row.Caret >= 0 {
			x := r.Min.X + row.Caret
			RoundRect(part, image.Rect(x, mid-ta.Px*2/3, x+2, mid+ta.Px*2/3), 0, p.Accent)
		}
	}
	b := ta.Bar
	if b.All > b.Seen && b.Seen > 0 {
		long := max(24, r.Dy()*b.Seen/(b.All+b.Seen))
		y := r.Min.Y + (r.Dy()-long)*max(0, min(b.Top, b.All-1))/max(1, b.All-1)
		RoundRect(img, image.Rect(r.Max.X-7, y, r.Max.X-3, y+long), ScrollRadius, p.Highlight)
	}
}
