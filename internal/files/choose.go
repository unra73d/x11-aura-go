package files

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/fileops"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"golang.org/x/sys/unix"
)

const chooseH = 52

// chooser is there when another program asks for a file: to open some, or to save one.
type chooser struct {
	save   bool
	name   ui.Field // for saving
	fresh  bool     // the first letter replaces the name that was offered, but not its ending
	inList bool     // the last keys or clicks were for the list, so Enter opens a folder
	result []string
}

func newChooser(save bool, name string) *chooser {
	c := &chooser{save: save}
	if save {
		c.name = ui.NewField(name)
		c.name.At -= len([]rune(filepath.Ext(name)))
		c.fresh = c.name.At > 0
	}
	return c
}

// foot is the height of what is below the list.
func (w *window) foot() int {
	if w.pick != nil {
		return statusH + chooseH
	}
	return statusH
}

// picked is for what was opened with a double click or Enter.
func (w *window) picked(files []*entry) {
	if w.pick.save {
		w.pick.name = ui.NewField(files[0].name)
	}
	w.finish()
}

// finish ends with the chosen files, if that is possible.
func (w *window) finish() {
	c := w.pick
	if !c.save {
		sel := w.selected()
		switch {
		case len(sel) == 1 && sel[0].dir:
			w.visit(sel[0].path)
		case len(sel) == 0:
			w.note("Choose a file first")
		case hasFolder(sel):
			w.note("Choose only files, or one folder")
		default:
			c.result, w.closed = pathsOf(sel), true
		}
		return
	}
	if sel := w.selected(); c.inList && len(sel) == 1 && sel[0].dir {
		c.inList = false
		w.visit(sel[0].path)
		return
	}
	name := strings.TrimSpace(c.name.String())
	path := filepath.Join(w.dir, name)
	if strings.Contains(name, "/") || name == "~" { // a whole path
		if path = conf.Expand(name); name == "~" {
			path = conf.Home()
		} else if !filepath.IsAbs(path) {
			path = filepath.Join(w.dir, path)
		}
		if i, err := os.Stat(path); strings.HasSuffix(name, "/") && (err != nil || !i.IsDir()) {
			w.note("There is no folder " + name)
			return
		}
		name = filepath.Base(path)
	}
	if err := fileops.GoodName(name); err != nil {
		w.note("Type a name: " + err.Error())
		return
	}
	switch i, err := os.Stat(path); {
	case err == nil && i.IsDir():
		c.name = ui.Field{}
		w.visit(path)
	case err == nil && !i.Mode().IsRegular():
		w.note(name + " is not a file")
	case err == nil:
		w.ask(&dialog{title: "Replace “" + printable(name) + "”?", text: "This file exists. What is in it now will be lost.",
			buttons: []button{{"Cancel", false, nil}, {"Replace", true, func() { w.give(path) }}}})
	default:
		w.give(path)
	}
}

func (w *window) give(path string) {
	check := path
	if _, err := os.Stat(path); err != nil {
		check = filepath.Dir(path)
	}
	if err := unix.Access(check, unix.W_OK); err != nil {
		w.note(short(check) + ": " + err.Error())
		return
	}
	w.pick.result, w.closed = []string{path}, true
}

// follow puts the name of a chosen file into the field.
func (w *window) follow() {
	c := w.pick
	if c == nil {
		return
	}
	c.inList = true
	if sel := w.selected(); c.save && len(sel) == 1 && !sel[0].dir {
		c.name, c.fresh = ui.NewField(sel[0].name), false
	}
}

// chooseKey takes the keys that mean something else than in the file manager. It reports whether that was one.
func (w *window) chooseKey(k ui.Key, t xproto.Timestamp) bool {
	c := w.pick
	switch {
	case k.Sym == ui.KeyEscape && len(w.find.Text) == 0:
		w.closed = true
		return true
	case k.Sym == ui.KeyReturn:
		w.finish()
		return true
	case !c.save:
		return false
	case k.Ctrl && (k.Code == codeH || k.Code == codeL || k.Code == codeQ || k.Code == codeW || k.Code == codeN && k.Shift):
		return false
	case k.Sym == ui.KeyUp, k.Sym == ui.KeyDown, k.Sym == ui.KeyPageUp, k.Sym == ui.KeyPageDown, k.Sym == keyF2, k.Sym == keyF5:
		return false
	}
	c.inList = false
	if c.fresh && (k.Text != 0 && !k.Ctrl || k.Sym == ui.KeyBackspace || k.Sym == ui.KeyDelete) {
		c.name = ui.Field{Text: append([]rune{}, c.name.Text[c.name.At:]...)}
		if k.Text == 0 || k.Sym == ui.KeyBackspace || k.Sym == ui.KeyDelete {
			c.fresh = false
			return true
		}
	}
	if k.Ctrl && k.Code == codeV {
		w.freshPaste()
	} else {
		c.fresh = false
	}
	c.name.Press(w.x, w.win, k, t)
	return true
}

// freshPaste removes the offered name, as what comes from the clipboard takes its place.
func (w *window) freshPaste() {
	if c := w.pick; c.fresh {
		c.name = ui.Field{Text: append([]rune{}, c.name.Text[c.name.At:]...)}
		c.fresh = false
	}
}

func (w *window) drawChooser(img *image.RGBA) {
	c := w.pick
	if c == nil {
		return
	}
	r := image.Rect(sideW, w.size.Y-chooseH, w.size.X, w.size.Y)
	ui.RoundRect(img, r, 0, ui.Fade(w.Highlight, w.Highlight.A/3))
	mid, x := (r.Min.Y+r.Max.Y)/2, r.Max.X-14
	put := func(label string, strong bool, do func()) {
		wide := max(84, w.Bold.Width(label, 15)+28)
		b := image.Rect(x-wide, mid-16, x, mid+16)
		if strong {
			ui.RoundRect(img, b.Inset(-1), 7, w.Accent)
			ui.RoundRect(img, b, 6, w.Background)
		}
		w.Button(img, b, label, do)
		x -= wide + 8
	}
	label := "Open"
	if c.save {
		label = "Save"
	}
	put(label, true, func() { c.inList = false; w.finish() })
	put("Cancel", false, func() { w.closed = true })
	if !c.save {
		s := "Choose a file"
		if sel := w.selected(); len(sel) == 1 {
			s = printable(sel[0].name)
		} else if len(sel) > 1 {
			s = fmt.Sprintf("%d files", len(sel))
		}
		w.Thin.Left(img, w.Thin.Clip(s, 14, x-r.Min.X-24), r.Min.X+16, mid, 14, ui.Fade(w.Text, 0xc0))
		return
	}
	put("New folder", false, w.newFolder)
	w.Thin.Left(img, "Name", r.Min.X+16, mid, 14, ui.Fade(w.Text, 0x90))
	box := image.Rect(r.Min.X+24+w.Thin.Width("Name", 14), mid-16, x-4, mid+16)
	ui.RoundRect(img, box, 6, w.Highlight)
	w.Spot(box, func() { c.inList, c.fresh = false, false })
	in := image.Rect(box.Min.X+10, box.Min.Y, box.Max.X-10, box.Max.Y)
	if c.fresh {
		wide := min(w.Thin.Width(string(c.name.Text[:c.name.At]), 14), in.Dx())
		ui.RoundRect(img, image.Rect(in.Min.X-2, mid-10, in.Min.X+wide+1, mid+10), 2, ui.Fade(w.Accent, 0x50))
	}
	c.name.Draw(img, w.Thin, in, 14, w.Text, w.Accent)
}
