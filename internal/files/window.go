package files

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const (
	winW, winH = 980, 640
	barH       = 50
	sideW      = 190
	headH      = 28
	rowH       = 30
	statusH    = 30
	workH      = 40
	iconPx     = 20
	sizeW      = 90
	timeW      = 140
)

type window struct {
	*ui.Paint
	x     *ui.X
	win   xproto.Window
	gc    xproto.Gcontext
	size  image.Point
	posts chan func()
	beat  *time.Timer // moves the progress along
	dirty bool

	closed bool

	dir        string
	all, shown []*entry
	loading    bool
	err        error
	order      order
	hidden     bool
	oneClick   bool
	opened     xproto.Timestamp // when one click has opened something
	find       ui.Field         // what is typed to filter
	other      ui.Field         // the same keys in the other keyboard layout
	sel        map[string]bool
	cursor     int
	anchor     int
	scroll     int
	choose     []string // names to select when they appear
	back, next []spotInTime
	stopRead   chan struct{}
	stopWatch  func()

	clip *ui.Clipboard
	cut  map[string]bool
	drag *ui.Drag
	over string // the folder that a drop would go to
	tip  *tip

	press     *press
	lastClick xproto.Timestamp
	lastRow   int
	band      image.Rectangle

	places []place
	disks  *disks

	menu      *ui.Menu
	dialogs   []*dialog
	preview   *preview
	pathField *ui.Field
	works     []*work
	pick      *chooser // or nil, if this is the file manager
	undo      *undo
	said      string
	saidUntil time.Time
	icons     map[string]*image.RGBA

	freePath, freeTextOf string
	freeWhen             time.Time
}

type spotInTime struct {
	dir    string
	scroll int
	name   string
}

// press is a button that is down on the list.
type press struct {
	at     image.Point
	row    int // or -1
	onName bool
	keep   bool // the click was on something selected, so the selection changes only on release
	band   bool
	was    map[string]bool
}

func newWindow(x *ui.X, cfg *Config, pick *chooser, parent xproto.Window) *window {
	w := &window{x: x, size: image.Pt(winW, winH), posts: make(chan func(), 64), beat: time.NewTimer(time.Hour),
		sel: map[string]bool{}, order: cfg.Order, hidden: cfg.Hidden, oneClick: cfg.OneClick, stopWatch: func() {}, icons: map[string]*image.RGBA{}, lastRow: -1}
	w.beat.Stop()
	if w.pick = pick; pick != nil {
		w.oneClick = false
		w.size = image.Pt(820, 540)
	}
	w.setTheme(cfg.Theme)
	w.win, w.gc = x.Window("aura-files", false, xproto.EventMaskExposure|xproto.EventMaskButtonPress|xproto.EventMaskButtonRelease|
		xproto.EventMaskPointerMotion|xproto.EventMaskLeaveWindow|xproto.EventMaskKeyPress|xproto.EventMaskStructureNotify|xproto.EventMaskPropertyChange)
	x.SetType(w.win, "NORMAL")
	x.Solid(w.win, w.Background)
	if parent != 0 {
		x.SetType(w.win, "DIALOG")
		x.Set32(w.win, "WM_TRANSIENT_FOR", xproto.AtomWindow, uint32(parent))
	}
	x.SetIcon(w.win, ui.LoadIcon(apps.FindIcon("aura-files", "", 48), 48))
	x.Set32(w.win, "WM_PROTOCOLS", xproto.AtomAtom, uint32(x.Atom("WM_DELETE_WINDOW")))
	s := x.PointerScreen()
	w.size = image.Pt(min(w.size.X, s.Dx()-40), min(w.size.Y, s.Dy()-60))
	x.Move(w.win, image.Rectangle{Max: w.size})
	hints := make([]uint32, 18)
	hints[0] = 1<<3 | 1<<4
	hints[3], hints[4], hints[5], hints[6] = uint32(w.size.X), uint32(w.size.Y), 520, 320
	x.Set32(w.win, "WM_NORMAL_HINTS", xproto.AtomWmSizeHints, hints...)
	w.clip = ui.NewClipboard(x, w.win)
	w.clip.Lost = func() { w.cut = nil }
	w.drag = ui.NewDrag(x, w.win)
	w.drag.Over, w.drag.Drop = w.dragOver, w.dropped
	w.drag.Gone = func() { w.over, w.dirty = "", true }
	w.places = w.side()
	go func() { // a slow bus must not hold up the window
		d := openDisks(func() { w.posts <- w.readDisks })
		w.posts <- func() { w.disks = d; w.readDisks() }
	}()
	xproto.MapWindow(x.Conn, w.win)
	return w
}

// side has the places at the left. The trash is no place to choose from.
func (w *window) side() []place {
	l := sidePlaces()
	if w.pick != nil {
		l = slices.DeleteFunc(l, func(p place) bool { return p.path == trashPath })
	}
	return l
}

func (w *window) setTheme(t conf.Theme) {
	t.Background.A = 0xff
	w.Paint = ui.NewPaint(t)
	w.x.Solid(w.win, t.Background)
	w.icons = map[string]*image.RGBA{}
}

func (w *window) shade() color.NRGBA { return color.NRGBA{A: 0x70} }

func (w *window) readDisks() {
	d := w.disks
	go func() {
		list := d.list()
		w.posts <- func() {
			w.places = w.side()
			for _, v := range list {
				p := place{name: v.name, disk: v}
				if len(v.mounts) > 0 {
					p.path = v.mounts[0]
				}
				w.places = append(w.places, p)
			}
		}
	}()
}

func (w *window) note(s string) {
	w.said, w.saidUntil = s, time.Now().Add(6*time.Second)
	w.pulse()
}

// pulse keeps the window moving while something runs or a note is shown.
func (w *window) pulse() {
	w.dirty = true
	switch {
	case len(w.works) > 0:
		w.beat.Reset(200 * time.Millisecond)
	case time.Now().Before(w.saidUntil):
		w.beat.Reset(time.Until(w.saidUntil) + 10*time.Millisecond)
	}
}

// --- where we are ---

func short(p string) string { return conf.Tilde(p) }

// visit opens a folder and remembers the old one.
func (w *window) visit(dir string) {
	if dir != trashPath {
		dir = filepath.Clean(dir)
	}
	if w.dir != "" && dir != w.dir {
		w.back, w.next = append(w.back, w.here()), nil
	}
	w.enter(dir, 0)
}

func (w *window) here() spotInTime {
	s := spotInTime{dir: w.dir, scroll: w.scroll}
	if w.cursor < len(w.shown) {
		s.name = w.shown[w.cursor].name
	}
	return s
}

func (w *window) goBack() {
	if n := len(w.back); n > 0 {
		s := w.back[n-1]
		w.next = append(w.next, w.here())
		w.back = w.back[:n-1]
		w.choose = []string{s.name}
		w.enter(s.dir, s.scroll)
	}
}

func (w *window) goNext() {
	if n := len(w.next); n > 0 {
		s := w.next[n-1]
		w.back = append(w.back, w.here())
		w.next = w.next[:n-1]
		w.choose = []string{s.name}
		w.enter(s.dir, s.scroll)
	}
}

func (w *window) goUp() {
	if w.dir != trashPath && w.dir != "/" {
		w.choose = []string{filepath.Base(w.dir)}
		w.visit(filepath.Dir(w.dir))
	}
}

func (w *window) enter(dir string, scroll int) {
	w.dir, w.scroll, w.cursor, w.anchor = dir, scroll, 0, 0
	w.all, w.shown, w.sel = nil, nil, map[string]bool{}
	w.find, w.other, w.pathField, w.preview, w.menu = ui.Field{}, ui.Field{}, nil, nil, nil
	w.stopWatch()
	w.stopWatch = func() {}
	if dir != trashPath {
		w.stopWatch = watch(dir, func() {
			w.posts <- func() {
				if w.dir == dir {
					w.reload()
				}
			}
		})
	}
	title := filepath.Base(dir)
	if dir == trashPath {
		title = "Trash"
	}
	switch {
	case w.pick != nil && w.pick.save:
		title = "Save as"
	case w.pick != nil:
		title = "Open"
	}
	w.x.SetStr(w.win, "_NET_WM_NAME", "UTF8_STRING", title)
	w.reload()
}

// reload reads the folder again. The window stays usable meanwhile.
func (w *window) reload() {
	if w.stopRead != nil {
		close(w.stopRead)
	}
	stop := make(chan struct{})
	w.stopRead, w.loading, w.dirty = stop, true, true
	dir, o := w.dir, w.order
	show := func(list []*entry, done bool, err error) {
		w.posts <- func() {
			if w.stopRead != stop {
				return // this is about another folder
			}
			if !done && len(w.all) > 0 {
				return // a reload shows only the whole list
			}
			w.all, w.loading, w.err = list, !done, err
			w.apply(done)
			if errors.Is(err, fs.ErrNotExist) && dir != "/" {
				w.note(short(dir) + " is gone")
				w.enter(filepath.Dir(dir), 0)
			}
		}
	}
	go func() {
		if dir == trashPath {
			show(readTrash(o), true, nil)
		} else {
			readFolder(dir, o, stop, show)
		}
	}()
}

// apply filters the list and keeps the cursor and the selection where they were.
func (w *window) apply(done bool) {
	at := ""
	if w.cursor < len(w.shown) {
		at = w.shown[w.cursor].path
	}
	q, r := strings.ToLower(w.find.String()), strings.ToLower(w.other.String())
	w.shown = make([]*entry, 0, len(w.all))
	have := map[string]bool{}
	for _, e := range w.all {
		if e.hidden() && !w.hidden && w.dir != trashPath && !strings.HasPrefix(q, ".") {
			continue
		}
		if q != "" {
			low := strings.ToLower(e.name)
			if !strings.Contains(low, q) && !strings.Contains(low, r) {
				continue
			}
		}
		w.shown = append(w.shown, e)
		have[e.path] = true
	}
	for p := range w.sel {
		if !have[p] {
			delete(w.sel, p)
		}
	}
	w.cursor = max(0, min(w.cursor, len(w.shown)-1))
	if i := slices.IndexFunc(w.shown, func(e *entry) bool { return e.path == at }); i >= 0 {
		w.cursor = i
	}
	if len(w.choose) > 0 {
		first := -1
		for i, e := range w.shown {
			if slices.Contains(w.choose, e.name) {
				if first < 0 {
					first = i
					w.sel = map[string]bool{}
				}
				w.sel[e.path] = true
			}
		}
		if first >= 0 {
			w.cursor, w.anchor = first, first
			w.seeCursor()
		}
		if first >= 0 || done {
			w.choose = nil
		}
	}
	w.anchor = max(0, min(w.anchor, len(w.shown)-1))
	w.dirty = true
}

func (w *window) sortBy(by string) {
	o := w.order
	o.down = o.by == by && !o.down
	o.by = by
	w.setOrder(o)
}

func (w *window) setOrder(o order) {
	w.order = o
	list := slices.Clone(w.all)
	w.order.sort(list)
	w.all = list
	w.apply(true)
	w.remember()
}

// remember saves the view for the next window.
func (w *window) remember() {
	f, err := conf.Open(conf.Path("files"))
	if err != nil {
		return
	}
	f.Set("hidden", fmt.Sprint(w.hidden))
	f.Set("sort", w.order.by)
	f.Set("reverse", fmt.Sprint(w.order.down))
	f.Set("folders_first", fmt.Sprint(!w.order.mixed))
	if w.pick == nil { // there it is always two
		f.Set("one_click", fmt.Sprint(w.oneClick))
	}
	if err := f.Save(); err != nil {
		w.note(err.Error())
	}
}

func (w *window) toggleHidden() {
	w.hidden = !w.hidden
	w.apply(true)
	w.remember()
}

// --- the selection ---

func (w *window) selected() (list []*entry) {
	for _, e := range w.shown {
		if w.sel[e.path] {
			list = append(list, e)
		}
	}
	return list
}

func (w *window) selectOnly(i int) {
	w.sel = map[string]bool{}
	if i >= 0 && i < len(w.shown) {
		w.sel[w.shown[i].path] = true
		w.cursor, w.anchor = i, i
	}
	w.dirty = true
}

func (w *window) selectTo(i int) {
	w.sel = map[string]bool{}
	for k := min(i, w.anchor); k <= max(i, w.anchor) && k < len(w.shown); k++ {
		w.sel[w.shown[k].path] = true
	}
	w.cursor, w.dirty = i, true
}

func (w *window) selectAll() {
	for _, e := range w.shown {
		w.sel[e.path] = true
	}
	w.dirty = true
}

func (w *window) listArea() image.Rectangle {
	return image.Rect(sideW, barH+headH, w.size.X, w.size.Y-w.foot()-workH*len(w.works))
}

func (w *window) maxScroll() int { return max(0, len(w.shown)*rowH+8-w.listArea().Dy()) }

func (w *window) seeCursor() {
	h := w.listArea().Dy()
	w.scroll = max(min(w.scroll, w.cursor*rowH), (w.cursor+1)*rowH-h+4)
}

func (w *window) rowAt(p image.Point) int {
	a := w.listArea()
	if !p.In(a) {
		return -1
	}
	if i := (p.Y - a.Min.Y + w.scroll) / rowH; i < len(w.shown) {
		return i
	}
	return -1
}

// whenW is the width of the column with the time. A narrow window has none.
func (w *window) whenW() int {
	if w.size.X < 700 {
		return 0
	}
	return timeW
}

func (w *window) nameWidth() int { return w.size.X - sideW - sizeW - w.whenW() - 90 }

// onName reports whether a point is on the icon or the name, and not on the empty rest of the row.
func (w *window) onName(p image.Point, row int) bool {
	if row < 0 {
		return false
	}
	return p.X < sideW+48+min(w.TextWidth(w.shown[row].name, ui.Body), w.nameWidth())+8
}

func (w *window) open(i int) {
	if i < 0 || i >= len(w.shown) || w.dir == trashPath {
		return
	}
	if e := w.shown[i]; e.dir {
		w.visit(e.path)
	} else if w.pick != nil {
		w.picked([]*entry{e})
	} else {
		w.openFiles([]*entry{e})
	}
}

// --- the clipboard ---

func (w *window) copyFiles(cut bool) {
	sel := w.selected()
	if len(sel) == 0 || w.dir == trashPath {
		return
	}
	paths := pathsOf(sel)
	verb := "copy"
	w.cut = nil
	if cut {
		verb = "cut"
	}
	uris := ui.URIList(paths)
	gnome := verb + "\n" + strings.TrimRight(strings.ReplaceAll(string(uris), "\r\n", "\n"), "\n")
	w.clip.Own(map[string][]byte{"x-special/gnome-copied-files": []byte(gnome), "text/uri-list": uris,
		"UTF8_STRING": []byte(strings.Join(paths, "\n"))}, 0)
	if cut {
		w.cut = map[string]bool{}
		for _, p := range paths {
			w.cut[p] = true
		}
	}
	w.note(things(len(sel)) + map[bool]string{true: " to move", false: " to copy"}[cut] + ". Ctrl+V puts them into a folder")
}

func (w *window) copyText(s string) { w.clip.Own(map[string][]byte{"UTF8_STRING": []byte(s)}, 0) }

func (w *window) paste() {
	dir := w.dir
	if dir == trashPath {
		return
	}
	w.clip.Read("x-special/gnome-copied-files", func(b []byte) {
		verb, rest, _ := strings.Cut(string(b), "\n")
		if paths := ui.Paths([]byte(rest)); len(paths) > 0 {
			move := verb == "cut"
			w.transfer(paths, dir, move)
			if move { // it can be moved only once
				w.cut = nil
				if w.clip.Owned() {
					w.clip.Own(map[string][]byte{}, 0)
				}
			}
			return
		}
		w.clip.Read("text/uri-list", func(b []byte) {
			if paths := ui.Paths(b); len(paths) > 0 {
				w.transfer(paths, dir, false)
				return
			}
			w.clip.Read("image/png", func(b []byte) {
				if len(b) == 0 {
					w.note("There are no files in the clipboard")
					return
				}
				name := "Picture " + time.Now().Format("2006-01-02 15-04-05") + ".png"
				f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
				if err == nil {
					_, err = f.Write(b)
					err = errors.Join(err, f.Close())
				}
				if err != nil {
					w.showErrors([]error{err})
					return
				}
				w.choose = []string{name}
				w.reload()
			})
		})
	})
}

// --- drag and drop ---

func deviceOf(path string) (uint64, bool) {
	i, err := os.Stat(path)
	if err != nil {
		return 0, false
	}
	s, ok := i.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, false
	}
	return uint64(s.Dev), true
}

func (w *window) dropFolder(at image.Point) string {
	if len(w.dialogs) > 0 {
		return ""
	}
	if at.X < sideW {
		if i := w.placeAt(at); i >= 0 {
			return w.places[i].path
		}
		return ""
	}
	if i := w.rowAt(at); i >= 0 && w.shown[i].dir && !w.sel[w.shown[i].path] && w.dir != trashPath {
		return w.shown[i].path
	}
	if at.In(w.listArea()) {
		return w.dir
	}
	return ""
}

func (w *window) dragOver(at image.Point, offered string) (ok, copied bool) {
	to := w.dropFolder(at)
	if to != w.over {
		w.over, w.dirty = to, true
	}
	return to != "", offered == "copy"
}

func (w *window) dropped(paths []string, at image.Point, offered string) {
	to := w.dropFolder(at)
	w.over, w.dirty = "", true
	if to == "" {
		return
	}
	if to == trashPath {
		w.trash(paths)
		return
	}
	a, ok1 := deviceOf(filepath.Dir(paths[0]))
	b, ok2 := deviceOf(to)
	// Within a disk files are moved, to another one they are copied, like everywhere.
	move := offered == "move" && ok1 && ok2 && a == b
	if move && !slices.ContainsFunc(paths, func(p string) bool { return filepath.Dir(p) != to }) {
		return // they are here already
	}
	w.transfer(paths, to, move)
}

// isFixed reports whether the side panel always has the folder.
func (w *window) isFixed(p string) bool {
	return slices.ContainsFunc(w.places, func(q place) bool { return !q.mark && q.disk == nil && q.path == p })
}

func (w *window) isBookmark(p string) bool {
	return slices.ContainsFunc(w.places, func(q place) bool { return q.mark && q.path == p })
}

func (w *window) bookmark(p string, on bool) {
	if err := setBookmark(p, on); err != nil {
		w.showErrors([]error{err})
	}
	w.readDisks()
}

func (w *window) openPlace(p place) {
	if p.path != "" {
		w.visit(p.path)
		return
	}
	d := w.disks
	go func() {
		path, err := d.mount(p.disk)
		w.posts <- func() {
			if err != nil {
				w.showErrors([]error{err})
				return
			}
			w.visit(path)
		}
	}()
}

func (w *window) ejectPlace(p place) {
	d := w.disks
	if strings.HasPrefix(w.dir, p.path) {
		w.visit(conf.Home()) // we would keep the disk busy ourselves
	}
	w.background("Writing everything to "+p.name, func(context.Context) []error {
		if err := d.eject(p.disk); err != nil {
			return []error{err}
		}
		w.posts <- func() { w.note(p.name + " can be taken out") }
		return nil
	})
}
