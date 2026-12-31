package notes

import (
	"image"
	"image/color"
	"image/draw"
	"math"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/light"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"golang.org/x/image/math/fixed"
)

func (w *window) px() int   { return 15 + w.Zoom }
func (w *window) rowH() int { return w.px() * 3 / 2 }

// page is where the text is.
func (w *window) page() image.Rectangle {
	return image.Rect(pad, headH+8, w.size.X-pad, w.size.Y-footH)
}

func (w *window) pageRows() int { return max(2, w.page().Dy()/w.rowH()) }

// step is the pen after a character. Tabs go to the next of their places.
func (w *window) step(pen fixed.Int26_6, r rune) fixed.Int26_6 {
	if r == '\t' {
		stop := max(1, 4*w.Thin.Advance('0', w.px()))
		return (pen/stop + 1) * stop
	}
	return pen + w.Thin.Advance(r, w.px())
}

// rowsOf breaks a line, best between words. It gives where the rows begin.
func (w *window) rowsOf(line int) []int {
	t, wide := w.tab(), w.page().Dx()
	key := wide<<8 | w.px()
	if w.NoWrap {
		key = -1
	}
	if t.wide != key {
		t.wide = key
		clear(t.rows)
	}
	if t.rows[line] != nil {
		return t.rows[line]
	}
	if w.NoWrap {
		t.rows[line] = []int{0}
		return t.rows[line]
	}
	l := t.lines[line]
	rows, limit := []int{0}, fixed.I(max(40, wide))
	pen, space := fixed.Int26_6(0), 0
	for i := 0; i < len(l); i++ {
		next := w.step(pen, l[i])
		if l[i] == ' ' || l[i] == '\t' {
			space = i + 1 // it may stand outside
		} else if from := rows[len(rows)-1]; next > limit && i > from {
			if space <= from {
				space = i
			}
			rows = append(rows, space)
			i, pen = space-1, 0
			continue
		}
		pen = next
	}
	t.rows[line] = rows
	return rows
}

// rowOf tells in which row of its line a place is.
func (w *window) rowOf(p pos) (row, from, to int) {
	rows := w.rowsOf(p.Line)
	for row = len(rows) - 1; row > 0 && rows[row] > p.Col; row-- {
	}
	to = len(w.tab().lines[p.Line])
	if row+1 < len(rows) {
		to = rows[row+1]
	}
	return row, rows[row], to
}

func (w *window) xOf(p pos) int {
	_, from, _ := w.rowOf(p)
	pen := fixed.Int26_6(0)
	for _, r := range w.tab().lines[p.Line][from:p.Col] {
		pen = w.step(pen, r)
	}
	return pen.Round()
}

// colAt finds the character of a row that is next to x.
func (w *window) colAt(line, row, x int) int {
	rows, l := w.rowsOf(line), w.tab().lines[line]
	row = min(row, len(rows)-1)
	to := len(l)
	if row+1 < len(rows) {
		to = rows[row+1] - 1 // behind it is the next row
	}
	pen := fixed.Int26_6(0)
	for c := rows[row]; c < to; c++ {
		next := w.step(pen, l[c])
		if fixed.I(x) < (pen+next)/2 {
			return c
		}
		pen = next
	}
	return to
}

// walk goes some rows down or up from a row. Col is the row here.
func (w *window) walk(p pos, by int) pos {
	for ; by > 0; by-- {
		if p.Col+1 < len(w.rowsOf(p.Line)) {
			p.Col++
		} else if p.Line+1 < len(w.tab().lines) {
			p = pos{p.Line + 1, 0}
		} else {
			break
		}
	}
	for ; by < 0; by++ {
		if p.Col > 0 {
			p.Col--
		} else if p.Line > 0 {
			p = pos{p.Line - 1, len(w.rowsOf(p.Line-1)) - 1}
		} else {
			break
		}
	}
	return p
}

func (w *window) vertical(p pos, by int) pos {
	t := w.tab()
	if t.keepColumn < 0 {
		t.keepColumn = w.xOf(p)
	}
	row, _, _ := w.rowOf(p)
	from := pos{p.Line, row}
	to := w.walk(from, by)
	if to == from { // at the end already
		if by < 0 {
			return pos{}
		}
		return t.end()
	}
	return pos{to.Line, w.colAt(to.Line, to.Col, t.keepColumn)}
}

func (w *window) rowEnd(p pos, end bool) pos {
	_, from, to := w.rowOf(p)
	if !end {
		return pos{p.Line, from}
	}
	if to < len(w.tab().lines[p.Line]) {
		to--
	}
	return pos{p.Line, to}
}

// fix keeps the first row in the text, which may have changed.
func (w *window) fix() {
	t := w.tab()
	t.Top.Line = max(0, min(t.Top.Line, len(t.lines)-1))
	t.Top.Col = max(0, min(t.Top.Col, len(w.rowsOf(t.Top.Line))-1))
}

func (w *window) roll(by int) {
	w.fix()
	t := w.tab()
	t.Top = w.walk(t.Top, by)
	w.dirty = true
}

// slide moves the page to the side, if lines do not break.
func (w *window) slide(by int) {
	if w.NoWrap {
		t := w.tab()
		t.Left, w.dirty = max(0, t.Left+by), true
	}
}

// see moves the page so that the cursor is on it.
func (w *window) see() {
	w.fix()
	t := w.tab()
	row, _, _ := w.rowOf(t.at)
	at := pos{t.at.Line, row}
	if at.before(t.Top) {
		t.Top = at
	} else if first := w.walk(at, 1-w.pageRows()); t.Top.before(first) {
		t.Top = first
	}
	if w.NoWrap {
		x, wide := w.xOf(t.at), w.page().Dx()
		if x < t.Left {
			t.Left = max(0, x-wide/3)
		} else if x > t.Left+wide-4 {
			t.Left = x - wide*2/3
		}
	} else {
		t.Left = 0
	}
	w.dirty = true
}

func (w *window) placeAt(p image.Point) pos {
	w.fix()
	r := w.page()
	n := max(0, p.Y-r.Min.Y) / w.rowH()
	at := w.walk(w.tab().Top, n)
	return pos{at.Line, w.colAt(at.Line, at.Col, p.X-r.Min.X+w.tab().Left)}
}

func (w *window) draw() {
	if !w.dirty {
		return
	}
	w.dirty = false
	img := w.Begin(w.size)
	draw.Draw(img, img.Rect, image.NewUniform(w.Background), image.Point{}, draw.Src)
	w.drawText(img)
	w.drawHead(img)
	w.drawFoot(img)
	w.drawMenu(img)
	w.x.Put(w.win, w.gc, img)
	title := w.tab().name() + " – Notes"
	if t := w.tab(); t.Path != "" && t.Changed {
		title = "• " + title
	}
	if title != w.title {
		w.title = title
		w.x.SetStr(w.win, "_NET_WM_NAME", "UTF8_STRING", title)
	}
}

func (w *window) drawText(img *image.RGBA) {
	w.fix()
	t, page, h := w.tab(), w.page(), w.rowH()
	a, b := t.selection()
	at := t.Top
	cursorRow, _, _ := w.rowOf(t.at)
	x0, right := page.Min.X-t.Left, fixed.I(t.Left+w.size.X)
	clip := image.Rect(0, headH, w.size.X, page.Max.Y)
	if t.Left > 0 {
		clip.Min.X = pad - 4
	}
	area := image.Rect(clip.Min.X, page.Min.Y, w.size.X, page.Max.Y)
	rows := make([]ui.TextRow, 0, w.pageRows()+1)
	for y := page.Min.Y; y < page.Max.Y; y += h {
		rowsOf, l := w.rowsOf(at.Line), t.lines[at.Line]
		from, to := rowsOf[at.Col], len(l)
		if at.Col+1 < len(rowsOf) {
			to = rowsOf[at.Col+1]
		}
		pen, start, begin := fixed.Int26_6(0), from, 0
		sel, end := -1, 0
		for c := from; c <= to && pen < right; c++ {
			if p := (pos{at.Line, c}); !p.before(a) && p.before(b) {
				if sel < 0 {
					sel = pen.Round()
				}
				end = pen.Round() + 6 // a line end that is selected
				if c < to {
					end = w.step(pen, l[c]).Round()
				}
			}
			if c < to {
				pen = w.step(pen, l[c])
			}
		}
		row := ui.TextRow{Y: y - area.Min.Y, Caret: -1}
		if sel >= 0 {
			row.Sel = image.Rect(
				max(0, x0+sel)-area.Min.X, y-area.Min.Y,
				min(w.size.X, x0+min(end, t.Left+page.Dx()+8))-area.Min.X, y+h-area.Min.Y)
		}
		pen = 0
		for c := from; c <= to; c++ { // the pieces between tabs
			if c == to || l[c] == '\t' || pen >= right {
				if start < c {
					row.Spans = append(row.Spans, ui.TextSpan{X: x0 + begin - area.Min.X, Text: string(l[start:c]), Px: w.px()})
				}
				if c < to {
					begin, start = w.step(pen, l[c]).Round(), c+1
				}
				if pen >= right {
					break
				}
			}
			if c < to {
				if pen = w.step(pen, l[c]); pen.Round() < t.Left && start <= c { // all of it is outside
					begin, start = pen.Round(), c+1
				}
			}
		}
		if at == (pos{t.at.Line, cursorRow}) && w.bar == nil {
			x := x0 + min(w.xOf(t.at), t.Left+page.Dx()+4)
			row.Caret = x - area.Min.X
		}
		rows = append(rows, row)
		next := w.walk(at, 1)
		if next == at {
			break
		}
		at = next
	}
	n := len(t.lines)
	w.TextArea(img, area, ui.TextArea{Font: w.Thin, Px: w.px(), RowH: h, Rows: rows,
		Bar: ui.TextBar{Top: t.Top.Line, Seen: w.pageRows(), All: n}})
}

const tabW = 168

// strip is where the tabs are. It ends before the buttons.
func (w *window) strip() image.Rectangle {
	plus, _, _ := w.headButtons()
	return image.Rect(8, 0, max(8, plus.Min.X-6), headH)
}

// headButtons are the three buttons at the end of the tab strip.
func (w *window) headButtons() (plus, play, menu image.Rectangle) {
	b, y := ui.IconButtonSize, (headH-ui.IconButtonSize)/2
	menu = image.Rect(w.size.X-6-b, y, w.size.X-6, y+b)
	play = image.Rect(menu.Min.X-4-b, y, menu.Min.X-4, y+b)
	plus = image.Rect(play.Min.X-4-b, y, play.Min.X-4, y+b)
	return plus, play, menu
}

// slideTabs moves the tabs under the strip, without choosing another one.
func (w *window) slideTabs(by int) {
	w.moved = max(0, min(w.moved+by, len(w.Tabs)*tabW-w.strip().Dx()))
	w.dirty = true
}

const iconMenu = `<path d="M5 7h14M5 12h14M5 17h14"/>`

func (w *window) drawHead(img *image.RGBA) {
	// The strip is a bit lighter, and the active tab is a part of the page.
	ui.RoundRect(img, image.Rect(0, 0, w.size.X, headH), 0, ui.Fade(w.Highlight, w.Highlight.A/3))
	plus, play, more := w.headButtons()
	strip, n := w.strip(), len(w.Tabs)
	if w.shown != w.tab() || w.count != n { // another one is active, so it must be seen
		w.shown, w.count = w.tab(), n
		w.moved = max(min(w.moved, w.Active*tabW), (w.Active+1)*tabW-strip.Dx())
	}
	w.slideTabs(0) // there may be fewer now, or more room
	w.dirty = false
	from := w.Count()
	part := img.SubImage(strip).(*image.RGBA)
	w.tabs = w.tabs[:0]
	for i, t := range w.Tabs {
		x0 := strip.Min.X + i*tabW - w.moved
		r := image.Rect(x0, 7, x0+tabW-2, headH)
		w.tabs = append(w.tabs, r.Intersect(strip))
		if !r.Overlaps(strip) {
			continue
		}
		hover := w.Spot(r, func() { w.pick(i) })
		text := ui.Fade(w.Text, 0x90)
		if i == w.Active {
			w.Card(part, r, ui.CardStyle{Fill: w.Background})
			w.shine(part, r)
			text = w.Text
		} else if hover {
			w.Card(part, r, ui.CardStyle{Fill: w.Background, Hover: true})
		}
		x := r.Min.X + ui.ChoicePad
		if t.Path != "" && t.Changed { // the file does not have it yet
			ui.RoundRect(part, image.Rect(x, 20, x+6, 26), 3, w.Accent)
			x += 11
		}
		cross := image.Rect(r.Max.X-23, 14, r.Max.X-6, 31)
		w.LabelIn(part, image.Rect(x, r.Min.Y, cross.Min.X-4, r.Max.Y), t.name(), ui.Small, ui.Left, text)
		w.ButtonAs(part, cross, "×", ui.ButtonStyle{Kind: ui.Quiet}, func() { w.closeTab(i) })
	}
	w.ClipSpots(from, strip)
	// A soft edge tells that there are more.
	soft := func(edge, step int) {
		for d := range 22 {
			c := ui.Fade(w.Background, uint8(0xd0*(22-d)/22))
			ui.RoundRect(part, image.Rect(edge+d*step, 0, edge+d*step+1, headH), 0, c)
		}
	}
	if w.moved > 0 {
		soft(strip.Min.X, 1)
	}
	if n*tabW-w.moved > strip.Dx() {
		soft(strip.Max.X-1, -1)
	}
	w.ButtonAs(img, plus, "+", ui.ButtonStyle{Kind: ui.Quiet}, w.newTab)
	w.drawPlay(img, play)
	w.IconButton(img, more, iconMenu, ui.IconButtonStyle{On: w.menu != nil}, w.mainMenu)
}

// shine puts the colours of the aura on the upper edge of the active tab. They stand still.
func (w *window) shine(img *image.RGBA, r image.Rectangle) {
	p := light.Of(w.Theme)
	for x := max(r.Min.X, img.Rect.Min.X); x < min(r.Max.X, img.Rect.Max.X); x++ {
		at := (float64(x-r.Min.X) + .5) / float64(r.Dx())
		band := at * (light.Bands - 1)
		i := min(int(band), light.Bands-2)
		var c [3]uint8
		for k := range c {
			v := p[i][k] + (p[i+1][k]-p[i][k])*(band-float64(i))
			c[k] = uint8(255 * max(0, min(1, v)))
		}
		ends := math.Sin(at * math.Pi) // round corners, and no hard end
		for y := range 14 {
			a := .3 * math.Exp(-float64(y)/4)
			if y < 2 {
				a = .9
			}
			ui.Blend(img, x, r.Min.Y+y, color.NRGBA{c[0], c[1], c[2], 0xff}, a*math.Sqrt(ends))
		}
	}
}

func (w *window) drawFoot(img *image.RGBA) {
	top := w.size.Y - footH
	right := w.size.X - pad
	if b := w.bar; b != nil {
		ui.RoundRect(img, image.Rect(0, top, w.size.X, w.size.Y), 0, w.Highlight)
		labelW := w.TextWidth(b.label, ui.Small)
		w.LabelIn(img, image.Rect(pad, top, pad+labelW, w.size.Y), b.label, ui.Small, ui.Left, w.Accent)
		if b.with != nil {
			for _, q := range []struct {
				label string
				do    func()
			}{{"All", w.replaceAll}, {"Replace", func() { b.second = true; b.enter(false) }}} {
				bw := w.ButtonWidth(q.label, ui.Quiet)
				r := image.Rect(right-bw, top+2, right, w.size.Y-2)
				w.ButtonAs(img, r, q.label, ui.ButtonStyle{Kind: ui.Quiet}, q.do)
				right = r.Min.X - 4
			}
		}
		if w.note != "" {
			note := w.ClipText(w.note, ui.Hint, w.size.X/4)
			nw := w.TextWidth(note, ui.Hint)
			w.LabelIn(img, image.Rect(right-nw, top, right, w.size.Y), note, ui.Hint, ui.Right, ui.Red)
			right -= nw + 14
		}
		x := pad + labelW + 12
		if b.with == nil {
			w.FieldBox(img, image.Rect(x, top, right, w.size.Y), &b.field, "", true, nil)
			return
		}
		label := w.TextWidth("With", ui.Small) + 24
		half := (right - x - label) / 2
		w.LabelIn(img, image.Rect(x+half+12, top, x+half+label, w.size.Y), "With", ui.Small, ui.Left, w.Accent)
		for i, f := range []*ui.Field{&b.field, b.with} {
			r := image.Rect(x, top, x+half, w.size.Y).Add(image.Pt(i*(half+label), 0))
			w.FieldBox(img, r, f, "", b.second == (i == 1), func() { b.second = i == 1 })
		}
		return
	}
	dim := ui.Fade(w.Text, 0x80)
	s := w.status()
	sw := w.TextWidth(s, ui.Hint)
	w.LabelIn(img, image.Rect(right-sw, top, right, w.size.Y), s, ui.Hint, ui.Right, dim)
	right -= sw
	note, c := w.note, dim
	switch t := w.tab(); {
	case note != "" && w.bad:
		c = ui.Red
	case note != "":
	case t.Path != "":
		note = conf.Tilde(t.Path)
	default:
		note = "Kept by itself, no need to save"
	}
	w.LabelIn(img, image.Rect(pad, top, right-16, w.size.Y), note, ui.Hint, ui.Left, c)
}
