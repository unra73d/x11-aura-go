package settings

import (
	"errors"
	"image"
	"image/color"
	"math"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/dock"
	"github.com/unra73d/x11-aura-go/internal/sky"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

func errText(s string) error { return errors.New(s) }

// popup is something that opens over the page. Nothing behind it reacts.
type popup interface {
	draw(w *window, img *image.RGBA)
	key(w *window, k ui.Key, e xproto.KeyPressEvent)
	close(w *window) // it goes away, for whatever reason
}

// scroller and paster are popups that take the wheel and pasted text.
type scroller interface{ wheel(w *window, by int) }
type paster interface{ paste(w *window) }

func (w *window) closePopup() {
	if p := w.popup; p != nil {
		w.popup = nil
		p.close(w)
	}
}

// sheet draws the ground of a popup and returns where it is. A click outside closes the popup.
func (w *window) sheet(img *image.RGBA, size, anchor image.Rectangle) image.Rectangle {
	s := size.Size()
	s.X, s.Y = min(s.X, w.size.X-20), min(s.Y, w.size.Y-20)
	at := w.size.Sub(s).Div(2)
	w.Spot(img.Rect, w.closePopup)
	if anchor.Empty() {
		ui.RoundRect(img, img.Rect, 0, color.NRGBA{A: 0x80})
	} else {
		at = image.Pt(anchor.Max.X-s.X, anchor.Max.Y+4)
		if at.Y+s.Y > w.size.Y-10 {
			at.Y = anchor.Min.Y - 4 - s.Y
		}
		at.X, at.Y = max(10, min(at.X, w.size.X-10-s.X)), max(10, min(at.Y, w.size.Y-10-s.Y))
	}
	r := image.Rectangle{Min: at, Max: at.Add(s)}
	ui.RoundRect(img, r.Inset(-1), 13, ui.Fade(w.Text, 0x50))
	ui.RoundRect(img, r, 12, w.Background)
	ui.RoundRect(img, r, 12, ui.Fade(w.Text, 0x08))
	w.Spot(r, func() {})
	return r
}

// --- a list to choose from ---

// choice is one line of a menu.
type choice struct {
	id, label, hint string
	words           string // other names to find it by
	icon            string // a name of the icon theme or a file
	font            string // the label is written in this font file
}

type menu struct {
	title      string
	all, found []choice
	field      ui.Field
	other      ui.Field // the same keys in the other keyboard layout
	asked      string
	at, top    int
	rows       int
	now        string // the id that is set already
	icons      bool
	anchor     image.Rectangle
	pick       func(*window, choice)
}

const (
	menuRow   = 40
	menuShort = 9 // so few lines need no search
)

func newMenu(title string, all []choice, pick func(*window, choice)) *menu {
	m := &menu{title: title, all: all, found: all, pick: pick, now: "\x00"}
	m.icons = slices.ContainsFunc(all, func(c choice) bool { return c.icon != "" })
	return m
}

// under puts the menu below a control, with its value chosen.
func (m *menu) under(r image.Rectangle, now string) *menu {
	m.anchor, m.now = r, now
	m.at = max(0, slices.IndexFunc(m.all, func(c choice) bool { return c.id == now }))
	m.top = max(0, m.at-3)
	return m
}

func (m *menu) search() {
	q := strings.ToLower(strings.TrimSpace(m.field.String()))
	if q == m.asked {
		return
	}
	m.asked, m.at, m.top = q, 0, 0
	if q == "" {
		m.found = m.all
		return
	}
	other := ""
	if len(m.other.Text) == len(m.field.Text) {
		other = strings.ToLower(strings.TrimSpace(m.other.String()))
	}
	rate := func(c choice, q string) int {
		l := strings.ToLower(c.label)
		switch {
		case q == "":
			return 0
		case strings.HasPrefix(l, q):
			return 6
		case strings.Contains(l, " "+q):
			return 5
		case strings.Contains(l, q):
			return 4
		case strings.Contains(strings.ToLower(c.hint+" "+c.id+" "+c.words), q):
			return 2
		}
		return 0
	}
	type rated struct {
		choice
		n int
	}
	var l []rated
	for _, c := range m.all {
		if n := max(rate(c, q), rate(c, other)-1); n > 0 {
			l = append(l, rated{c, n})
		}
	}
	slices.SortStableFunc(l, func(a, b rated) int { return b.n - a.n })
	m.found = nil
	for _, r := range l {
		m.found = append(m.found, r.choice)
	}
}

func (m *menu) searches() bool { return len(m.all) > menuShort }

func (m *menu) draw(w *window, img *image.RGBA) {
	width, head := 440, 8
	if m.title != "" {
		head += 40
	}
	if m.searches() {
		head += 46
	}
	if !m.anchor.Empty() {
		width = max(m.anchor.Dx(), 300)
	}
	m.rows = max(1, min(len(m.all), 9, (w.size.Y-head-40)/menuRow))
	r := w.sheet(img, image.Rect(0, 0, width, head+m.rows*menuRow+8), m.anchor)
	y := r.Min.Y + 8
	if m.title != "" {
		w.Bold.Left(img, w.Bold.Clip(m.title, 16, r.Dx()-40), r.Min.X+18, y+20, 16, w.Text)
		y += 40
	}
	if m.searches() {
		w.drawField(img, image.Rect(r.Min.X+12, y+2, r.Max.X-12, y+38), &m.field, "Type to search")
		y += 46
	}
	if len(m.found) == 0 {
		w.Thin.Left(img, "Nothing was found", r.Min.X+22, y+menuRow/2, 14, ui.Fade(w.Text, 0x90))
		return
	}
	m.top = max(0, min(m.top, len(m.found)-m.rows))
	for i := m.top; i < min(len(m.found), m.top+m.rows); i++ {
		c := m.found[i]
		row := image.Rect(r.Min.X+8, y, r.Max.X-14, y+menuRow)
		y += menuRow
		if w.Spot(row, func() { m.at = i; m.choose(w) }) {
			ui.RoundRect(img, row, 7, ui.Fade(w.Highlight, w.Highlight.A/2))
		}
		if i == m.at {
			ui.RoundRect(img, row, 7, w.Highlight)
		}
		mid, x := (row.Min.Y+row.Max.Y)/2, row.Min.X+12
		if m.icons {
			if icon := w.icon(c.icon, c.label, 24); icon != nil {
				ui.DrawIcon(img, icon, image.Rect(x-2, mid-12, x+22, mid+12))
			}
			x += 32
		}
		right := row.Max.X - 12
		if c.id == m.now {
			w.tick(img, right-14, mid)
			right -= 24
		}
		hint := w.Thin.Clip(c.hint, 12, row.Dx()/3)
		hw := w.Thin.Width(hint, 12)
		w.Thin.Left(img, hint, right-hw, mid, 12, ui.Fade(w.Text, 0x90))
		f := w.Thin
		if c.font != "" {
			f = w.font(c.font)
		}
		f.Left(img, f.Clip(c.label, 15, right-hw-x-10), x, mid, 15, w.Text)
	}
	w.bar(img, image.Rect(r.Max.X-10, r.Min.Y+head, r.Max.X-6, r.Max.Y-8), m.top, m.rows, len(m.found))
}

// bar is a scroll bar for a list.
func (w *window) bar(img *image.RGBA, r image.Rectangle, top, seen, all int) {
	if all <= seen {
		return
	}
	long := max(24, r.Dy()*seen/all)
	y := r.Min.Y + (r.Dy()-long)*top/(all-seen)
	ui.RoundRect(img, image.Rect(r.Min.X, y, r.Max.X, y+long), 2, w.Highlight)
}

// tick is a small mark for what is chosen.
func (w *window) tick(img *image.RGBA, x, mid int) {
	for i := range 9 {
		dx, dy := i, i
		if i > 3 {
			dy = 6 - i
		}
		ui.RoundRect(img, image.Rect(x+dx, mid+dy, x+dx+3, mid+dy+3), 1.2, w.Accent)
	}
}

func (m *menu) choose(w *window) {
	m.search()
	if m.at >= len(m.found) {
		return
	}
	c := m.found[m.at]
	w.closePopup()
	m.pick(w, c)
}

func (m *menu) move(by int) {
	m.at = max(0, min(len(m.found)-1, m.at+by))
	m.top = max(min(m.top, m.at), m.at-m.rows+1)
}

func (m *menu) key(w *window, k ui.Key, e xproto.KeyPressEvent) {
	switch {
	case k.Sym == ui.KeyEscape:
		w.closePopup()
	case k.Sym == ui.KeyReturn:
		m.choose(w)
	case k.Sym == ui.KeyDown, k.Sym == ui.KeyTab && !k.Shift:
		m.move(1)
	case k.Sym == ui.KeyUp, k.Sym == ui.KeyTab:
		m.move(-1)
	case k.Sym == ui.KeyPageDown:
		m.move(m.rows)
	case k.Sym == ui.KeyPageUp:
		m.move(-m.rows)
	case m.searches():
		m.field.Press(w.x, w.win, k, e.Time)
		if k.Code != 55 || !k.Ctrl { // a paste is the same in both
			k.Text = k.Other
			m.other.Press(w.x, w.win, k, e.Time)
		}
		m.search()
	}
}

func (m *menu) wheel(_ *window, by int) { m.top = max(0, min(m.top+by, len(m.found)-m.rows)) }
func (m *menu) paste(w *window)         { m.field.Paste(w.x, w.win); m.search() }
func (m *menu) close(*window)           {}

// commandChoice asks for a command line.
var commandChoice = choice{id: ":command", label: "Type a command…", icon: "utilities-terminal"}

// programChoices lists the installed programs.
func programChoices(id func(*apps.App) string, skip []string) (list []choice) {
	for _, a := range apps.All() {
		if v := id(a); !slices.Contains(skip, v) {
			c := choice{id: v, label: a.Local, icon: a.Icon, words: a.Name + " " + a.ID + " " + strings.Join(a.Keywords, " ")}
			if c.icon == "" {
				c.icon = a.ID
			}
			if a.Generic != a.Local {
				c.hint = a.Generic
			}
			list = append(list, c)
		}
	}
	return list
}

func addDockProgram(w *window, o *option) {
	have := o.all()
	w.popup = newMenu("Add a program", programChoices(func(a *apps.App) string { return a.ID }, have),
		func(w *window, c choice) { w.save(o, inFrontOfWidgets(have, c.id)...) })
}

// inFrontOfWidgets adds a program after the last one, since the widgets are at the end.
func inFrontOfWidgets(have []string, id string) []string {
	at := len(have)
	for at > 0 {
		if dock.FindWidget(have[at-1]) == nil {
			break
		}
		at--
	}
	return slices.Insert(slices.Clone(have), at, id)
}

func addWidget(w *window, o *option) {
	have := o.all()
	var list []choice
	for _, v := range dock.Widgets {
		if !slices.Contains(have, v.ID) {
			list = append(list, choice{id: v.ID, label: v.Name, icon: v.Icon})
		}
	}
	if len(list) == 0 {
		w.fail("All widgets are there already")
		return
	}
	w.popup = newMenu("Add a widget", list, func(w *window, c choice) { w.save(o, append(have, c.id)...) })
}

func addStartProgram(w *window, o *option) {
	have := o.all()
	w.popup = newMenu("Start at login", programChoices(appCommand, have),
		func(w *window, c choice) { w.save(o, append(have, c.id)...); w.say("It starts at the next login") })
}

func addStartCommand(w *window, o *option) {
	w.popup = newPrompt("Command to run at login", "", "Add",
		func(w *window, v string) { w.save(o, append(o.all(), v)...); w.say("It starts at the next login") })
}

// --- one line of text ---

type prompt struct {
	title, ok string
	field     ui.Field
	done      func(*window, string)
}

func newPrompt(title, value, ok string, done func(*window, string)) *prompt {
	return &prompt{title, ok, ui.NewField(value), done}
}

func (p *prompt) draw(w *window, img *image.RGBA) {
	r := w.sheet(img, image.Rect(0, 0, 480, 150), image.Rectangle{})
	w.Bold.Left(img, p.title, r.Min.X+20, r.Min.Y+28, 16, w.Text)
	w.drawField(img, image.Rect(r.Min.X+16, r.Min.Y+50, r.Max.X-16, r.Min.Y+88), &p.field, "")
	w.Button(img, image.Rect(r.Max.X-106, r.Max.Y-46, r.Max.X-16, r.Max.Y-14), p.ok, func() { p.finish(w) })
	w.Button(img, image.Rect(r.Max.X-204, r.Max.Y-46, r.Max.X-114, r.Max.Y-14), "Cancel", w.closePopup)
}

func (p *prompt) finish(w *window) {
	if v := strings.TrimSpace(p.field.String()); v != "" {
		w.closePopup()
		p.done(w, v)
	}
}

func (p *prompt) key(w *window, k ui.Key, e xproto.KeyPressEvent) {
	switch k.Sym {
	case ui.KeyEscape:
		w.closePopup()
	case ui.KeyReturn:
		p.finish(w)
	default:
		p.field.Press(w.x, w.win, k, e.Time)
	}
}

func (p *prompt) paste(w *window) { p.field.Paste(w.x, w.win) }
func (p *prompt) close(*window)   {}

// --- a hotkey ---

func (r *recorder) draw(w *window, img *image.RGBA) {
	at := w.sheet(img, image.Rect(0, 0, 420, 190), image.Rectangle{})
	x := (at.Min.X + at.Max.X) / 2
	w.Bold.Center(img, r.title, x, at.Min.Y+32, 16, at.Dx()-40, w.Text)
	w.Thin.Center(img, "Press the keys", x, at.Min.Y+78, 22, at.Dx()-40, w.Accent)
	if r.bad != "" {
		w.Thin.Center(img, r.bad, x, at.Min.Y+110, 13, at.Dx()-40, ui.Red)
	}
	w.Button(img, image.Rect(x-126, at.Max.Y-50, x-6, at.Max.Y-16), "No hotkey", func() { w.closePopup(); r.done(w, "none") })
	w.Button(img, image.Rect(x+6, at.Max.Y-50, x+126, at.Max.Y-16), "Cancel", w.closePopup)
}

// --- a colour ---

type palette struct {
	o       *option
	anchor  image.Rectangle
	h, s, v float64 // 0 to 1
	a       uint8
	field   ui.Field
	square  *image.RGBA // the picture of the hue squareH
	squareH float64
	was     string
}

var swatches = []string{"#ffffff", "#d0d0d0", "#808080", "#404040", "#000000", "#e5484d", "#f76b15", "#ffc53d", "#46a758", "#12a594", "#8fc7ff", "#3e63dd", "#8e4ec6", "#d6409f"}

func newPalette(o *option, anchor image.Rectangle) *palette {
	p := &palette{o: o, anchor: anchor, squareH: -1, was: o.get()}
	c, _ := conf.ParseColor(p.was)
	p.take(c)
	return p
}

func (p *palette) take(c color.NRGBA) {
	h, s, v := toHSV(c)
	if s > 0 && v > 0 {
		p.h = h // a grey has no hue, so the old one stays
	}
	p.s, p.v, p.a = s, v, c.A
	p.field = ui.NewField(hexColour(c))
}

func (p *palette) colour() color.NRGBA {
	c := fromHSV(p.h, p.s, p.v)
	c.A = p.a
	return c
}

func hexColour(c color.NRGBA) string {
	const digits = "0123456789abcdef"
	b := []byte{'#'}
	for _, v := range []uint8{c.R, c.G, c.B, c.A} {
		b = append(b, digits[v>>4], digits[v&15])
	}
	if c.A == 0xff {
		b = b[:7]
	}
	return string(b)
}

func toHSV(c color.NRGBA) (h, s, v float64) {
	r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
	hi, lo := max(r, g, b), min(r, g, b)
	d := hi - lo
	if d == 0 {
		return 0, 0, hi
	}
	switch hi {
	case r:
		h = math.Mod((g-b)/d+6, 6)
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h / 6, d / hi, hi
}

func fromHSV(h, s, v float64) color.NRGBA {
	f := func(n float64) uint8 {
		k := math.Mod(n+h*6, 6)
		return uint8(math.Round(255 * (v - v*s*max(0, min(k, 4-k, 1)))))
	}
	return color.NRGBA{R: f(5), G: f(3), B: f(1), A: 255}
}

// clear reports whether transparency means something for the option.
func (p *palette) clear() bool { return p.o.key == "background" || p.o.key == "highlight" }

func (p *palette) draw(w *window, img *image.RGBA) {
	const squareW, squareHigh = 264, 150
	high := 288
	if p.clear() {
		high += 28
	}
	r := w.sheet(img, image.Rect(0, 0, squareW+32, high), p.anchor)
	x, y := r.Min.X+16, r.Min.Y+16

	sq := image.Rect(x, y, x+squareW, y+squareHigh)
	if p.squareH != p.h {
		p.squareH, p.square = p.h, image.NewRGBA(image.Rect(0, 0, squareW, squareHigh))
		for j := range squareHigh {
			for i := range squareW {
				c := fromHSV(p.h, float64(i)/(squareW-1), 1-float64(j)/(squareHigh-1))
				o := p.square.PixOffset(i, j)
				p.square.Pix[o], p.square.Pix[o+1], p.square.Pix[o+2], p.square.Pix[o+3] = c.R, c.G, c.B, 255
			}
		}
	}
	ui.DrawIcon(img, p.square, sq)
	w.Spot(sq, func() {
		w.hold(func(at image.Point, done bool) {
			p.s = clamp(float64(at.X-sq.Min.X) / float64(squareW-1))
			p.v = 1 - clamp(float64(at.Y-sq.Min.Y)/float64(squareHigh-1))
			p.changed(w, done)
		})
	})
	knob(img, sq.Min.X+int(p.s*(squareW-1)), sq.Min.Y+int((1-p.v)*(squareHigh-1)), p.colour())
	y = sq.Max.Y + 12

	line := func(fill func(share float64) color.NRGBA, at float64, set func(float64)) {
		b := image.Rect(x, y, x+squareW, y+14)
		for i := range squareW {
			c := fill(float64(i) / (squareW - 1))
			for j := b.Min.Y; j < b.Max.Y; j++ {
				g := uint8(0x50)
				if (i/7+(j-b.Min.Y)/7)%2 == 0 {
					g = 0x90
				}
				img.SetRGBA(b.Min.X+i, j, color.RGBA{mix(c.R, g, c.A), mix(c.G, g, c.A), mix(c.B, g, c.A), 255})
			}
		}
		w.Spot(b.Inset(-4), func() {
			w.hold(func(to image.Point, done bool) {
				set(clamp(float64(to.X-b.Min.X) / float64(squareW-1)))
				p.changed(w, done)
			})
		})
		knob(img, b.Min.X+int(at*(squareW-1)), (b.Min.Y+b.Max.Y)/2, fill(at))
		y += 28
	}
	line(func(s float64) color.NRGBA { return fromHSV(s, 1, 1) }, p.h, func(s float64) { p.h = min(s, 0.9999) })
	if p.clear() {
		line(func(s float64) color.NRGBA { c := p.colour(); c.A = uint8(s * 255); return c }, float64(p.a)/255,
			func(s float64) { p.a = uint8(math.Round(s * 255)) })
	}
	for i, s := range swatches {
		c, _ := conf.ParseColor(s)
		b := image.Rect(x+i%14*19, y, x+i%14*19+16, y+16)
		if w.Spot(b.Inset(-1), func() { c.A = p.a; p.take(c); p.changed(w, true) }) {
			ui.RoundRect(img, b.Inset(-2), 6, w.Text)
		}
		ui.RoundRect(img, b.Inset(-1), 5, ui.Fade(w.Text, 0x50))
		ui.RoundRect(img, b, 4, c)
	}
	y += 28
	f := image.Rect(x, y, x+126, y+32)
	w.drawField(img, f, &p.field, "")
	w.Button(img, image.Rect(x+squareW-62, y, x+squareW, y+32), "Done", w.closePopup)
	w.Button(img, image.Rect(x+squareW-130, y, x+squareW-68, y+32), "Undo", func() {
		if c, err := conf.ParseColor(p.was); err == nil {
			p.take(c)
			p.changed(w, true)
		}
	})
}

func mix(c, ground, a uint8) uint8 {
	return uint8((int(c)*int(a) + int(ground)*(255-int(a))) / 255)
}

func clamp(v float64) float64 { return max(0, min(1, v)) }

func knob(img *image.RGBA, x, y int, c color.NRGBA) {
	c.A = 255
	at := image.Rect(x-8, y-8, x+8, y+8)
	ui.RoundRect(img, at.Inset(-1), 9, color.NRGBA{A: 0x90})
	ui.RoundRect(img, at, 8, color.NRGBA{255, 255, 255, 255})
	ui.RoundRect(img, at.Inset(3), 5, c)
}

// changed shows the colour, and saves it when the button is up.
func (p *palette) changed(w *window, done bool) {
	p.field = ui.NewField(hexColour(p.colour()))
	if done {
		w.save(p.o, hexColour(p.colour()))
	}
}

func (p *palette) typed(w *window) {
	if c, err := conf.ParseColor(strings.TrimSpace(p.field.String())); err == nil {
		at := p.field.At
		p.take(c)
		p.field.At = min(at, len(p.field.Text))
		w.save(p.o, hexColour(c))
	}
}

func (p *palette) key(w *window, k ui.Key, e xproto.KeyPressEvent) {
	switch k.Sym {
	case ui.KeyEscape, ui.KeyReturn:
		w.closePopup()
	default:
		before := p.field.String()
		p.field.Press(w.x, w.win, k, e.Time)
		if s := p.field.String(); s != before && (len(s) == 7 || len(s) == 9) {
			p.typed(w)
		}
	}
}

func (p *palette) paste(w *window) { p.field.Paste(w.x, w.win); p.typed(w) }
func (p *palette) close(*window)   {}

// --- a picture ---

type gallery struct {
	o        *option
	dir      string
	folders  []string
	pictures []string
	top      int // in rows
	rows     int
	all      int
}

const (
	thumbW, thumbH = 168, 105
	thumbStep      = thumbW + 12
	thumbCols      = 4
)

func chooseWallpaper(w *window) {
	o := w.rows[w.sel].option
	dir := conf.UserFolder("PICTURES", "Pictures")
	if v := conf.Expand(o.get()); v != "" && !sky.Is(v) {
		dir = filepath.Dir(v)
	} else if pics, _ := look(dir); len(pics) == 0 && dirExists("/usr/share/backgrounds") {
		dir = "/usr/share/backgrounds"
	}
	g := &gallery{o: o}
	g.visit(w, dir)
	w.popup = g
}

func (g *gallery) visit(w *window, dir string) {
	g.dir, g.top = filepath.Clean(dir), 0
	g.pictures, g.folders = look(g.dir)
	w.forgetThumbs()
}

func (g *gallery) draw(w *window, img *image.RGBA) {
	cols := max(2, min(thumbCols, (w.size.X-70)/thumbStep))
	r := w.sheet(img, image.Rect(0, 0, cols*thumbStep+36, w.size.Y-60), image.Rectangle{})
	w.Bold.Left(img, "Wallpaper", r.Min.X+20, r.Min.Y+28, 16, w.Text)
	w.Button(img, image.Rect(r.Max.X-86, r.Min.Y+12, r.Max.X-16, r.Min.Y+44), "Close", w.closePopup)
	w.Button(img, image.Rect(r.Max.X-206, r.Min.Y+12, r.Max.X-94, r.Min.Y+44), "No picture", func() { w.closePopup(); w.save(g.o, "") })

	// Places to look, then the way to the folder.
	x, y := r.Min.X+18, r.Min.Y+56
	for _, p := range [][2]string{{"Pictures", conf.UserFolder("PICTURES", "Pictures")}, {"Downloads", conf.UserFolder("DOWNLOAD", "Downloads")},
		{"Home", conf.Home()}, {"System", "/usr/share/backgrounds"}} {
		if !dirExists(p[1]) || p[0] == "Pictures" && p[1] == conf.Home() {
			continue
		}
		b := image.Rect(x, y, x+w.Thin.Width(p[0], 14)+24, y+30)
		on := w.Spot(b, func() { g.visit(w, p[1]) })
		c := ui.Fade(w.Highlight, w.Highlight.A/2)
		if on || g.dir == filepath.Clean(p[1]) {
			c = w.Highlight
		}
		ui.RoundRect(img, b, 15, c)
		w.Thin.Left(img, p[0], b.Min.X+12, y+15, 14, w.Text)
		x = b.Max.X + 8
	}
	w.Thin.Left(img, w.Thin.Clip(shortPath(g.dir), 13, r.Max.X-x-30), x+8, y+15, 13, ui.Fade(w.Text, 0x90))

	v := image.Rect(r.Min.X+18, r.Min.Y+98, r.Max.X-8, r.Max.Y-14)
	part := img.SubImage(v).(*image.RGBA)
	type cell struct{ name, path, kind string }
	cells := []cell{}
	for _, l := range sky.Looks {
		cells = append(cells, cell{l.Label, l.Name, "picture"})
	}
	if g.dir != "/" {
		cells = append(cells, cell{"One folder up", filepath.Dir(g.dir), "up"})
	}
	for _, d := range g.folders {
		cells = append(cells, cell{filepath.Base(d), d, "folder"})
	}
	for _, p := range g.pictures {
		cells = append(cells, cell{filepath.Base(p), p, "picture"})
	}
	const step = thumbH + 30
	g.all, g.rows = (len(cells)+cols-1)/cols, max(1, v.Dy()/step)
	g.top = max(0, min(g.top, g.all-g.rows))
	from := w.Count()
	now := conf.Expand(g.o.get())
	for i, c := range cells {
		row := i/cols - g.top
		if row < 0 || row > g.rows {
			continue
		}
		b := image.Rect(v.Min.X+i%cols*thumbStep, v.Min.Y+row*step+3, v.Min.X+i%cols*thumbStep+thumbW, v.Min.Y+row*step+3+thumbH)
		hover := w.Spot(b, func() {
			if c.kind == "picture" {
				w.closePopup()
				w.save(g.o, c.path)
				return
			}
			g.visit(w, c.path)
		})
		switch {
		case c.path == now:
			ui.RoundRect(part, b.Inset(-3), 9, w.Accent)
		case hover:
			ui.RoundRect(part, b.Inset(-2), 8, w.Highlight)
		}
		ui.RoundRect(part, b, 7, mixed(w.Background, w.Text, 0x18))
		if c.kind == "picture" {
			if t := w.thumb(c.path); t != nil {
				s := t.Rect.Size()
				at := b.Min.Add(b.Size().Sub(s).Div(2))
				ui.DrawIcon(part, t, image.Rectangle{Min: at, Max: at.Add(s)})
			}
		} else {
			name := "folder"
			if c.kind == "up" {
				name = "go-up"
			}
			if icon := w.icon(name, "", 48); icon != nil {
				at := b.Min.Add(b.Size().Sub(image.Pt(48, 48)).Div(2))
				ui.DrawIcon(part, icon, image.Rectangle{Min: at, Max: at.Add(image.Pt(48, 48))})
			} else {
				w.folder(part, b, c.kind == "up")
			}
		}
		w.Thin.Center(part, w.Thin.Clip(ui.Printable(c.name), 12, thumbW-6), (b.Min.X+b.Max.X)/2, b.Max.Y+13, 12, thumbW, ui.Fade(w.Text, 0xc0))
	}
	if len(g.pictures) == 0 {
		w.Thin.Left(part, "No pictures in this folder", v.Min.X+4, v.Max.Y-12, 13, ui.Fade(w.Text, 0x90))
	}
	w.ClipSpots(from, v)
	w.bar(img, image.Rect(r.Max.X-10, v.Min.Y, r.Max.X-6, v.Max.Y), g.top, g.rows, g.all)
}

func (w *window) folder(img *image.RGBA, b image.Rectangle, up bool) {
	c := b.Min.Add(b.Size().Div(2))
	col := ui.Fade(w.Accent, 0xff)
	ui.RoundRect(img, image.Rect(c.X-24, c.Y-18, c.X-2, c.Y), 4, mixed(col, w.Background, 0x50))
	ui.RoundRect(img, image.Rect(c.X-24, c.Y-12, c.X+24, c.Y+18), 5, col)
	if up {
		w.Bold.Center(img, "↑", c.X, c.Y+3, 20, 40, w.Background)
	}
}

func (g *gallery) key(w *window, k ui.Key, _ xproto.KeyPressEvent) {
	switch k.Sym {
	case ui.KeyEscape:
		w.closePopup()
	case ui.KeyBackspace:
		g.visit(w, filepath.Dir(g.dir))
	case ui.KeyDown:
		g.top++
	case ui.KeyUp:
		g.top--
	case ui.KeyPageDown:
		g.top += g.rows
	case ui.KeyPageUp:
		g.top -= g.rows
	case ui.KeyHome:
		g.top = 0
	}
}

func (g *gallery) wheel(_ *window, by int) { g.top = max(0, min(g.top+sign(by), g.all-g.rows)) }
func (g *gallery) close(w *window)         { w.forgetThumbs() }

func sign(n int) int {
	if n < 0 {
		return -1
	}
	return 1
}
