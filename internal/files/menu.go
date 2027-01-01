package files

import (
	"fmt"
	"image"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/fileops"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

func marked(on bool) ui.MenuMark {
	if on {
		return ui.MarkOn
	}
	return ui.MarkOff
}

func (w *window) openMenu(at image.Point, items []ui.MenuItem) {
	w.menu = ui.NewMenu(at, items, func() { w.menu = nil })
	w.dirty = true
}

func (w *window) drawMenu(img *image.RGBA) {
	if w.menu != nil {
		w.menu.Draw(w.Paint, img, w.size)
	}
}

func (w *window) menuKey(k ui.Key) {
	m := w.menu
	m.Key(k)
	if k.Sym == ui.KeyReturn && w.menu != nil && w.menu != m && len(w.menu.Items) == len(m.Items) {
		w.menu.Select(m.Selected()) // it has stayed open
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
	by := func(label, by string) ui.MenuItem {
		return ui.MenuItem{Label: label, Mark: marked(w.order.by == by), Do: change(func() {
			o := w.order
			o.by = by
			w.setOrder(o)
		})}
	}
	w.openMenu(image.Pt(w.size.X, barH-4), []ui.MenuItem{
		{Label: "Show hidden files", Key: "Ctrl+H", Mark: marked(w.hidden), Do: change(w.toggleHidden)},
		{Label: "Folders first", Mark: marked(!w.order.mixed), Do: change(func() {
			o := w.order
			o.mixed = !o.mixed
			w.setOrder(o)
		})},
		{Label: "Open with one click", Mark: marked(w.oneClick), Do: change(func() { w.oneClick = !w.oneClick })},
		{},
		by("Sort by name", "name"), by("Sort by size", "size"), by("Sort by date", "time"),
		{Label: "Reverse the order", Mark: marked(w.order.down), Do: change(func() {
			o := w.order
			o.down = !o.down
			w.setOrder(o)
		})},
		{},
		{Label: "New window", Key: "Ctrl+N", Do: func() { openWindow(w.dir) }},
		{Label: "Colours and icons…", Do: func() { apps.Start("", "aura-settings", "-page", "Look") }},
	})
}

// fileMenu is what can be done with the chosen files, or with the folder if there are none.
func (w *window) fileMenu(at image.Point) {
	if w.pick != nil {
		w.openMenu(at, []ui.MenuItem{{Label: "New folder…", Key: "Ctrl+Shift+N", Do: w.newFolder},
			{Label: "Show hidden files", Key: "Ctrl+H", Mark: marked(w.hidden), Do: w.toggleHidden}})
		return
	}
	sel := w.selected()
	var l []ui.MenuItem
	line := func() {
		if len(l) > 0 && l[len(l)-1].Label != "" {
			l = append(l, ui.MenuItem{})
		}
	}
	if w.dir == trashPath {
		if len(sel) > 0 {
			l = append(l, ui.MenuItem{Label: "Put back", Do: func() { w.restore(sel) }},
				ui.MenuItem{Label: "Delete for good", Key: "Del", Danger: true, Do: w.deleteFromTrash})
		}
		line()
		l = append(l, ui.MenuItem{Label: "Empty the trash", Danger: true, Do: w.emptyTrash})
		w.openMenu(at, l)
		return
	}
	paths := pathsOf(sel)
	if len(sel) > 0 {
		one := sel[0]
		if len(sel) == 1 && one.dir {
			l = append(l, ui.MenuItem{Label: "Open", Key: "Enter", Do: func() { w.visit(one.path) }},
				ui.MenuItem{Label: "Open in a new window", Do: func() { openWindow(one.path) }})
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
				l = append(l, ui.MenuItem{Label: label, Key: key, Do: func() { w.openWith(a, paths) }})
			}
			l = append(l, ui.MenuItem{Label: "Other program…", Do: func() { w.otherProgram(paths, mime) }})
			if len(sel) == 1 && one.info.Mode()&0o111 != 0 {
				l = append(l, ui.MenuItem{Label: "Run", Do: func() { w.run(one.path) }})
			}
		}
		line()
		l = append(l, ui.MenuItem{Label: "Cut", Key: "Ctrl+X", Do: func() { w.copyFiles(true) }},
			ui.MenuItem{Label: "Copy", Key: "Ctrl+C", Do: func() { w.copyFiles(false) }})
	}
	l = append(l, ui.MenuItem{Label: "Paste", Key: "Ctrl+V", Do: w.paste})
	line()
	if len(sel) == 1 {
		l = append(l, ui.MenuItem{Label: "Rename…", Key: "F2", Do: w.rename})
		if sel[0].dir {
			p := sel[0].path
			if w.isFixed(p) {
				// it is always there
			} else if w.isBookmark(p) {
				l = append(l, ui.MenuItem{Label: "Remove from the side panel", Do: func() { w.bookmark(p, false) }})
			} else {
				l = append(l, ui.MenuItem{Label: "Add to the side panel", Do: func() { w.bookmark(p, true) }})
			}
		}
	}
	if len(sel) > 0 {
		l = append(l, ui.MenuItem{Label: "Copy the path", Do: func() { w.copyText(strings.Join(paths, "\n")) }},
			ui.MenuItem{Label: "Properties", Key: "Alt+Enter", Do: w.properties})
		line()
		l = append(l, ui.MenuItem{Label: "Put in the trash", Key: "Del", Danger: true, Do: func() { w.trash(paths) }})
	} else {
		hidden := "Show hidden files"
		if w.hidden {
			hidden = "Hide hidden files"
		}
		l = append(l, ui.MenuItem{Label: "New folder…", Key: "Ctrl+Shift+N", Do: w.newFolder},
			ui.MenuItem{Label: "New file…", Do: w.newFile},
			ui.MenuItem{Label: "Open a terminal here", Key: "F4", Do: w.terminal}, ui.MenuItem{},
			ui.MenuItem{Label: hidden, Key: "Ctrl+H", Do: w.toggleHidden},
			ui.MenuItem{Label: "Select everything", Key: "Ctrl+A", Do: w.selectAll})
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
		if err := apps.Start("", p, "files", path); err != nil { // the program is all of Aura
			log.Print("files: ", err)
		}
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
