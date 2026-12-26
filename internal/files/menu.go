package files

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"

	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/fileops"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

type item struct {
	label, key string
	danger     bool
	mark       mark
	do         func() // nil and no label is a line
}

// mark is the box in front of an option.
type mark int

const (
	noMark mark = iota
	markOff
	markOn
)

func marked(on bool) mark {
	if on {
		return markOn
	}
	return markOff
}

type menu struct {
	at    image.Point
	items []item
	sel   int // with the keys, or -1
}

const (
	menuRow = 30
	markW   = 24
)

// indent is the room for the marks.
func (m *menu) indent() int {
	for _, i := range m.items {
		if i.mark != noMark {
			return markW
		}
	}
	return 0
}

func (m *menu) size(p *ui.Paint) image.Point {
	s := image.Pt(200, 12)
	for _, i := range m.items {
		s.X = max(s.X, p.Thin.Width(i.label, 14)+p.Thin.Width(i.key, 12)+60+m.indent())
		if i.label == "" {
			s.Y += 9
		} else {
			s.Y += menuRow
		}
	}
	return s
}

func (w *window) openMenu(at image.Point, items []item) {
	w.menu = &menu{at, items, -1}
	w.dirty = true
}

func (w *window) drawMenu(img *image.RGBA) {
	m := w.menu
	if m == nil {
		return
	}
	s := m.size(w.Paint)
	at := image.Pt(max(4, min(m.at.X, w.size.X-s.X-6)), max(4, min(m.at.Y, w.size.Y-s.Y-6)))
	r := image.Rectangle{Min: at, Max: at.Add(s)}
	w.ClipSpots(0, image.Rectangle{})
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
		if w.Spot(row, func() { w.menu = nil; it.do() }) || i == m.sel {
			ui.RoundRect(img, row, 6, w.Highlight)
		}
		col := w.Text
		if it.danger {
			col = ui.Red
		}
		x, mid := row.Min.X+12, y+menuRow/2
		if it.mark != noMark {
			box := image.Rect(x, mid-6, x+12, mid+6)
			ui.RoundRect(img, box, 3, ui.Fade(w.Text, 0x60))
			ui.RoundRect(img, box.Inset(1), 2, w.Background)
			if it.mark == markOn {
				ui.RoundRect(img, box.Inset(3), 1.5, w.Accent)
			}
		}
		w.Thin.Left(img, it.label, x+m.indent(), mid, 14, col)
		w.Thin.Left(img, it.key, row.Max.X-10-w.Thin.Width(it.key, 12), y+menuRow/2, 12, ui.Fade(w.Text, 0x80))
		y += menuRow
	}
}

func (w *window) menuKey(k ui.Key) {
	m := w.menu
	step := 0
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
			if w.menu != nil && len(w.menu.items) == len(m.items) {
				w.menu.sel = m.sel // it has stayed open
			}
		}
	}
	if step != 0 {
		if m.sel < 0 && step < 0 {
			m.sel = 0
		}
		for range m.items {
			m.sel = (m.sel + step + len(m.items)) % len(m.items)
			if m.items[m.sel].label != "" {
				break
			}
		}
	}
}

// optionsMenu opens under the button at the end of the bar. It stays open while options are changed.
func (w *window) optionsMenu() {
	change := func(do func()) func() {
		return func() {
			do()
			w.remember()
			w.optionsMenu()
		}
	}
	by := func(label, by string) item {
		return item{label: label, mark: marked(w.order.by == by), do: change(func() {
			o := w.order
			o.by = by
			w.setOrder(o)
		})}
	}
	w.openMenu(image.Pt(w.size.X, barH-4), []item{
		{label: "Show hidden files", key: "Ctrl+H", mark: marked(w.hidden), do: change(w.toggleHidden)},
		{label: "Folders first", mark: marked(!w.order.mixed), do: change(func() {
			o := w.order
			o.mixed = !o.mixed
			w.setOrder(o)
		})},
		{label: "Open with one click", mark: marked(w.oneClick), do: change(func() { w.oneClick = !w.oneClick })},
		{},
		by("Sort by name", "name"), by("Sort by size", "size"), by("Sort by date", "time"),
		{label: "Reverse the order", mark: marked(w.order.down), do: change(func() {
			o := w.order
			o.down = !o.down
			w.setOrder(o)
		})},
		{},
		{label: "New window", key: "Ctrl+N", do: func() { openWindow(w.dir) }},
		{label: "Colours and icons…", do: func() { apps.Start("", "aura-settings", "-page", "Look") }},
	})
}

// fileMenu is what can be done with the chosen files, or with the folder if there are none.
func (w *window) fileMenu(at image.Point) {
	if w.pick != nil {
		w.openMenu(at, []item{{label: "New folder…", key: "Ctrl+Shift+N", do: w.newFolder},
			{label: "Show hidden files", key: "Ctrl+H", mark: marked(w.hidden), do: w.toggleHidden}})
		return
	}
	sel := w.selected()
	var l []item
	line := func() {
		if len(l) > 0 && l[len(l)-1].label != "" {
			l = append(l, item{})
		}
	}
	if w.dir == trashPath {
		if len(sel) > 0 {
			l = append(l, item{label: "Put back", do: func() { w.restore(sel) }},
				item{label: "Delete for good", key: "Del", danger: true, do: w.deleteFromTrash})
		}
		line()
		l = append(l, item{label: "Empty the trash", danger: true, do: w.emptyTrash})
		w.openMenu(at, l)
		return
	}
	paths := pathsOf(sel)
	if len(sel) > 0 {
		one := sel[0]
		if len(sel) == 1 && one.dir {
			l = append(l, item{label: "Open", key: "Enter", do: func() { w.visit(one.path) }},
				item{label: "Open in a new window", do: func() { openWindow(one.path) }})
		} else if !hasFolder(sel) {
			mime := apps.Mime(one.path)
			for i, a := range apps.Handlers(mime) {
				if i == 6 {
					break
				}
				label, key := "Open with "+a.Local, ""
				if i == 0 {
					label, key = "Open with "+a.Local, "Enter"
				}
				l = append(l, item{label: label, key: key, do: func() { w.openWith(a, paths) }})
			}
			l = append(l, item{label: "Other program…", do: func() { w.otherProgram(paths, mime) }})
			if len(sel) == 1 && one.info.Mode()&0o111 != 0 {
				l = append(l, item{label: "Run", do: func() { w.run(one.path) }})
			}
		}
		line()
		l = append(l, item{label: "Cut", key: "Ctrl+X", do: func() { w.copyFiles(true) }},
			item{label: "Copy", key: "Ctrl+C", do: func() { w.copyFiles(false) }})
	}
	l = append(l, item{label: "Paste", key: "Ctrl+V", do: w.paste})
	line()
	if len(sel) == 1 {
		l = append(l, item{label: "Rename…", key: "F2", do: w.rename})
		if sel[0].dir {
			p := sel[0].path
			if w.isFixed(p) {
				// it is always there
			} else if w.isBookmark(p) {
				l = append(l, item{label: "Remove from the side panel", do: func() { w.bookmark(p, false) }})
			} else {
				l = append(l, item{label: "Add to the side panel", do: func() { w.bookmark(p, true) }})
			}
		}
	}
	if len(sel) > 0 {
		l = append(l, item{label: "Copy the path", do: func() { w.copyText(strings.Join(paths, "\n")) }},
			item{label: "Properties", key: "Alt+Enter", do: w.properties})
		line()
		l = append(l, item{label: "Put in the trash", key: "Del", danger: true, do: func() { w.trash(paths) }})
	} else {
		hidden := "Show hidden files"
		if w.hidden {
			hidden = "Hide hidden files"
		}
		l = append(l, item{label: "New folder…", key: "Ctrl+Shift+N", do: w.newFolder},
			item{label: "New file…", do: w.newFile},
			item{label: "Open a terminal here", key: "F4", do: w.terminal}, item{},
			item{label: hidden, key: "Ctrl+H", do: w.toggleHidden},
			item{label: "Select everything", key: "Ctrl+A", do: w.selectAll})
	}
	w.openMenu(at, l)
}

func hasFolder(l []*entry) bool {
	for _, e := range l {
		if e.dir {
			return true
		}
	}
	return false
}

func pathsOf(l []*entry) (paths []string) {
	for _, e := range l {
		paths = append(paths, e.path)
	}
	return paths
}

func openWindow(path string) {
	if p, err := os.Executable(); err == nil {
		apps.Start("", p, "files", path) // the program is all of Aura
	}
}

func (w *window) openWith(a *apps.App, paths []string) {
	if err := a.Open(paths, w.dir); err != nil {
		w.showErrors([]error{err})
	}
}

// openFiles opens each kind of file with its usual program.
func (w *window) openFiles(list []*entry) {
	groups := map[string][]string{}
	found := map[string]*apps.App{}
	for _, e := range list {
		if e.dir {
			openWindow(e.path)
			continue
		}
		mime := apps.Mime(e.path)
		h := apps.Handlers(mime)
		if len(h) == 0 {
			w.otherProgram([]string{e.path}, mime)
			return
		}
		found[h[0].ID] = h[0]
		groups[h[0].ID] = append(groups[h[0].ID], e.path)
	}
	for id, paths := range groups {
		w.openWith(found[id], paths)
	}
}

func (w *window) run(path string) {
	w.ask(&dialog{title: "Run “" + filepath.Base(path) + "”?", text: "A program can do everything that you can. Run only what you trust.",
		buttons: []button{{"Cancel", false, nil}, {"Run", true, func() {
			if err := apps.Start(w.dir, path); err != nil {
				w.showErrors([]error{err})
			}
		}}}})
}

func (w *window) terminal() {
	for _, t := range []string{"x-terminal-emulator", "xterm"} {
		if apps.Start(w.dir, t) == nil {
			return
		}
	}
	w.note("No terminal was found")
}

func (w *window) rename() {
	sel := w.selected()
	if len(sel) != 1 || w.dir == trashPath {
		return
	}
	e := sel[0]
	w.prompt("Rename", e.name, "Rename", func(s string) error {
		to, err := fileops.Rename(e.path, s)
		if err != nil {
			return err
		}
		if to != e.path {
			from := e.path
			w.undo = &undo{"renaming", func() []error { return fileops.PutBack([]fileops.Move{{From: from, To: to}}) }}
			w.choose = []string{s}
			w.reload()
		}
		return nil
	})
	// The cursor goes before the ending, which usually stays.
	if ext := filepath.Ext(e.name); !e.dir && ext != e.name {
		w.top().field.At -= len([]rune(ext))
	}
}

func (w *window) create(title string, make func(path string) error) {
	if w.dir == trashPath {
		return
	}
	w.prompt(title, "", "Create", func(s string) error {
		if err := fileops.GoodName(s); err != nil {
			return err
		}
		if err := make(filepath.Join(w.dir, s)); err != nil {
			if os.IsExist(err) {
				return fmt.Errorf("%s exists already", s)
			}
			return err
		}
		w.choose = []string{s}
		w.reload()
		return nil
	})
}

func (w *window) newFolder() {
	w.create("New folder", func(p string) error {
		err := os.Mkdir(p, 0o777)
		if err == nil && w.pick != nil {
			w.visit(p) // it is for the file
		}
		return err
	})
}

func (w *window) newFile() {
	w.create("New file", func(p string) error {
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
		if err != nil {
			return err
		}
		return f.Close()
	})
}
