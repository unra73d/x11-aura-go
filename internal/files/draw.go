package files

import (
	"fmt"
	"image"
	"image/color"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const iconEject = `<path d="M12 15V4M8 8l4-4 4 4M5 18h14"/>`

func (w *window) draw() {
	w.dirty = false
	w.scroll = max(0, min(w.scroll, w.maxScroll()))
	img := w.Begin(w.size)
	ui.RoundRect(img, img.Rect, 0, w.Background)
	w.drawList(img)
	w.drawSide(img)
	w.drawBar(img)
	w.drawStatus(img)
	w.drawChooser(img)
	w.drawPreview(img)
	w.drawMenu(img)
	w.drawDialog(img)
	w.x.Put(w.win, w.gc, img)
}

func (w *window) drawBar(img *image.RGBA) {
	ui.RoundRect(img, image.Rect(sideW, barH-1, w.size.X, barH), 0, w.Highlight)
	mid := barH / 2
	at := sideW + 10
	for _, b := range []struct {
		label string
		do    func()
		on    bool
	}{{"‹", w.goBack, len(w.back) > 0}, {"›", w.goNext, len(w.next) > 0}, {"↑", w.goUp, w.dir != "/" && w.dir != trashPath}} {
		r := image.Rect(at, mid-ui.ButtonHeight/2, at+30, mid+ui.ButtonHeight/2)
		w.ButtonAs(img, r, b.label, ui.ButtonStyle{Disabled: !b.on}, b.do)
		at += 34
	}
	more := image.Rect(w.size.X-12-ui.IconButtonSize, (barH-ui.IconButtonSize)/2, w.size.X-12, (barH+ui.IconButtonSize)/2)
	w.IconButton(img, more, ui.IconMenu, ui.IconButtonStyle{On: w.menu != nil}, w.optionsMenu)
	box := image.Rect(at+6, mid-ui.ControlHeight/2, more.Min.X-8, mid+ui.ControlHeight/2)
	if w.pathField != nil {
		w.FieldBox(img, box, w.pathField, "", true, nil)
		return
	}
	if len(w.find.Text) > 0 {
		label := "Find: "
		x := box.Min.X + ui.FieldPadLeft
		labelW := w.TextWidth(label, ui.Body)
		text := image.Rect(x+labelW, box.Min.Y, box.Max.X-ui.FieldPadRight, box.Max.Y)
		w.FieldBoxIn(img, box, text, &w.find, "", true, nil)
		w.LabelIn(img, image.Rect(x, box.Min.Y, x+labelW, box.Max.Y), label, ui.Body, ui.Left, ui.Fade(w.Text, ui.FadeHint))
		return
	}
	// The parts of the path, from the right, as many as fit.
	type part struct{ name, path string }
	var parts []part
	if w.dir == trashPath {
		parts = []part{{"Trash", trashPath}}
	} else {
		for p := w.dir; ; p = filepath.Dir(p) {
			if s := short(p); s == "~" {
				parts = append(parts, part{"Home", p})
				break
			}
			if p == "/" {
				parts = append(parts, part{"/", p})
				break
			}
			parts = append(parts, part{filepath.Base(p), p})
		}
	}
	names := make([]string, len(parts))
	for i := range parts {
		names[i] = w.ClipText(parts[i].name, ui.Title, 260)
	}
	room, n := box.Dx(), 0
	for n < len(parts) {
		need := w.ButtonWidth(names[n], ui.Quiet)
		if room < need && n > 0 {
			break
		}
		room -= need
		n++
	}
	w.Spot(box, w.editPath)
	x := box.Min.X
	for i := n - 1; i >= 0; i-- {
		r := image.Rect(x, mid-ui.ButtonHeight/2, x+w.ButtonWidth(names[i], ui.Quiet), mid+ui.ButtonHeight/2)
		c := w.Text
		if i > 0 {
			c.A = 0xa0
		}
		w.ButtonAs(img, r, names[i], ui.ButtonStyle{Kind: ui.Quiet, Color: c}, func() { w.visit(parts[i].path) })
		x = r.Max.X
		if i > 0 {
			w.LabelIn(img, image.Rect(x+2, mid-ui.ButtonHeight/2, x+12, mid+ui.ButtonHeight/2), "›", ui.Body, ui.Center, ui.Fade(w.Text, 0x60))
			x += 10
		}
	}
}

func (w *window) editPath() {
	f := ui.NewField(w.dir)
	if w.dir == trashPath {
		f = ui.Field{}
	}
	w.pathField, w.dirty = &f, true
}

const placeH = 32

func (w *window) placeAt(p image.Point) int {
	if i := (p.Y - 12) / placeH; p.X < sideW && p.Y >= 12 && i < len(w.places) {
		return i
	}
	return -1
}

func (w *window) drawSide(img *image.RGBA) {
	ui.RoundRect(img, image.Rect(0, 0, sideW, w.size.Y), 0, w.Background)
	ui.RoundRect(img, image.Rect(0, 0, sideW, w.size.Y), 0, ui.Fade(w.Highlight, w.Highlight.A/4))
	for i, p := range w.places {
		r := image.Rect(8, 12+i*placeH, sideW-8, 12+(i+1)*placeH-2)
		row, eject := r, image.Rectangle{}
		if p.disk != nil && p.path != "" {
			row.Max.X -= 32
			eject = image.Rect(r.Max.X-30, r.Min.Y+2, r.Max.X-2, r.Max.Y-2)
		}
		w.Choice(img, row, ui.ChoiceItem{Label: p.name, Icon: w.placeIcon(p),
			Selected: p.path != "" && p.path == w.dir,
			Drop:     p.path != "" && p.path == w.over,
			Dim:      p.disk != nil && p.path == ""}, func() { w.openPlace(p) })
		if !eject.Empty() {
			w.IconButton(img, eject, iconEject, ui.IconButtonStyle{}, func() { w.ejectPlace(p) })
		}
	}
}

// themeIcon is the first of these icons that the theme has, or nil.
func (w *window) themeIcon(names []string) *image.RGBA {
	for _, n := range names {
		if icon := ui.LoadIcon(apps.ThemeIcon(n, w.IconTheme, iconPx), iconPx); icon != nil {
			return icon
		}
	}
	return nil
}

// placeIcon takes the icon from the theme, like the list does. Without one it draws a simple sign.
func (w *window) placeIcon(p place) *image.RGBA {
	names := p.icons()
	key := "place " + names[0]
	icon, known := w.icons[key]
	if !known {
		icon = w.themeIcon(names)
		if icon == nil {
			icon = image.NewRGBA(image.Rect(0, 0, iconPx, iconPx))
			c, mid := ui.Fade(w.Accent, 0xe0), iconPx/2
			switch {
			case p.disk != nil:
				ui.RoundRect(icon, image.Rect(2, mid-5, 18, mid+6), 3, c)
				ui.RoundRect(icon, image.Rect(13, mid+1, 16, mid+4), 1.5, w.Background)
			case p.path == trashPath:
				ui.RoundRect(icon, image.Rect(4, mid-4, 16, mid+8), 3, c)
				ui.RoundRect(icon, image.Rect(2, mid-7, 18, mid-5), 1, c)
			default:
				w.folderIcon(icon, image.Rect(1, mid-9, 19, mid+9))
			}
		}
		w.icons[key] = icon
	}
	return icon
}

func (w *window) folderIcon(img *image.RGBA, r image.Rectangle) {
	c, s := w.Accent, r.Dx()
	ui.RoundRect(img, image.Rect(r.Min.X+s/18, r.Min.Y+s*3/18, r.Min.X+s*9/18, r.Min.Y+s*9/18), float64(s)/12, ui.Fade(c, 0xb0))
	ui.RoundRect(img, image.Rect(r.Min.X+s/18, r.Min.Y+s*5/18, r.Max.X-s/18, r.Max.Y-s*3/18), float64(s)/9, c)
}

// kinds have a colour each.
var kinds = []struct {
	prefix string
	c      color.NRGBA
}{
	{"image/", color.NRGBA{R: 0x4c, G: 0xaf, B: 0x7a, A: 0xff}},
	{"video/", color.NRGBA{R: 0xb0, G: 0x6a, B: 0xd6, A: 0xff}},
	{"audio/", color.NRGBA{R: 0xe0, G: 0x8a, B: 0x3c, A: 0xff}},
	{"application/pdf", color.NRGBA{R: 0xd9, G: 0x4f, B: 0x4f, A: 0xff}},
	{"application/zip", color.NRGBA{R: 0xb5, G: 0x9a, B: 0x3d, A: 0xff}},
	{"application/x-", color.NRGBA{R: 0x7c, G: 0x8a, B: 0x9e, A: 0xff}},
	{"application/vnd", color.NRGBA{R: 0x4a, G: 0x8f, B: 0xd6, A: 0xff}},
	{"text/", color.NRGBA{R: 0x8a, G: 0x9b, B: 0xb0, A: 0xff}},
}

func (w *window) entryIcon(img *image.RGBA, e *entry, x, mid int) {
	mime := "inode/directory"
	if !e.dir {
		mime = apps.MimeByName(e.name)
	}
	key, names := mime, []string{strings.ReplaceAll(mime, "/", "-")}
	if e.dir {
		names = []string{"folder"}
		if i := slices.IndexFunc(w.places, func(p place) bool { return p.path == e.path && p.icon != "" }); i >= 0 {
			names = w.places[i].icons() // the same as at the side
			key = "place " + names[0]
		}
	} else if group, _, ok := strings.Cut(mime, "/"); ok {
		names = append(names, group+"-x-generic")
	}
	icon, known := w.icons[key]
	if !known {
		if icon = w.themeIcon(names); icon == nil {
			icon = image.NewRGBA(image.Rect(0, 0, iconPx, iconPx))
			if e.dir {
				w.folderIcon(icon, icon.Rect)
			} else {
				c := color.NRGBA{R: 0x7c, G: 0x86, B: 0x94, A: 0xff}
				for _, k := range kinds {
					if strings.HasPrefix(mime, k.prefix) {
						c = k.c
						break
					}
				}
				ui.RoundRect(icon, image.Rect(3, 1, iconPx-3, iconPx-1), 3, c)
				for i := range 3 {
					ui.RoundRect(icon, image.Rect(6, 6+i*4, iconPx-6-i*2, 8+i*4), 0, color.NRGBA{R: 255, G: 255, B: 255, A: 0xb0})
				}
			}
		}
		w.icons[key] = icon
	}
	ui.DrawIcon(img, icon, image.Rect(x, mid-iconPx/2, x+iconPx, mid+iconPx/2))
	if e.link {
		ui.RoundRect(img, image.Rect(x-2, mid+3, x+7, mid+12), 4, w.Background)
		ui.RoundRect(img, image.Rect(x, mid+5, x+5, mid+10), 2.5, w.Text)
	}
}

func (w *window) drawList(img *image.RGBA) {
	a := w.listArea()
	from := w.Count()
	part := img.SubImage(a).(*image.RGBA)
	if w.over == w.dir && w.over != "" {
		ui.RoundRect(part, a, 0, ui.Fade(w.Accent, 0x18))
	}
	sizeX, timeX := w.size.X-w.whenW()-30, w.size.X-timeW-8
	for i := w.scroll / rowH; i < len(w.shown); i++ {
		y := a.Min.Y + i*rowH - w.scroll
		if y >= a.Max.Y {
			break
		}
		e := w.shown[i]
		row, mid := image.Rect(a.Min.X+6, y, a.Max.X-12, y+rowH), y+rowH/2
		switch {
		case e.path == w.over:
			ui.RoundRect(part, row, ui.ChoiceRadius, ui.Fade(w.Accent, 0x70))
		case w.sel[e.path]:
			ui.RoundRect(part, row, ui.ChoiceRadius, ui.Fade(w.Accent, 0x48))
		}
		if i == w.cursor {
			w.RowMark(part, row, w.Accent)
		}
		c := w.Text
		if e.hidden() || w.cut[e.path] {
			c.A = 0x80
		}
		w.entryIcon(part, e, a.Min.X+18, mid)
		w.LabelIn(part, image.Rect(a.Min.X+46, y, a.Min.X+46+w.nameWidth(), y+rowH), printable(e.name), ui.Body, ui.Left, c)
		c.A = 0x90
		if !e.dir {
			w.LabelIn(part, image.Rect(sizeX-sizeW, y, sizeX, y+rowH), sizeText(e.size), ui.Small, ui.Right, c)
		}
		if w.whenW() > 0 {
			w.LabelIn(part, image.Rect(timeX, y, w.size.X-12, y+rowH), timeText(e.time), ui.Small, ui.Left, c)
		}
	}
	w.ClipSpots(from, a)
	if len(w.shown) == 0 {
		s := "This folder is empty"
		switch {
		case w.loading:
			s = "Loading…"
		case w.err != nil:
			s = plainError(w.err)
		case len(w.find.Text) > 0:
			s = "Nothing has this in its name"
		case w.dir == trashPath:
			s = "The trash is empty"
		}
		cy := a.Min.Y + a.Dy()/3
		w.LabelIn(part, image.Rect(a.Min.X+20, cy-15, a.Max.X-20, cy+15), s, ui.Body, ui.Center, ui.Fade(w.Text, ui.FadeHint))
	}
	if m := w.maxScroll(); m > 0 {
		w.ScrollBar(img, image.Rect(a.Max.X-8, a.Min.Y, a.Max.X-3, a.Max.Y), w.scroll, a.Dy(), a.Dy()+m)
	}
	if !w.band.Empty() {
		ui.RoundRect(part, w.band, 2, ui.Fade(w.Accent, 0x30))
	}
	// The head comes last, over rows that are half visible.
	head := image.Rect(sideW, barH, w.size.X, barH+headH)
	column := func(name, by string, x0, x1, textX int, right bool) {
		hit := image.Rect(x0, head.Min.Y, x1, head.Max.Y)
		w.ButtonAs(img, hit, "", ui.ButtonStyle{Kind: ui.Quiet}, func() { w.sortBy(by) })
		if w.order.by == by {
			name += map[bool]string{true: " ↓", false: " ↑"}[w.order.down]
		}
		text, align := image.Rect(textX, head.Min.Y, x1, head.Max.Y), ui.Left
		if right {
			text, align = image.Rect(x0, head.Min.Y, textX, head.Max.Y), ui.Right
		}
		w.LabelIn(img, text, name, ui.Hint, align, color.NRGBA{})
	}
	when := "Changed"
	if w.dir == trashPath {
		when = "Thrown away"
	}
	column("Name", "name", sideW+6, sizeX-sizeW, sideW+46, false)
	column("Size", "size", sizeX-sizeW, sizeX+8, sizeX, true)
	if w.whenW() > 0 {
		column(when, "time", timeX-8, w.size.X-12, timeX, false)
	}
}

// printable shows control characters in names, which could hide something.
func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069 {
			return '�'
		}
		return r
	}, s)
}

func (w *window) drawStatus(img *image.RGBA) {
	y := w.size.Y - w.foot()
	for i, k := range w.works {
		top := y - workH*(len(w.works)-i)
		r := image.Rect(sideW+6, top+2, w.size.X-6, top+workH-2)
		ui.RoundRect(img, image.Rect(sideW, top, w.size.X, top+workH), 0, w.Background)
		w.Card(img, r, ui.CardStyle{Fill: ui.Fade(w.Highlight, w.Highlight.A/2)})
		text, part := k.line()
		label := image.Rect(r.Min.X+12, r.Min.Y, r.Max.X-98, r.Max.Y)
		if part >= 0 {
			w.ProgressBar(img, image.Rect(r.Min.X+12, r.Max.Y-5-ui.ProgressHeight, r.Max.X-84, r.Max.Y-5), part)
			label.Max.Y = r.Min.Y + 26
		}
		w.LabelIn(img, label, text, ui.Small, ui.Left, w.Text)
		w.Button(img, image.Rect(r.Max.X-74, (r.Min.Y+r.Max.Y-ui.ButtonHeight)/2, r.Max.X-6, (r.Min.Y+r.Max.Y+ui.ButtonHeight)/2), "Stop", func() { k.cancel() })
	}
	ui.RoundRect(img, image.Rect(sideW, y, w.size.X, y+1), 0, ui.Fade(w.Highlight, w.Highlight.A/2))
	left := things(len(w.shown))
	if sel := w.selected(); len(sel) > 0 {
		var n int64
		for _, e := range sel {
			if !e.dir {
				n += e.size
			}
		}
		left = fmt.Sprintf("%d of %d selected", len(sel), len(w.shown))
		if n > 0 {
			left += ", " + sizeText(n)
		}
	}
	if time.Now().Before(w.saidUntil) {
		left = w.said
	} else if w.loading && len(w.shown) > 0 {
		left += ", loading…"
	}
	w.LabelIn(img, image.Rect(sideW+16, y, w.size.X-144, y+statusH), left, ui.Hint, ui.Left, ui.Fade(w.Text, 0xb0))
	if w.dir != trashPath {
		s := freeText(w.dir)
		sw := w.TextWidth(s, ui.Hint)
		w.LabelIn(img, image.Rect(w.size.X-14-sw, y, w.size.X-14, y+statusH), s, ui.Hint, ui.Right, ui.Fade(w.Text, ui.FadeHint))
	}
}
