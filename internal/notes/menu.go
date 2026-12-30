package notes

import (
	"image"

	"github.com/unra73d/x11-aura-go/internal/ui"
)

func (w *window) openMenu(at image.Point, items ...ui.MenuItem) {
	w.menu = ui.NewMenu(at, items, func() { w.menu = nil })
	w.bar, w.dirty = nil, true
}

// mainMenu opens under the button at the end of the tabs.
func (w *window) mainMenu() {
	t := w.tab()
	save := "Save"
	if t.Path == "" {
		save = "Save…" // it will ask where
	}
	wrap := ui.MarkOff
	if !w.NoWrap {
		wrap = ui.MarkOn
	}
	l := []ui.MenuItem{
		{Label: "Open…", Key: "Ctrl+O", Do: w.openFile},
		{Label: save, Key: "Ctrl+S", Off: t.empty() || !t.own(), Do: w.save},
		{Label: "Save as…", Key: "Ctrl+Shift+S", Off: t.empty(), Do: w.saveAs},
		{Label: "Read the file again", Key: "Ctrl+R", Off: t.Path == "" || !t.Changed, Do: w.readAgain},
		{Label: "Reopen closed tab", Key: "Ctrl+Shift+T", Off: len(w.Closed) == 0, Do: w.openClosed},
		{},
		{Label: "Undo", Key: "Ctrl+Z", Off: len(t.undos) == 0, Do: w.undoIt},
		{Label: "Redo", Key: "Ctrl+Y", Off: len(t.redos) == 0, Do: w.redoIt},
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
		ui.MenuItem{},
		ui.MenuItem{Label: "Find…", Key: "Ctrl+F", Do: w.findText},
		ui.MenuItem{Label: "Replace…", Key: "Ctrl+H", Do: w.replaceText},
		ui.MenuItem{Label: read, Key: "Ctrl+P", Off: w.voice == nil && t.empty(), Do: w.readAloud},
		ui.MenuItem{Label: "Word wrap", Mark: wrap, Do: w.wrap},
		ui.MenuItem{Label: "Larger text", Key: "Ctrl++", Do: func() { w.zoom(1) }},
		ui.MenuItem{Label: "Smaller text", Key: "Ctrl+-", Do: func() { w.zoom(-1) }},
	)...)
}

func (w *window) textItems() []ui.MenuItem {
	none := w.tab().selected() == ""
	return []ui.MenuItem{
		{Label: "Cut", Key: "Ctrl+X", Off: none, Do: func() { w.copy(true, w.when) }},
		{Label: "Copy", Key: "Ctrl+C", Off: none, Do: func() { w.copy(false, w.when) }},
		{Label: "Paste", Key: "Ctrl+V", Do: w.paste},
		{Label: "Select all", Key: "Ctrl+A", Do: w.selectAll},
	}
}

func (w *window) drawMenu(img *image.RGBA) {
	if w.menu != nil {
		w.menu.Draw(w.Paint, img, w.size)
	}
}
