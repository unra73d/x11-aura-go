package ui

import (
	"image"
	"image/color"
)

// MenuMark is the mark in front of a row of a menu.
type MenuMark uint8

const (
	NoMark MenuMark = iota
	MarkOff
	MarkOn
)

// MenuItem is one row of a menu. A row without a label, key, icon or mark is a separator.
type MenuItem struct {
	Label  string
	Key    string
	Icon   *image.RGBA
	Mark   MenuMark
	Danger bool // shown in danger red
	Off    bool // faded and it does nothing
	Do     func()
}

// Menu is a popup with rows. It keeps the row that the keys are on.
type Menu struct {
	At     image.Point
	Items  []MenuItem
	Closed func() // called when the menu closes itself

	sel int // the row with the keys, or -1
}

// NewMenu makes a menu at a place, with what happens when it closes.
func NewMenu(at image.Point, items []MenuItem, closed func()) *Menu {
	return &Menu{At: at, Items: items, sel: -1, Closed: closed}
}

// Selected is the row with the keys, or -1.
func (m *Menu) Selected() int { return m.sel }

// Select puts the row with the keys on i, or clears it with -1.
func (m *Menu) Select(i int) { m.sel = i }

// ClearSelection takes the keys off every row.
func (m *Menu) ClearSelection() { m.sel = -1 }

func menuSeparator(it MenuItem) bool {
	return it.Label == "" && it.Key == "" && it.Icon == nil && it.Mark == NoMark
}

func menuIndent(it MenuItem) int {
	n := 0
	if it.Icon != nil {
		n += IconSize + MenuIconGap
	}
	if it.Mark != NoMark {
		n += MenuMarkIndent
	}
	return n
}

func (m *Menu) size(p *Paint, rowH int) image.Point {
	s := image.Pt(MenuMinWidth, 2*MenuInset)
	for _, it := range m.Items {
		if menuSeparator(it) {
			s.Y += MenuSepHeight
			continue
		}
		w := 2*(MenuInset+MenuPad) + menuIndent(it) + p.TextWidth(it.Label, Small)
		if it.Key != "" {
			w += p.TextWidth(it.Key, Hint) + MenuKeyGap
		}
		s.X = max(s.X, w)
		s.Y += rowH
	}
	return s
}

// Size is the space that the menu needs.
func (m *Menu) Size(p *Paint) image.Point {
	return m.size(p, MenuRowHeight)
}

// rowHeight shrinks the rows so that the whole menu fits inside a window of the
// given height.
func (m *Menu) rowHeight(bounds image.Point) int {
	rows, seps := 0, 0
	for _, it := range m.Items {
		if menuSeparator(it) {
			seps++
		} else {
			rows++
		}
	}
	if rows == 0 {
		return MenuRowHeight
	}
	room := bounds.Y - 2*MenuMargin - 2*MenuInset - seps*MenuSepHeight
	return max(MenuRowMin, min(MenuRowHeight, room/rows))
}

func (m *Menu) close() {
	if m.Closed != nil {
		m.Closed()
	}
}

// Draw shows the menu in img, inside bounds, and returns its rectangle.
func (m *Menu) Draw(p *Paint, img *image.RGBA, bounds image.Point) image.Rectangle {
	if m == nil || len(m.Items) == 0 {
		return image.Rectangle{}
	}
	rowH := m.rowHeight(bounds)
	s := m.size(p, rowH)
	at := image.Pt(max(MenuMargin, min(m.At.X, bounds.X-s.X-MenuMargin)),
		max(MenuMargin, min(m.At.Y, bounds.Y-s.Y-MenuMargin)))
	r := image.Rectangle{Min: at, Max: at.Add(s)}
	m.drawAt(p, img, r, rowH, p.Background)
	return r
}

// DrawAt shows the menu in the rectangle r, the size that Size gives, without
// moving it. A window of its own uses this when it has already placed the menu.
func (m *Menu) DrawAt(p *Paint, img *image.RGBA, r image.Rectangle) {
	m.drawAt(p, img, r, MenuRowHeight, surfaceFill(p.Background, MenuSurface))
}

func (m *Menu) drawAt(p *Paint, img *image.RGBA, r image.Rectangle, rowH int, bg color.NRGBA) {
	if m == nil || len(m.Items) == 0 {
		return
	}
	p.ClipSpots(0, image.Rectangle{})
	p.Spot(img.Rect, m.close)
	RoundRect(img, r.Inset(-1), MenuRadius+1, Fade(p.Text, 0x40))
	RoundRect(img, r, MenuRadius, bg)

	fs, px, _ := p.role(Small)
	kfs, kpx, _ := p.role(Hint)
	y := r.Min.Y + MenuInset
	for i, it := range m.Items {
		if menuSeparator(it) {
			RoundRect(img, image.Rect(r.Min.X+10, y+4, r.Max.X-10, y+5), 0, p.Highlight)
			y += MenuSepHeight
			continue
		}
		row := image.Rect(r.Min.X+MenuInset, y, r.Max.X-MenuInset, y+rowH)
		can := !it.Off && it.Do != nil
		hover := false
		if can {
			hover = p.Spot(row, func() {
				m.close()
				it.Do()
			})
		} else {
			p.Spot(row, func() {})
		}
		if can && (hover || i == m.sel) {
			RoundRect(img, row, ChoiceRadius, p.Highlight)
		}
		mid := y + rowH/2
		col := p.Text
		if it.Off {
			col = faded(col, fadeOff)
		} else if it.Danger {
			col = Red
		}
		x := row.Min.X + MenuPad
		if it.Icon != nil {
			at := image.Rect(x, mid-IconSize/2, x+IconSize, mid+IconSize/2)
			if it.Off {
				if ic := OffIcon(it.Icon); ic != nil {
					DrawIcon(img, ic, at)
				}
			} else {
				DrawIcon(img, it.Icon, at)
			}
			x += IconSize + MenuIconGap
		}
		if it.Mark != NoMark {
			box := image.Rect(x, mid-MenuMarkBox/2, x+MenuMarkBox, mid+MenuMarkBox/2)
			line, fill, on := Fade(p.Text, 0x60), bg, p.Accent
			if it.Off {
				line, on = faded(line, fadeOff), faded(on, fadeOff)
			}
			RoundRect(img, box, 3, line)
			RoundRect(img, box.Inset(1), 2, fill)
			if it.Mark == MarkOn {
				RoundRect(img, box.Inset(3), 1.5, on)
			}
			x += MenuMarkIndent
		}
		right := row.Max.X - MenuPad
		if it.Key != "" {
			keyCol := Fade(p.Text, fadeKey)
			if it.Off {
				keyCol = faded(keyCol, fadeOff)
			}
			kw := kfs.Width(it.Key, kpx)
			kfs.Left(img, it.Key, right-kw, mid, kpx, keyCol)
			right -= kw + MenuKeyGap
		}
		if right > x {
			fs.Left(img, fs.Clip(it.Label, px, right-x), x, mid, px, col)
		}
		y += rowH
	}
}

// OffIcon is the icon of a control that cannot act now, faded like an off menu row.
func OffIcon(src *image.RGBA) *image.RGBA {
	if src == nil {
		return nil
	}
	out := image.NewRGBA(src.Rect)
	copy(out.Pix, src.Pix)
	for i := 0; i < len(out.Pix); i += 4 {
		for j := i; j < i+4; j++ {
			out.Pix[j] = uint8(int(out.Pix[j]) * fadeOff / 0xff)
		}
	}
	return out
}

func (m *Menu) enabled(i int) bool {
	return i >= 0 && i < len(m.Items) && !menuSeparator(m.Items[i]) && !m.Items[i].Off && m.Items[i].Do != nil
}

func (m *Menu) step(by int) {
	n := len(m.Items)
	if n == 0 {
		return
	}
	at := m.sel
	if at < 0 {
		if by < 0 {
			at = 0
		} else {
			at = -1
		}
	}
	for range n {
		at = (at + by + n) % n
		if m.enabled(at) {
			m.sel = at
			return
		}
	}
}

// Key handles the keys while the menu is open. It reports whether the key meant
// something; the window passes the other keys on.
func (m *Menu) Key(k Key) bool {
	switch k.Sym {
	case KeyEscape:
		m.close()
	case KeyReturn:
		if m.sel >= 0 && m.sel < len(m.Items) {
			it := m.Items[m.sel]
			if m.enabled(m.sel) {
				m.close()
				if it.Do != nil {
					it.Do()
				}
			}
		}
	case KeyDown:
		m.step(1)
	case KeyUp:
		m.step(-1)
	case KeyTab:
		if k.Shift {
			m.step(-1)
		} else {
			m.step(1)
		}
	default:
		return false
	}
	return true
}
