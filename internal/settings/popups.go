package settings

import (
	"errors"
	"image"
	"image/color"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/sky"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"github.com/unra73d/x11-aura-go/internal/widget"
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
func (w *window) sheet(img *image.RGBA, pane, anchor image.Rectangle) image.Rectangle {
	return w.Sheet(img, pane, anchor, w.closePopup)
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

const menuShort = 9 // so few lines need no search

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
	rowH := ui.ChoiceHeight
	m.rows = max(1, min(len(m.all), 9, (w.size.Y-head-40)/rowH))
	r := w.sheet(img, image.Rect(0, 0, width, head+m.rows*rowH+8), m.anchor)
	y := r.Min.Y + 8
	if m.title != "" {
		w.LabelIn(img, image.Rect(r.Min.X+18, y, r.Max.X-18, y+40), m.title, ui.Title, ui.Left, color.NRGBA{})
		y += 40
	}
	if m.searches() {
		w.FieldBox(img, image.Rect(r.Min.X+12, y+2, r.Max.X-12, y+38), &m.field, "Type to search", len(m.field.Text) > 0, nil)
		y += 46
	}
	if len(m.found) == 0 {
		w.LabelIn(img, image.Rect(r.Min.X+22, y, r.Max.X-22, y+rowH), "Nothing was found", ui.Body, ui.Left, ui.Fade(w.Text, 0x90))
		return
	}
	m.top = max(0, min(m.top, len(m.found)-m.rows))
	for i := m.top; i < min(len(m.found), m.top+m.rows); i++ {
		c := m.found[i]
		row := image.Rect(r.Min.X+ui.MenuInset, y, r.Max.X-ui.MenuInset, y+rowH)
		y += rowH
		var icon *image.RGBA
		if m.icons {
			icon = w.icon(c.icon, c.label, ui.ChoiceIcon)
		}
		var f *ui.Fonts
		if c.font != "" {
			f = w.font(c.font)
		}
		w.Choice(img, row, ui.ChoiceItem{Label: c.label, Hint: c.hint, Icon: icon, Font: f,
			Chosen: c.id == m.now, Selected: i == m.at}, func() { m.at = i; m.choose(w) })
	}
	w.ScrollBar(img, image.Rect(r.Max.X-10, r.Min.Y+head, r.Max.X-6, r.Max.Y-8), m.top, m.rows, len(m.found))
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
		if !widget.Exists(have[at-1], widget.PlaceBar) {
			break
		}
		at--
	}
	return slices.Insert(slices.Clone(have), at, id)
}

func addWidget(w *window, o *option) {
	have := o.all()
	var list []choice
	for _, v := range widget.List(widget.PlaceBar) {
		list = append(list, choice{id: v.ID, label: v.Name, words: v.ID})
	}
	if len(list) == 0 {
		w.fail("There are no widgets")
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
	w.LabelIn(img, image.Rect(r.Min.X+20, r.Min.Y+12, r.Max.X-20, r.Min.Y+44), p.title, ui.Title, ui.Left, color.NRGBA{})
	w.FieldBox(img, image.Rect(r.Min.X+16, r.Min.Y+50, r.Max.X-16, r.Min.Y+88), &p.field, "", true, nil)
	w.Button(img, image.Rect(r.Max.X-106, r.Max.Y-14-ui.ButtonHeight, r.Max.X-16, r.Max.Y-14), p.ok, func() { p.finish(w) })
	w.Button(img, image.Rect(r.Max.X-204, r.Max.Y-14-ui.ButtonHeight, r.Max.X-114, r.Max.Y-14), "Cancel", w.closePopup)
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
	w.LabelIn(img, image.Rect(at.Min.X+20, at.Min.Y+16, at.Max.X-20, at.Min.Y+48), r.title, ui.Title, ui.Center, color.NRGBA{})
	w.LabelIn(img, image.Rect(at.Min.X+20, at.Min.Y+58, at.Max.X-20, at.Min.Y+98), "Press the keys", ui.Title, ui.Center, w.Accent)
	if r.bad != "" {
		w.LabelIn(img, image.Rect(at.Min.X+20, at.Min.Y+98, at.Max.X-20, at.Min.Y+122), r.bad, ui.Small, ui.Center, ui.Red)
	}
	w.Button(img, image.Rect(x-126, at.Max.Y-18-ui.ButtonHeight, x-6, at.Max.Y-18), "No hotkey", func() { w.closePopup(); r.done(w, "none") })
	w.Button(img, image.Rect(x+6, at.Max.Y-18-ui.ButtonHeight, x+126, at.Max.Y-18), "Cancel", w.closePopup)
}

// --- a colour ---

// palette is the shared colour picker as a popup of the settings.
type palette struct {
	o *option
	p *ui.ColorPicker
}

func newPalette(w *window, o *option, anchor image.Rectangle) *palette {
	p := &palette{o: o}
	c, _ := conf.ParseColor(o.get())
	p.p = ui.NewColorPicker(w.Paint, c, o.key == "background" || o.key == "highlight", anchor)
	p.p.Hold = w.hold
	p.p.Changed = func(c color.NRGBA, done bool) {
		if done {
			w.save(p.o, ui.HexColour(c))
		}
	}
	p.p.Closed = w.closePopup
	return p
}

func (p *palette) draw(w *window, img *image.RGBA)                 { p.p.Draw(img, w.size) }
func (p *palette) key(w *window, k ui.Key, e xproto.KeyPressEvent) { p.p.Key(w.x, w.win, k, e) }
func (p *palette) paste(w *window)                                 { p.p.Paste(w.x, w.win) }
func (p *palette) close(*window)                                   {}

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
	w.LabelIn(img, image.Rect(r.Min.X+20, r.Min.Y+12, r.Max.X-220, r.Min.Y+44), "Wallpaper", ui.Title, ui.Left, color.NRGBA{})
	w.Button(img, image.Rect(r.Max.X-86, r.Min.Y+12, r.Max.X-16, r.Min.Y+12+ui.ButtonHeight), "Close", w.closePopup)
	w.Button(img, image.Rect(r.Max.X-206, r.Min.Y+12, r.Max.X-94, r.Min.Y+12+ui.ButtonHeight), "No picture", func() { w.closePopup(); w.save(g.o, "") })

	// Places to look, then the way to the folder.
	x, y := r.Min.X+18, r.Min.Y+56
	for _, p := range [][2]string{{"Pictures", conf.UserFolder("PICTURES", "Pictures")}, {"Downloads", conf.UserFolder("DOWNLOAD", "Downloads")},
		{"Home", conf.Home()}, {"System", "/usr/share/backgrounds"}} {
		if !dirExists(p[1]) || p[0] == "Pictures" && p[1] == conf.Home() {
			continue
		}
		b := image.Rect(x, y, x+w.ButtonWidth(p[0], ui.Chip), y+ui.ChipHeight)
		on := g.dir == filepath.Clean(p[1])
		w.ButtonAs(img, b, p[0], ui.ButtonStyle{Kind: ui.Chip, On: on}, func() { g.visit(w, p[1]) })
		x = b.Max.X + 8
	}
	w.LabelIn(img, image.Rect(x+8, y, r.Max.X-30, y+ui.ChipHeight), shortPath(g.dir), ui.Small, ui.Left, ui.Fade(w.Text, 0x90))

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
		style := ui.CardStyle{Fill: ui.Mixed(w.Background, w.Text, 0x18)}
		if c.path == now {
			style.Accent = w.Accent
		} else if hover {
			style.Hover = true
		}
		w.Card(part, b, style)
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
		w.LabelIn(part, image.Rect(b.Min.X, b.Max.Y+2, b.Max.X, b.Max.Y+24), ui.Printable(c.name), ui.Hint, ui.Center, ui.Fade(w.Text, 0xc0))
	}
	if len(g.pictures) == 0 {
		w.LabelIn(part, image.Rect(v.Min.X+4, v.Max.Y-24, v.Max.X, v.Max.Y), "No pictures in this folder", ui.Small, ui.Left, ui.Fade(w.Text, 0x90))
	}
	w.ClipSpots(from, v)
	w.ScrollBar(img, image.Rect(r.Max.X-10, v.Min.Y, r.Max.X-6, v.Max.Y), g.top, g.rows, g.all)
}

func (w *window) folder(img *image.RGBA, b image.Rectangle, up bool) {
	c := b.Min.Add(b.Size().Div(2))
	col := ui.Fade(w.Accent, 0xff)
	ui.RoundRect(img, image.Rect(c.X-24, c.Y-18, c.X-2, c.Y), 4, ui.Mixed(w.Background, col, 0x50))
	ui.RoundRect(img, image.Rect(c.X-24, c.Y-12, c.X+24, c.Y+18), 5, col)
	if up {
		w.LabelIn(img, image.Rect(c.X-20, c.Y-12, c.X+20, c.Y+18), "↑", ui.Title, ui.Center, w.Background)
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
