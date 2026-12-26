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
	at := sideW + 10
	for _, b := range []struct {
		label string
		do    func()
		on    bool
	}{{"‹", w.goBack, len(w.back) > 0}, {"›", w.goNext, len(w.next) > 0}, {"↑", w.goUp, w.dir != "/" && w.dir != trashPath}} {
		r := image.Rect(at, 10, at+30, 40)
		if b.on {
			w.Button(img, r, b.label, b.do)
		} else {
			w.Bold.Center(img, b.label, at+15, 25, 15, 30, ui.Fade(w.Text, 0x40))
		}
		at += 34
	}
	more := image.Rect(w.size.X-42, 10, w.size.X-12, 40)
	w.Button(img, more, "", w.optionsMenu)
	for i := range 3 {
		y := 20 + i*5
		ui.RoundRect(img, image.Rect(more.Min.X+9, y-1, more.Max.X-9, y+1), 0, w.Text)
	}
	box := image.Rect(at+6, 10, more.Min.X-8, 40)
	if w.pathField != nil {
		ui.RoundRect(img, box, 6, w.Highlight)
		w.pathField.Draw(img, w.Thin, image.Rect(box.Min.X+10, box.Min.Y, box.Max.X-10, box.Max.Y), 14, w.Text, w.Accent)
		return
	}
	if len(w.find.Text) > 0 {
		ui.RoundRect(img, box, 6, w.Highlight)
		label := "Find: "
		w.Thin.Left(img, label, box.Min.X+10, 25, 14, ui.Fade(w.Text, 0x90))
		x := box.Min.X + 10 + w.Thin.Width(label, 14)
		w.find.Draw(img, w.Thin, image.Rect(x, box.Min.Y, box.Max.X-10, box.Max.Y), 14, w.Text, w.Accent)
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
	room, n := box.Dx(), 0
	for n < len(parts) {
		need := min(w.Thin.Width(parts[n].name, 14), 260) + 26
		if room < need && n > 0 {
			break
		}
		room -= need
		n++
	}
	w.Spot(box, w.editPath)
	x := box.Min.X
	for i := n - 1; i >= 0; i-- {
		name := w.Thin.Clip(parts[i].name, 14, 260)
		r := image.Rect(x, 10, x+w.Thin.Width(name, 14)+16, 40)
		if w.Spot(r, func() { w.visit(parts[i].path) }) {
			ui.RoundRect(img, r, 6, ui.Fade(w.Highlight, w.Highlight.A/2))
		}
		c := w.Text
		if i > 0 {
			c.A = 0xa0
		}
		w.Thin.Left(img, name, x+8, 25, 14, c)
		x = r.Max.X
		if i > 0 {
			w.Thin.Left(img, "›", x+2, 25, 14, ui.Fade(w.Text, 0x60))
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
		hover := w.Spot(r, func() { w.openPlace(p) })
		switch {
		case p.path != "" && p.path == w.over:
			ui.RoundRect(img, r, 7, ui.Fade(w.Accent, 0x70))
		case p.path != "" && p.path == w.dir:
			ui.RoundRect(img, r, 7, w.Highlight)
		case hover:
			ui.RoundRect(img, r, 7, ui.Fade(w.Highlight, w.Highlight.A/2))
		}
		c := w.Text
		if p.disk != nil && p.path == "" {
			c.A = 0x90
		}
		mid, room := (r.Min.Y+r.Max.Y)/2, r.Dx()-46
		w.placeIcon(img, p, r.Min.X+8, mid)
		if p.disk != nil && p.path != "" {
			room -= 24
			e := image.Rect(r.Max.X-28, r.Min.Y+3, r.Max.X-4, r.Max.Y-3)
			if w.Spot(e, func() { w.ejectPlace(p) }) {
				ui.RoundRect(img, e, 5, w.Highlight)
			}
			w.Bold.Center(img, "⏏", (e.Min.X+e.Max.X)/2, mid, 13, 24, ui.Fade(w.Text, 0xa0))
		}
		w.Thin.Left(img, w.Thin.Clip(p.name, 14, room), r.Min.X+36, mid, 14, c)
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
func (w *window) placeIcon(img *image.RGBA, p place, x, mid int) {
	names := p.icons()
	key := "place " + names[0]
	icon, known := w.icons[key]
	if !known {
		icon = w.themeIcon(names)
		w.icons[key] = icon
	}
	if icon != nil {
		ui.DrawIcon(img, icon, image.Rect(x, mid-iconPx/2, x+iconPx, mid+iconPx/2))
		return
	}
	x += 2
	c := ui.Fade(w.Accent, 0xe0)
	switch {
	case p.disk != nil:
		ui.RoundRect(img, image.Rect(x, mid-5, x+16, mid+6), 3, c)
		ui.RoundRect(img, image.Rect(x+11, mid+1, x+14, mid+4), 1.5, w.Background)
	case p.path == trashPath:
		ui.RoundRect(img, image.Rect(x+2, mid-4, x+14, mid+8), 3, c)
		ui.RoundRect(img, image.Rect(x, mid-7, x+16, mid-5), 1, c)
	default:
		w.folderIcon(img, image.Rect(x-1, mid-9, x+17, mid+9))
	}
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
			ui.RoundRect(part, row, 6, ui.Fade(w.Accent, 0x70))
		case w.sel[e.path]:
			ui.RoundRect(part, row, 6, ui.Fade(w.Accent, 0x48))
		}
		if i == w.cursor {
			ui.RoundRect(part, image.Rect(row.Min.X, mid-7, row.Min.X+3, mid+7), 1.5, w.Accent)
		}
		c := w.Text
		if e.hidden() || w.cut[e.path] {
			c.A = 0x80
		}
		w.entryIcon(part, e, a.Min.X+18, mid)
		w.Thin.Left(part, w.Thin.Clip(printable(e.name), 14, w.nameWidth()), a.Min.X+46, mid, 14, c)
		c.A = 0x90
		if !e.dir {
			s := sizeText(e.size)
			w.Thin.Left(part, s, sizeX-w.Thin.Width(s, 13), mid, 13, c)
		}
		if w.whenW() > 0 {
			w.Thin.Left(part, timeText(e.time), timeX, mid, 13, c)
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
		w.Thin.Center(part, w.Thin.Clip(s, 15, a.Dx()-40), (a.Min.X+a.Max.X)/2, a.Min.Y+a.Dy()/3, 15, a.Dx(), ui.Fade(w.Text, 0x90))
	}
	if m := w.maxScroll(); m > 0 {
		h := a.Dy()
		long := max(30, h*h/(h+m))
		top := a.Min.Y + w.scroll*(h-long)/m
		ui.RoundRect(img, image.Rect(a.Max.X-8, top, a.Max.X-3, top+long), 2.5, w.Highlight)
	}
	if !w.band.Empty() {
		ui.RoundRect(part, w.band, 2, ui.Fade(w.Accent, 0x30))
	}
	// The head comes last, over rows that are half visible.
	head := image.Rect(sideW, barH, w.size.X, barH+headH)
	column := func(name, by string, x0, x1, textX int, right bool) {
		r := image.Rect(x0, head.Min.Y, x1, head.Max.Y)
		if w.Spot(r, func() { w.sortBy(by) }) {
			ui.RoundRect(img, r.Inset(2), 5, ui.Fade(w.Highlight, w.Highlight.A/2))
		}
		if w.order.by == by {
			name += map[bool]string{true: " ↓", false: " ↑"}[w.order.down]
		}
		if right {
			textX -= w.Thin.Width(name, 12)
		}
		w.Thin.Left(img, name, textX, (r.Min.Y+r.Max.Y)/2, 12, ui.Fade(w.Text, 0x90))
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
		ui.RoundRect(img, r, 7, ui.Fade(w.Highlight, w.Highlight.A/2))
		text, part := k.line()
		if part >= 0 {
			bar := image.Rect(r.Min.X+12, r.Max.Y-9, r.Max.X-84, r.Max.Y-5)
			ui.RoundRect(img, bar, 2, w.Highlight)
			bar.Max.X = bar.Min.X + int(float64(bar.Dx())*min(part, 1))
			ui.RoundRect(img, bar, 2, w.Accent)
			w.Thin.Left(img, w.Thin.Clip(text, 13, r.Dx()-110), r.Min.X+12, r.Min.Y+13, 13, w.Text)
		} else {
			w.Thin.Left(img, w.Thin.Clip(text, 13, r.Dx()-110), r.Min.X+12, (r.Min.Y+r.Max.Y)/2, 13, w.Text)
		}
		w.Button(img, image.Rect(r.Max.X-74, r.Min.Y+5, r.Max.X-6, r.Max.Y-5), "Stop", func() { k.cancel() })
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
	w.Thin.Left(img, w.Thin.Clip(left, 12, w.size.X-sideW-160), sideW+16, y+statusH/2, 12, ui.Fade(w.Text, 0xb0))
	if w.dir != trashPath {
		s := freeText(w.dir)
		w.Thin.Left(img, s, w.size.X-14-w.Thin.Width(s, 12), y+statusH/2, 12, ui.Fade(w.Text, 0x90))
	}
}
