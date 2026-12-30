package files

import (
	"errors"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

func (w *window) handle(ev xgb.Event) {
	if w.drag.Handle(ev) {
		w.endTip()
		return
	}
	if e, ok := ev.(xproto.SelectionNotifyEvent); ok && e.Selection == w.x.Atom("CLIPBOARD") && !w.clipReads(e) {
		w.pasted()
		return
	}
	if w.clip.Handle(ev) {
		w.dirty = true
		return
	}
	switch e := ev.(type) {
	case xproto.ExposeEvent:
		w.dirty = true
	case xproto.ConfigureNotifyEvent:
		if s := image.Pt(int(e.Width), int(e.Height)); e.Window == w.win && s != w.size {
			w.size, w.dirty = s, true
		}
	case xproto.ClientMessageEvent:
		if e.Type == w.x.Atom("WM_PROTOCOLS") && e.Data.Data32[0] == uint32(w.x.Atom("WM_DELETE_WINDOW")) {
			w.close()
		}
	case xproto.KeyPressEvent:
		w.dirty = true
		if w.drag.Active() {
			if w.x.Key(e).Sym == ui.KeyEscape {
				w.drag.Cancel()
				w.endTip()
				w.press = nil
			}
			return
		}
		w.key(e)
	case xproto.ButtonPressEvent:
		w.dirty = true
		w.pressed(e)
	case xproto.ButtonReleaseEvent:
		w.dirty = true
		w.release(e)
	case xproto.MotionNotifyEvent:
		w.motion(e)
	case xproto.LeaveNotifyEvent:
		if w.Leave() {
			w.dirty = true
		}
	}
}

// close asks first if something is still running, because it would stop halfway.
func (w *window) close() {
	if len(w.works) == 0 {
		w.closed = true
		return
	}
	w.ask(&dialog{title: "Stop and close?", text: "Files are still being copied or removed. What is done already stays.",
		buttons: []button{{"Go on", false, nil}, {"Stop and close", true, func() {
			for _, k := range w.works {
				k.cancel()
			}
			w.closed = true
		}}}})
}

// clipReads reports whether an answer of the clipboard is for our file reading and not for a text field.
func (w *window) clipReads(e xproto.SelectionNotifyEvent) bool {
	return e.Target != w.x.Atom("UTF8_STRING")
}

// pasted puts text into the field that asked for it.
func (w *window) pasted() {
	w.dirty = true
	switch {
	case w.top() != nil && w.top().field != nil:
		w.top().field.Paste(w.x, w.win)
	case w.pathField != nil:
		w.pathField.Paste(w.x, w.win)
	case w.pick != nil && w.pick.save:
		w.pick.name.Paste(w.x, w.win)
	}
}

// --- the pointer ---

func (w *window) covered() bool { return w.menu != nil || w.preview != nil || len(w.dialogs) > 0 }

func (w *window) pressed(e xproto.ButtonPressEvent) {
	p := image.Pt(int(e.EventX), int(e.EventY))
	switch e.Detail {
	case 4, 5:
		step := rowH * 3
		if e.Detail == 4 {
			step = -step
		}
		if w.preview != nil {
			w.preview.top += step / 18
		} else if d := w.top(); d != nil && d.list != nil && w.menu == nil {
			d.list.scroll(step / rowH)
		} else if !w.covered() {
			w.scroll = max(0, min(w.scroll+step, w.maxScroll()))
		}
		return
	case 8:
		w.goBack()
		return
	case 9:
		w.goNext()
		return
	}
	if w.covered() {
		if e.Detail == 1 || w.menu != nil {
			w.Click(e.EventX, e.EventY)
		}
		return
	}
	if w.pathField != nil {
		w.pathField = nil
	}
	if e.Detail == 1 && w.Click(e.EventX, e.EventY) {
		return
	}
	if i := w.placeAt(p); i >= 0 && e.Detail == 3 {
		w.placeMenu(p, w.places[i])
		return
	}
	if !p.In(w.listArea()) {
		return
	}
	defer w.follow()
	row := w.rowAt(p)
	ctrl, shift := e.State&xproto.ModMaskControl != 0, e.State&xproto.ModMaskShift != 0
	onName := w.onName(p, row)
	switch e.Detail {
	case 1:
		double := row >= 0 && row == w.lastRow && e.Time-w.lastClick < ui.DoubleClick
		w.lastRow, w.lastClick = row, e.Time
		if double && !ctrl && !shift && !w.oneClick {
			w.lastRow = -1
			w.press = nil
			w.open(row)
			return
		}
		w.press = &press{at: p, row: row, onName: onName, was: map[string]bool{}}
		if ctrl || shift {
			for k := range w.sel {
				w.press.was[k] = true
			}
		}
		switch {
		case row < 0:
			if !ctrl && !shift {
				w.sel = map[string]bool{}
			}
		case shift:
			w.selectTo(row)
		case ctrl:
			path := w.shown[row].path
			if w.sel[path] {
				delete(w.sel, path)
			} else {
				w.sel[path] = true
			}
			w.cursor, w.anchor = row, row
		case w.sel[w.shown[row].path]:
			w.press.keep = true // it may be the start of a drag of all of them
			w.cursor = row
		default:
			w.selectOnly(row)
		}
	case 2:
		if row >= 0 && w.shown[row].dir && w.dir != trashPath {
			openWindow(w.shown[row].path)
		}
	case 3:
		if row >= 0 && !w.sel[w.shown[row].path] {
			w.selectOnly(row)
		} else if row < 0 {
			w.sel = map[string]bool{}
		}
		w.fileMenu(p)
	}
}

func (w *window) placeMenu(at image.Point, p place) {
	l := []ui.MenuItem{{Label: "Open", Do: func() { w.openPlace(p) }}}
	if p.path != "" {
		l = append(l, ui.MenuItem{Label: "Open in a new window", Do: func() { openWindow(p.path) }})
	}
	if p.mark {
		l = append(l, ui.MenuItem{Label: "Remove from the side panel", Do: func() { w.bookmark(p.path, false) }})
	}
	if p.disk != nil && p.path != "" {
		l = append(l, ui.MenuItem{Label: "Take out", Do: func() { w.ejectPlace(p) }})
	}
	if p.path == trashPath {
		l = append(l, ui.MenuItem{}, ui.MenuItem{Label: "Empty the trash", Danger: true, Do: w.emptyTrash})
	}
	w.openMenu(at, l)
}

func (w *window) motion(e xproto.MotionNotifyEvent) {
	p := image.Pt(int(e.EventX), int(e.EventY))
	if w.drag.Active() {
		at := image.Pt(int(e.RootX), int(e.RootY))
		w.tip.move(at)
		w.drag.Motion(at, e.State, e.Time)
		return
	}
	if k := w.press; k != nil && e.State&xproto.ButtonMask1 != 0 {
		d := p.Sub(k.at)
		if !k.band && d.X*d.X+d.Y*d.Y < 64 {
			return
		}
		if k.row >= 0 && k.onName && !k.band {
			if w.dir != trashPath {
				w.startDrag(e)
			}
			return
		}
		k.band = true
		w.stretchBand(p)
		return
	}
	if w.Point(e.EventX, e.EventY) {
		w.dirty = true
	}
}

func (w *window) startDrag(e xproto.MotionNotifyEvent) {
	sel := w.selected()
	w.press = nil
	w.lastRow = -1
	if len(sel) == 0 || !w.drag.Start(pathsOf(sel), e.Time) {
		return
	}
	label := printable(sel[0].name)
	if len(sel) > 1 {
		label = things(len(sel))
	}
	w.tip = newTip(w, label)
	w.tip.move(image.Pt(int(e.RootX), int(e.RootY)))
}

// stretchBand selects the rows that the rectangle touches.
func (w *window) stretchBand(p image.Point) {
	k, a := w.press, w.listArea()
	if p.Y > a.Max.Y {
		w.scroll = min(w.scroll+rowH/2, w.maxScroll())
	} else if p.Y < a.Min.Y {
		w.scroll = max(w.scroll-rowH/2, 0)
	}
	w.band = image.Rectangle{Min: k.at, Max: p}.Canon()
	w.sel = map[string]bool{}
	for s := range k.was {
		w.sel[s] = true
	}
	lo, hi := (w.band.Min.Y-a.Min.Y+w.scroll)/rowH, (w.band.Max.Y-a.Min.Y+w.scroll)/rowH
	for i := max(0, lo); i <= hi && i < len(w.shown); i++ {
		w.sel[w.shown[i].path] = true
	}
	w.dirty = true
}

func (w *window) release(e xproto.ButtonReleaseEvent) {
	if e.Detail != 1 {
		return
	}
	if w.drag.Active() {
		w.drag.Release(e.Time)
		w.endTip()
		return
	}
	k := w.press
	w.press, w.band = nil, image.Rectangle{}
	if k != nil && k.keep && !k.band && k.row < len(w.shown) {
		w.selectOnly(k.row)
	}
	// Somebody who clicks twice by habit must not open a second thing.
	plain := e.State&(xproto.ModMaskControl|xproto.ModMaskShift) == 0
	if w.oneClick && plain && k != nil && k.onName && !k.band && e.Time-w.opened > ui.DoubleClick {
		w.opened = e.Time
		w.open(k.row)
	}
}

// tip is the small label that follows the pointer during a drag.
type tip struct {
	x   *ui.X
	win xproto.Window
	gc  xproto.Gcontext
	img *image.RGBA
}

func newTip(w *window, label string) *tip {
	label = w.ClipText(label, ui.Body, 260)
	width, height := w.TextWidth(label, ui.Body)+2*ui.TipPad, w.LabelLineHeight(ui.Body)+2*ui.TipPad
	t := &tip{x: w.x, img: image.NewRGBA(image.Rect(0, 0, width, height))}
	t.win, t.gc = w.x.Window("aura-files", true, 0)
	w.x.SetType(t.win, "DND")
	bg := w.Background
	bg.A = max(bg.A, 0xe6)
	w.Card(t.img, t.img.Rect, ui.CardStyle{Fill: bg, Border: true})
	w.LabelIn(t.img, t.img.Rect, label, ui.Body, ui.Center, ui.Fade(w.Text, 0xff))
	return t
}

func (t *tip) move(p image.Point) {
	// Beside the pointer: the window below it must be the target.
	at := p.Add(image.Pt(14, 16))
	t.x.Move(t.win, image.Rectangle{Min: at, Max: at.Add(t.img.Rect.Size())})
	t.x.Raise(t.win)
	t.x.Put(t.win, t.gc, t.img)
}

func (w *window) endTip() {
	if w.tip != nil && !w.drag.Active() {
		xproto.DestroyWindow(w.x.Conn, w.tip.win)
		w.tip, w.over, w.dirty = nil, "", true
	}
}

// --- the keyboard ---

// The keys of shortcuts are the same in every layout.
const (
	codeA, codeC, codeH, codeL        = 38, 54, 43, 46
	codeN, codeQ, codeV, codeW, codeX = 57, 24, 55, 25, 53
	codeZ                             = 52
	keyF2, keyF4, keyF5               = 0xffbf, 0xffc1, 0xffc2
	keyMenu                           = 0xff67
)

func (w *window) key(e xproto.KeyPressEvent) {
	k := w.x.Key(e)
	alt := e.State&xproto.ModMask1 != 0
	if ui.IsModifier(k.Sym) {
		return // Shift and the like
	}
	switch {
	case w.top() != nil:
		w.dialogKey(k, e.Time)
		return
	case w.menu != nil:
		w.menuKey(k)
		return
	case w.preview != nil:
		w.previewKey(k)
		return
	case w.pathField != nil:
		w.pathKey(k, e.Time)
		return
	}
	if w.pick != nil && !alt && w.chooseKey(k, e.Time) {
		return
	}
	n := len(w.shown)
	page := max(1, w.listArea().Dy()/rowH-1)
	switch {
	case alt && k.Sym == ui.KeyLeft:
		w.goBack()
	case alt && k.Sym == ui.KeyRight:
		w.goNext()
	case alt && k.Sym == ui.KeyUp:
		w.goUp()
	case alt && k.Sym == ui.KeyReturn:
		w.properties()
	case k.Ctrl:
		w.shortcut(k)
	case k.Sym == ui.KeyDown:
		w.step(1, k.Shift)
	case k.Sym == ui.KeyUp:
		w.step(-1, k.Shift)
	case k.Sym == ui.KeyPageDown:
		w.step(page, k.Shift)
	case k.Sym == ui.KeyPageUp:
		w.step(-page, k.Shift)
	case k.Sym == ui.KeyHome:
		w.step(-n, k.Shift)
	case k.Sym == ui.KeyEnd:
		w.step(n, k.Shift)
	case k.Sym == ui.KeyReturn:
		if sel := w.selected(); len(sel) > 1 && !hasFolder(sel) && w.dir != trashPath {
			w.openFiles(sel)
		} else {
			w.open(w.cursor)
		}
	case k.Sym == ui.KeyEscape:
		if len(w.find.Text) > 0 {
			w.find, w.other = ui.Field{}, ui.Field{}
			w.apply(true)
			w.seeCursor()
		} else {
			w.sel = map[string]bool{}
		}
	case k.Sym == ui.KeyDelete:
		w.deleteKey(k.Shift)
	case k.Sym == keyF2:
		w.rename()
	case k.Sym == keyF4:
		if w.dir != trashPath {
			w.terminal()
		}
	case k.Sym == keyF5:
		w.readDisks()
		w.reload()
	case k.Sym == keyMenu:
		a := w.listArea()
		w.fileMenu(image.Pt(a.Min.X+60, a.Min.Y+w.cursor*rowH-w.scroll+rowH))
	case k.Sym == ui.KeyBackspace && len(w.find.Text) == 0:
		w.goUp()
	case k.Text == ' ' && len(w.find.Text) == 0:
		if w.cursor < n {
			w.openPreview(w.shown[w.cursor])
		}
	default: // typing finds
		before := w.find.String()
		if !w.find.Press(w.x, w.win, k, e.Time) {
			return
		}
		k.Text = k.Other
		w.other.Press(w.x, w.win, k, e.Time)
		if w.find.String() != before {
			w.apply(true)
			w.scroll = 0
			w.selectOnly(min(0, len(w.shown)-1))
		}
	}
}

func (w *window) shortcut(k ui.Key) {
	switch k.Code {
	case codeA:
		w.selectAll()
	case codeC:
		w.copyFiles(false)
	case codeX:
		w.copyFiles(true)
	case codeV:
		w.paste()
	case codeZ:
		w.runUndo()
	case codeH:
		w.toggleHidden()
	case codeL:
		w.editPath()
	case codeN:
		if k.Shift {
			w.newFolder()
		} else {
			openWindow(w.dir)
		}
	case codeQ, codeW:
		w.close()
	case 65: // Ctrl+Space
		if w.cursor < len(w.shown) {
			p := w.shown[w.cursor].path
			if w.sel[p] {
				delete(w.sel, p)
			} else {
				w.sel[p] = true
			}
		}
	}
}

func (w *window) deleteKey(forGood bool) {
	sel := w.selected()
	switch {
	case len(sel) == 0:
	case w.dir == trashPath:
		w.deleteFromTrash()
	case forGood:
		w.askDelete(pathsOf(sel), "")
	default:
		w.trash(pathsOf(sel))
	}
}

func (w *window) deleteFromTrash() {
	sel := w.selected()
	if len(sel) == 0 {
		return
	}
	w.ask(&dialog{title: "Delete for good?", text: things(len(sel)) + " cannot be brought back.", buttons: []button{
		{"Cancel", false, nil}, {"Delete", true, func() {
			list := w.trashOf(sel)
			w.deleteTrashed(list)
		}}}})
}

func (w *window) step(by int, extend bool) {
	n := len(w.shown)
	if n == 0 {
		return
	}
	i := max(0, min(n-1, w.cursor+by))
	if len(w.sel) == 0 && !extend && (by == 1 || by == -1) && !w.sel[w.shown[w.cursor].path] {
		i = w.cursor // the first press only shows where we are
	}
	if extend {
		w.selectTo(i)
	} else {
		w.selectOnly(i)
	}
	w.follow()
	w.seeCursor()
}

func (w *window) previewKey(k ui.Key) {
	step := 0
	switch {
	case k.Sym == ui.KeyEscape, k.Text == ' ':
		w.preview = nil
	case k.Sym == ui.KeyReturn:
		w.preview = nil
		w.open(w.cursor)
	case k.Sym == ui.KeyDown, k.Sym == ui.KeyRight:
		step = 1
	case k.Sym == ui.KeyUp, k.Sym == ui.KeyLeft:
		step = -1
	case k.Sym == ui.KeyPageDown:
		w.preview.top += 20
	case k.Sym == ui.KeyPageUp:
		w.preview.top -= 20
	}
	if i := w.cursor + step; step != 0 && i >= 0 && i < len(w.shown) {
		w.selectOnly(i)
		w.seeCursor()
		w.openPreview(w.shown[i])
	}
}

func (w *window) pathKey(k ui.Key, t xproto.Timestamp) {
	f := w.pathField
	switch k.Sym {
	case ui.KeyEscape:
		w.pathField = nil
	case ui.KeyTab:
		if s := complete(f.String(), w.dir); s != "" {
			*f = ui.NewField(s)
		}
	case ui.KeyReturn:
		p := conf.Expand(strings.TrimSpace(f.String()))
		if p == "~" {
			p = conf.Home()
		}
		if !filepath.IsAbs(p) {
			p = filepath.Join(w.dir, p)
		}
		i, err := os.Stat(p)
		if err != nil {
			if pe := (*os.PathError)(nil); errors.As(err, &pe) {
				err = pe.Err
			}
			w.note(short(p) + ": " + err.Error())
			return
		}
		w.pathField = nil
		if !i.IsDir() {
			w.choose = []string{filepath.Base(p)}
			p = filepath.Dir(p)
		}
		w.visit(p)
	default:
		f.Press(w.x, w.win, k, t)
	}
}

// complete adds to a path what is certain, like a shell.
func complete(s, dir string) string {
	p := conf.Expand(s)
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	folder, part := filepath.Split(p)
	if strings.HasSuffix(s, "/") {
		folder, part = p, ""
	}
	l, err := os.ReadDir(folder)
	if err != nil {
		return ""
	}
	var found []string
	for _, e := range l {
		if strings.HasPrefix(e.Name(), part) && (part != "" || !strings.HasPrefix(e.Name(), ".")) {
			n := e.Name()
			if i, err := os.Stat(filepath.Join(folder, n)); err == nil && i.IsDir() {
				n += "/"
			}
			found = append(found, n)
		}
	}
	if len(found) == 0 {
		return ""
	}
	slices.Sort(found)
	a, b := []rune(found[0]), []rune(found[len(found)-1])
	n := 0
	for n < len(a) && n < len(b) && a[n] == b[n] {
		n++
	}
	return filepath.Join(folder, "x")[:len(filepath.Join(folder, "x"))-1] + string(a[:n])
}
