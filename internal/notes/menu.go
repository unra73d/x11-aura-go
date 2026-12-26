package notes

import (
	"image"

	"github.com/unra73d/x11-aura-go/internal/ui"
)

type item struct {
	label, key string
	off        bool
	do         func() // without a label it is a line
}

type menu struct {
	at    image.Point
	items []item
	sel   int // with the keys, or -1
}

func (w *window) openMenu(at image.Point, items ...item) {
	w.menu, w.bar, w.dirty = &menu{at, items, -1}, nil, true
}

// mainMenu opens under the button at the end of the tabs.
func (w *window) mainMenu() {
	t := w.tab()
	save, wrap := "Save", "Word wrap"
	if t.Path == "" {
		save = "Save…" // it will ask where
	}
	if !w.NoWrap {
		wrap = "✓ Word wrap"
	}
	l := []item{
		{label: "Open…", key: "Ctrl+O", do: w.openFile},
		{label: save, key: "Ctrl+S", off: t.empty() || !t.own(), do: w.save},
		{label: "Save as…", key: "Ctrl+Shift+S", off: t.empty(), do: w.saveAs},
		{label: "Read the file again", key: "Ctrl+R", off: t.Path == "" || !t.Changed, do: w.readAgain},
		{label: "Reopen closed tab", key: "Ctrl+Shift+T", off: len(w.Closed) == 0, do: w.openClosed},
		{},
		{label: "Undo", key: "Ctrl+Z", off: len(t.undos) == 0, do: w.undoIt},
		{label: "Redo", key: "Ctrl+Y", off: len(t.redos) == 0, do: w.redoIt},
	}
	read := "Read aloud"
	switch {
	case w.voice != nil:
		read = "Stop reading"
	case t.selected() != "":
		read = "Read the selection aloud"
	}
	l = append(l, w.textItems()...)
	w.openMenu(image.Pt(w.size.X, headH-2), append(l,
		item{},
		item{label: "Find…", key: "Ctrl+F", do: w.findText},
		item{label: "Replace…", key: "Ctrl+H", do: w.replaceText},
		item{label: read, key: "Ctrl+P", off: w.voice == nil && t.empty(), do: w.readAloud},
		item{label: wrap, do: w.wrap},
		item{label: "Larger text", key: "Ctrl++", do: func() { w.zoom(1) }},
		item{label: "Smaller text", key: "Ctrl+-", do: func() { w.zoom(-1) }},
	)...)
}

func (w *window) textItems() []item {
	none := w.tab().selected() == ""
	return []item{
		{label: "Cut", key: "Ctrl+X", off: none, do: func() { w.copy(true, w.when) }},
		{label: "Copy", key: "Ctrl+C", off: none, do: func() { w.copy(false, w.when) }},
		{label: "Paste", key: "Ctrl+V", do: w.paste},
		{label: "Select all", key: "Ctrl+A", do: w.selectAll},
	}
}

func (w *window) drawMenu(img *image.RGBA) {
	m := w.menu
	if m == nil {
		return
	}
	menuRow := max(15, min(26, (w.size.Y-50)/len(m.items))) // all of it must fit
	s := image.Pt(180, 12)
	for _, i := range m.items {
		s.X = max(s.X, w.Thin.Width(i.label, 13)+w.Thin.Width(i.key, 12)+60)
		if i.label == "" {
			s.Y += 9
		} else {
			s.Y += menuRow
		}
	}
	at := image.Pt(max(4, min(m.at.X, w.size.X-s.X-6)), max(4, min(m.at.Y, w.size.Y-s.Y-6)))
	r := image.Rectangle{Min: at, Max: at.Add(s)}
	w.Spot(img.Rect, func() { w.menu = nil })
	ui.RoundRect(img, r.Inset(-1), 9, ui.Fade(w.Text, 0x40))
	ui.RoundRect(img, r, 8, w.Background)
	y := r.Min.Y + 6
	for i, it := range m.items {
		if it.label == "" {
			ui.RoundRect(img, image.Rect(r.Min.X+10, y+4, r.Max.X-10, y+5), 0, w.Highlight)
			y += 9
			continue
		}
		row := image.Rect(r.Min.X+6, y, r.Max.X-6, y+menuRow)
		c := w.Text
		if it.off {
			w.Spot(row, func() {})
			c = ui.Fade(c, 0x50)
		} else if w.Spot(row, func() { w.menu = nil; it.do() }) || i == m.sel {
			ui.RoundRect(img, row, 6, w.Highlight)
		}
		w.Thin.Left(img, it.label, row.Min.X+10, y+menuRow/2, 13, c)
		w.Thin.Left(img, it.key, row.Max.X-10-w.Thin.Width(it.key, 12), y+menuRow/2, 12, ui.Fade(w.Text, 0x60))
		y += menuRow
	}
}

func (w *window) menuKey(k ui.Key) {
	m, step := w.menu, 0
	switch k.Sym {
	case ui.KeyEscape:
		w.menu = nil
	case ui.KeyDown, ui.KeyTab:
		step = 1
	case ui.KeyUp:
		step = -1
	case ui.KeyReturn:
		if m.sel >= 0 {
			w.menu = nil
			m.items[m.sel].do()
		}
	}
	if step == 0 {
		return
	}
	if m.sel < 0 && step < 0 {
		m.sel = 0
	}
	for range m.items {
		m.sel = (m.sel + step + len(m.items)) % len(m.items)
		if i := m.items[m.sel]; i.label != "" && !i.off {
			break
		}
	}
}
