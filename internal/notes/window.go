package notes

import (
	"bytes"
	"fmt"
	"image"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const (
	headH = 40
	footH = 30
	pad   = 18

	soon   = 700 * time.Millisecond // a pause in typing, and then everything is on the disk
	latest = 4 * time.Second        // without a pause
)

// bar is the line at the bottom that asks for something.
type bar struct {
	label string
	field ui.Field
	enter func(back bool)
	typed func() // may be nil

	with   *ui.Field // what to put instead, if this is for replacing
	second bool      // the keys go there
}

func (b *bar) active() *ui.Field {
	if b.second {
		return b.with
	}
	return &b.field
}

type window struct {
	*ui.Paint
	*store
	x     *ui.X
	win   xproto.Window
	gc    xproto.Gcontext
	size  image.Point
	clip  *ui.Clipboard
	saver *time.Timer
	since time.Time // the oldest change that is not on the disk

	closed, dirty bool
	note          string
	bad           bool
	bar           *bar
	menu          *menu
	found         string            // what was looked for
	instead       string            // and what was put there
	tabs          []image.Rectangle // what is seen of each
	moved         int               // how far the tabs are scrolled, in pixels
	shown         *tab              // the active one of the last picture, and how many there were
	count         int

	drag   bool
	clicks int
	last   xproto.ButtonPressEvent
	when   xproto.Timestamp // of the last key or button

	voice  *voice // that reads now, or nil
	reader string // the program for it
	posts  chan func()

	files   []string  // the program that asks for files
	chooser *exec.Cmd // while it asks
	title   string
}

func newWindow(x *ui.X, t conf.Theme, s *store) *window {
	w := &window{x: x, store: s, saver: time.NewTimer(time.Hour), reader: findReader(), posts: make(chan func(), 4)}
	if p, err := os.Executable(); err == nil {
		w.files = []string{p, "files"}
	}
	w.saver.Stop()
	w.setTheme(t)
	icon := ui.LoadIcon(apps.FindIcon("aura-notes", "", 48), 48)
	w.win, w.gc, w.size = x.Normal("aura-notes", "Notes", image.Pt(820, 620), image.Pt(360, 320), icon,
		xproto.EventMaskButtonRelease|xproto.EventMaskFocusChange|xproto.EventMaskPropertyChange)
	w.clip = ui.NewClipboard(x, w.win)
	x.Solid(w.win, w.Background)
	return w
}

func (w *window) setTheme(t conf.Theme) {
	t.Background.A = 0xff
	w.Paint, w.dirty = ui.NewPaint(t), true
	w.x.Solid(w.win, t.Background)
	for _, t := range w.Tabs {
		if t.text != nil {
			t.wide = 0
		}
	}
}

func (w *window) tab() *tab { return w.Tabs[w.Active] }

func (w *window) say(s string, bad bool) { w.note, w.bad, w.dirty = s, bad, true }

func (w *window) fail(err error) {
	if err != nil {
		w.say(strings.ToUpper(err.Error()[:1])+err.Error()[1:], true)
	}
}

// later puts the state on the disk soon.
func (w *window) later() {
	now := time.Now()
	if w.since.IsZero() {
		w.since = now
	}
	w.saver.Reset(max(0, min(soon, w.since.Add(latest).Sub(now))))
	w.dirty = true
}

func (w *window) keep() bool {
	w.saver.Stop()
	w.since = time.Time{}
	if err := w.store.keep(); err != nil {
		w.say("Not kept: "+err.Error(), true)
		w.saver.Reset(5 * time.Second)
		return false
	}
	return true
}

func (w *window) openAll(paths []string) {
	for _, p := range paths {
		if err := w.open(p); err != nil {
			w.fail(err)
		}
	}
	w.later()
}

// edited is after every change of the text.
func (w *window) edited() {
	t := w.tab()
	if t.Path != "" && !t.Changed {
		t.Changed = true
	}
	if !w.bad || t.warned == false {
		w.note = ""
	}
	w.later()
	w.see()
}

// --- what the user can do ---

// save writes the file of the tab. A tab without one asks where to.
func (w *window) save() {
	t := w.tab()
	switch {
	case t.empty():
		w.say("There is nothing to save yet", false)
	case t.Path == "":
		w.saveAs()
	case !t.Changed:
		w.say("Saved already", false)
	case w.keep():
		if err := t.save(); err != nil {
			w.fail(err)
			return
		}
		w.say("Saved to "+tilde(t.Path), false)
		w.later()
	}
}

// saveAs asks for a name. From then on the tab belongs to that file.
func (w *window) saveAs() {
	t := w.tab()
	if t.empty() {
		w.say("There is nothing to save yet", false)
		return
	}
	path := t.Path
	if path == "" {
		path = filepath.Join(w.folder(), fileName(t.name()))
	}
	w.choose([]string{"-save", path}, func(paths []string) {
		if slices.Contains(w.Tabs, t) {
			w.saveTo(t, paths[0])
		}
	})
}

func (w *window) saveTo(t *tab, path string) {
	if !w.keep() {
		return
	}
	was := *t
	t.Path, t.Changed, t.warned = path, true, true // the window has asked already
	if err := t.save(); err != nil {
		t.Path, t.Changed, t.warned = was.Path, was.Changed, was.warned
		w.fail(err)
		return
	}
	// Another tab with this file would fight about it.
	if i := slices.IndexFunc(w.Tabs, func(o *tab) bool { return o != t && o.Path == path }); i >= 0 {
		w.Tabs[i].Path, w.Tabs[i].kept = "", -1 // its text goes to the closed tabs
		if w.store.close(i) == nil {
			w.Active = slices.Index(w.Tabs, t)
		}
	}
	w.Folder = filepath.Dir(path)
	w.say("Saved to "+tilde(path), false)
	w.later()
}

func (w *window) openFile() {
	dir := w.folder()
	if p := w.tab().Path; p != "" {
		dir = filepath.Dir(p)
	}
	w.choose([]string{"-open", dir}, func(paths []string) {
		w.Folder = filepath.Dir(paths[0])
		w.say("", false)
		w.openAll(paths)
	})
}

// folder is where the last file was saved or opened.
func (w *window) folder() string {
	if i, err := os.Stat(w.Folder); err == nil && i.IsDir() {
		return w.Folder
	}
	return conf.UserFolder("DOCUMENTS", "Documents")
}

// fileName makes a name for a file from the beginning of a text.
func fileName(s string) string {
	s = strings.Map(func(r rune) rune {
		if r == '/' || r < ' ' {
			return ' '
		}
		return r
	}, s)
	if r := []rune(s); len(r) > 40 {
		s = string(r[:40])
	}
	if s = strings.Trim(s, " ."); s == "" {
		s = "New"
	}
	return s + ".txt"
}

// choose lets the file manager ask for files. The notepad can be used meanwhile.
func (w *window) choose(args []string, then func(paths []string)) {
	if w.chooser != nil {
		w.say("The other window asks for a file already", false)
		return
	}
	cmd := exec.Command(w.files[0], append(append(slices.Clone(w.files[1:]), "-for", fmt.Sprint(w.win)), args...)...)
	var out, errs bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errs
	if err := cmd.Start(); err != nil {
		w.fail(err)
		return
	}
	w.chooser, w.bar, w.dirty = cmd, nil, true
	go func() {
		err := cmd.Wait()
		w.posts <- func() {
			w.chooser = nil
			if err != nil {
				log.Printf("choosing a file: %v: %s", err, errs.String())
				w.say("The window for choosing a file did not work", true)
				return
			}
			if s := strings.TrimSuffix(out.String(), "\x00"); s != "" { // otherwise it was closed
				then(strings.Split(s, "\x00"))
			}
		}
	}()
}

func (w *window) findText() {
	t := w.tab()
	if s := t.selected(); s != "" && !strings.Contains(s, "\n") {
		w.found = s
	}
	start, _ := t.selection()
	b := &bar{label: "Find", field: ui.NewField(w.found)}
	look := func(from pos, back bool) {
		w.found = b.field.String()
		x, y, ok := t.find(w.found, from, back)
		if ok {
			t.mark, t.at = x, y
			w.say("", false)
			w.see()
		} else if w.found != "" {
			w.say("Not found", true)
		}
	}
	b.enter = func(back bool) {
		x, y := t.selection()
		if back {
			y = x
		}
		look(y, back)
	}
	b.typed = func() { look(start, false) }
	w.bar = b
}

// replaceText is the search with a second field.
func (w *window) replaceText() {
	had := w.bar != nil && w.bar.label == "Find"
	if !had {
		w.findText()
	}
	b := w.bar
	if b.with != nil {
		b.second = !b.second
		return
	}
	f := ui.NewField(w.instead)
	b.with, b.second = &f, had && w.found != ""
	next := b.enter
	b.enter = func(back bool) {
		t := w.tab()
		s := b.field.String()
		if b.second && s != "" && slices.Equal(lower([]rune(t.selected())), lower([]rune(s))) {
			w.instead = b.with.String()
			t.insert(w.instead, false)
			w.edited()
		}
		next(back)
	}
}

func (w *window) replaceAll() {
	b := w.bar
	if b == nil || b.with == nil {
		return
	}
	w.found, w.instead = b.field.String(), b.with.String()
	n := w.tab().replaceAll(w.found, w.instead)
	if n > 0 {
		w.edited()
	}
	w.say(fmt.Sprintf("%d replaced", n), n == 0)
}

func (w *window) closeTab(i int) {
	if i < 0 || i >= len(w.Tabs) {
		return
	}
	had := !w.Tabs[i].empty()
	if err := w.store.close(i); err != nil {
		w.fail(err)
		return
	}
	w.bar = nil
	if had {
		w.say("Closed. Ctrl+Shift+T brings it back", false)
	}
	w.later()
}

func (w *window) pick(i int) {
	n := len(w.Tabs)
	w.Active, w.bar = (i%n+n)%n, nil
	w.say("", false)
	w.later()
}

func (w *window) newTab() {
	w.add(blank())
	w.bar = nil
	w.say("", false)
	w.later()
}

func (w *window) openClosed() {
	if err := w.reopen(); err != nil {
		w.fail(err)
		return
	}
	w.say("", false)
	w.later()
}

func (w *window) undoIt() {
	if w.tab().undo() {
		w.edited()
	}
}

func (w *window) redoIt() {
	if w.tab().redo() {
		w.edited()
	}
}

func (w *window) wrap() {
	w.NoWrap = !w.NoWrap
	for _, t := range w.Tabs {
		t.Left = 0
	}
	w.later()
	w.see()
}

func (w *window) selectAll() {
	t := w.tab()
	t.mark, t.at = pos{}, t.end()
	w.dirty = true
}

// readAgain takes the text of the file. What was here goes to the closed tabs.
func (w *window) readAgain() {
	t := w.tab()
	if t.Path == "" || !w.keep() {
		return
	}
	old := &tab{ID: w.newID(), text: newText(t.String()), kept: -1}
	if err := t.read(); err != nil {
		w.fail(err)
		return
	}
	if s := old.String(); s != t.String() {
		if err := conf.WriteFile(w.file(old), []byte(s)); err == nil {
			w.Closed = append(w.Closed, old)
		}
	}
	t.at = t.inside(t.At)
	t.mark = t.at
	w.say("Read again. Ctrl+Shift+T opens what was here", false)
	w.later()
}

func (w *window) copy(cut bool, t xproto.Timestamp) {
	s := w.tab().selected()
	if s == "" {
		return
	}
	if !w.clip.Own(map[string][]byte{"UTF8_STRING": []byte(s)}, t) {
		w.say("Not copied", true)
		return
	}
	if cut {
		w.tab().insert("", false)
		w.edited()
	}
}

func (w *window) paste() {
	to := w.tab()
	w.clip.Read("UTF8_STRING", func(b []byte) {
		s := clean(b)
		if s == "" {
			return
		}
		if w.bar != nil {
			w.bar.active().Insert(s)
			if w.bar.typed != nil && !w.bar.second {
				w.bar.typed()
			}
			w.dirty = true
			return
		}
		if to == w.tab() {
			to.insert(s, false)
			w.edited()
		}
	})
}

// clean makes a text of what other programs give.
func clean(b []byte) string {
	if !utf8.Valid(b) {
		b = []byte(strings.ToValidUTF8(string(b), "\ufffd"))
	}
	s := strings.ReplaceAll(strings.ReplaceAll(string(b), "\r\n", "\n"), "\r", "\n")
	return strings.ReplaceAll(s, "\x00", "")
}

func tilde(p string) string {
	if r, ok := strings.CutPrefix(p, conf.Home()+"/"); ok {
		return "~/" + r
	}
	return p
}

// --- input ---

func (w *window) handle(ev xgb.Event) {
	if w.clip.Handle(ev) {
		return
	}
	switch e := ev.(type) {
	case xproto.ExposeEvent:
		w.dirty = true
	case xproto.ConfigureNotifyEvent:
		if s := image.Pt(int(e.Width), int(e.Height)); s != w.size {
			w.size, w.dirty = s, true
		}
	case xproto.FocusInEvent:
		if note, changed := w.look(); note != "" || changed {
			w.say(note, note != "")
			w.later()
		}
	case xproto.FocusOutEvent:
		if !w.since.IsZero() {
			w.keep()
		}
	case xproto.ClientMessageEvent:
		if w.x.Asked(e) {
			w.quit()
		}
	case xproto.MotionNotifyEvent:
		p := image.Pt(int(e.EventX), int(e.EventY))
		w.pointer(p)
		if w.drag {
			if p.Y < w.page().Min.Y {
				w.roll(-1)
			} else if p.Y > w.page().Max.Y {
				w.roll(1)
			}
			w.dragTo(w.placeAt(p))
			w.dirty = true
		} else if w.Point(e.EventX, e.EventY) {
			w.dirty = true
		}
	case xproto.LeaveNotifyEvent:
		if w.Leave() {
			w.dirty = true
		}
	case xproto.ButtonPressEvent:
		w.dirty = true
		w.button(e)
		w.pointer(image.Pt(int(e.EventX), int(e.EventY)))
	case xproto.ButtonReleaseEvent:
		if e.Detail == 1 {
			w.drag = false
		}
	case xproto.KeyPressEvent:
		w.dirty = true
		w.key(w.x.Key(e), e.Time)
	}
}

// pointer shows the text cursor where text can be chosen or typed.
func (w *window) pointer(p image.Point) {
	text := p.In(image.Rect(0, headH, w.size.X-10, w.size.Y-footH))
	if w.bar != nil && p.Y >= w.size.Y-footH {
		text = p.X > pad+60 && p.X < w.size.X-130
	}
	w.x.OverText(w.win, w.drag || text && w.menu == nil)
}

func (w *window) quit() {
	if w.keep() {
		w.closed = true
	}
}

func (w *window) button(e xproto.ButtonPressEvent) {
	p := image.Pt(int(e.EventX), int(e.EventY))
	inHead := p.Y < headH
	w.when = e.Time
	if w.menu != nil {
		if e.Detail == 1 {
			w.Click(e.EventX, e.EventY)
		} else {
			w.menu = nil
		}
		return
	}
	switch e.Detail {
	case 4, 5:
		step := map[bool]int{true: -1, false: 1}[e.Detail == 4]
		switch {
		case inHead:
			w.slideTabs(step * tabW / 2)
		case e.State&xproto.ModMaskControl != 0:
			w.zoom(-step)
		case e.State&xproto.ModMaskShift != 0:
			w.slide(60 * step)
		default:
			w.roll(3 * step)
		}
		return
	case 6, 7:
		step := 60 * (2*int(e.Detail) - 13)
		if inHead {
			w.slideTabs(step)
		} else {
			w.slide(step)
		}
		return
	case 2:
		for i, r := range w.tabs {
			if p.In(r) {
				w.closeTab(i)
				return
			}
		}
		return
	case 3:
		if p.In(w.page()) {
			t := w.tab()
			if a, b := t.selection(); a == b {
				t.at = w.placeAt(p)
				t.mark = t.at
			}
			w.openMenu(p, w.textItems()...)
		}
		return
	case 1:
	default:
		return
	}
	if w.Click(e.EventX, e.EventY) || !p.In(w.page()) {
		return
	}
	w.bar = nil
	d := p.Sub(image.Pt(int(w.last.EventX), int(w.last.EventY)))
	if e.Time-w.last.Time < 400 && d.X*d.X+d.Y*d.Y < 25 && w.clicks > 0 {
		w.clicks = w.clicks%3 + 1
	} else {
		w.clicks = 1
	}
	w.last, w.drag = e, true
	t := w.tab()
	at := w.placeAt(p)
	t.keepColumn = -1
	switch {
	case w.clicks == 2:
		t.mark, t.at = t.word(at)
	case w.clicks == 3:
		t.mark, t.at = pos{at.Line, 0}, pos{at.Line, len(t.lines[at.Line])}
	default:
		t.at = at
		if e.State&xproto.ModMaskShift == 0 {
			t.mark = at
		}
	}
}

func (w *window) dragTo(p pos) {
	t := w.tab()
	if w.clicks == 1 { // words and lines stay selected as they are
		t.at = p
	}
}

func (w *window) zoom(by int) {
	w.Zoom = max(-6, min(24, w.Zoom+by))
	if by == 0 {
		w.Zoom = 0
	}
	w.later()
}

const keyF3 = 0xffc0

func (w *window) key(k ui.Key, when xproto.Timestamp) {
	is := func(r rune) bool { return unicode.ToLower(ui.Rune(k.Sym)) == r || unicode.ToLower(k.Other) == r }
	t := w.tab()
	w.when = when
	if w.menu != nil {
		if !k.Ctrl {
			w.menuKey(k)
			return
		}
		w.menu = nil
	}
	if k.Ctrl {
		switch {
		case is('t') && k.Shift:
			w.openClosed()
			return
		case is('t'), is('n'):
			w.newTab()
			return
		case is('w'):
			w.closeTab(w.Active)
			return
		case is('q'):
			w.quit()
			return
		case k.Sym == ui.KeyTab && k.Shift, k.Sym == ui.KeyPageUp:
			w.pick(w.Active - 1)
			return
		case k.Sym == ui.KeyTab, k.Sym == ui.KeyPageDown:
			w.pick(w.Active + 1)
			return
		case k.Sym >= '1' && k.Sym <= '9':
			w.pick(min(int(k.Sym-'1'), len(w.Tabs)-1))
			return
		case is('s') && k.Shift:
			w.saveAs()
			return
		case is('s'):
			w.save()
			return
		case is('o'):
			w.openFile()
			return
		case is('f'):
			w.findText()
			return
		case is('p'):
			w.readAloud()
			return
		case is('h'):
			w.replaceText()
			return
		case is('v'):
			w.paste()
			return
		case is('+'), is('='):
			w.zoom(1)
			return
		case is('-'):
			w.zoom(-1)
			return
		case k.Sym == '0':
			w.zoom(0)
			return
		}
	}
	if k.Sym == keyF3 && w.found != "" {
		if w.bar == nil || w.bar.label != "Find" {
			w.findText()
		}
		w.bar.second = false
		w.bar.enter(k.Shift)
		return
	}
	if w.bar != nil {
		w.barKey(k, when)
		return
	}
	switch {
	case k.Ctrl && is('a'):
		w.selectAll()
	case k.Ctrl && is('c'):
		w.copy(false, when)
	case k.Ctrl && is('x'):
		w.copy(true, when)
	case k.Ctrl && (is('z') && k.Shift || is('y')):
		w.redoIt()
	case k.Ctrl && is('z'):
		w.undoIt()
	case k.Ctrl && is('r'):
		w.readAgain()
	case k.Sym == ui.KeyEscape:
		t.mark = t.at
		w.say("", false)
	case k.Sym == ui.KeyBackspace, k.Sym == ui.KeyDelete:
		a, b := t.selection()
		if a == b {
			switch back := k.Sym == ui.KeyBackspace; {
			case back && k.Ctrl:
				a = t.wordLeft(a)
			case back:
				a = t.left(a)
			case k.Ctrl:
				b = t.wordRight(b)
			default:
				b = t.right(b)
			}
		}
		t.change(a, b, "", false)
		w.edited()
	case k.Sym == ui.KeyReturn:
		a, _ := t.selection()
		l := t.lines[a.Line][:a.Col]
		n := 0
		for n < len(l) && (l[n] == ' ' || l[n] == '\t') {
			n++
		}
		t.insert("\n"+string(l[:n]), true)
		w.edited()
	case k.Sym == ui.KeyTab:
		if a, b := t.selection(); a.Line != b.Line || k.Shift {
			t.indent(k.Shift)
		} else {
			t.insert("\t", true)
		}
		w.edited()
	case w.moveKey(k):
	case k.Text != 0:
		t.insert(string(k.Text), true)
		w.edited()
	}
}

func (w *window) moveKey(k ui.Key) bool {
	t := w.tab()
	to, keep := t.at, false
	a, b := t.selection()
	switch k.Sym {
	case ui.KeyLeft:
		switch {
		case k.Ctrl:
			to = t.wordLeft(to)
		case a != b && !k.Shift:
			to = a
		default:
			to = t.left(to)
		}
	case ui.KeyRight:
		switch {
		case k.Ctrl:
			to = t.wordRight(to)
		case a != b && !k.Shift:
			to = b
		default:
			to = t.right(to)
		}
	case ui.KeyUp:
		to, keep = w.vertical(to, -1), true
	case ui.KeyDown:
		to, keep = w.vertical(to, 1), true
	case ui.KeyPageUp:
		to, keep = w.vertical(to, 1-w.pageRows()), true
	case ui.KeyPageDown:
		to, keep = w.vertical(to, w.pageRows()-1), true
	case ui.KeyHome:
		if to = w.rowEnd(to, false); k.Ctrl {
			to = pos{}
		}
	case ui.KeyEnd:
		if to = w.rowEnd(to, true); k.Ctrl {
			to = t.end()
		}
	default:
		return false
	}
	t.at = to
	if !k.Shift {
		t.mark = to
	}
	if !keep {
		t.keepColumn = -1
	}
	w.see()
	return true
}

func (w *window) barKey(k ui.Key, when xproto.Timestamp) {
	b := w.bar
	switch {
	case k.Sym == ui.KeyEscape:
		w.bar = nil
		w.say("", false)
	case k.Sym == ui.KeyReturn && k.Ctrl:
		w.replaceAll()
	case k.Sym == ui.KeyReturn:
		b.enter(k.Shift)
	case k.Sym == ui.KeyTab && b.with != nil:
		b.second = !b.second
	default:
		was := b.field.String()
		if b.active().Press(w.x, w.win, k, when) && b.typed != nil && b.field.String() != was {
			b.typed()
		}
	}
}

func (w *window) status() string {
	t := w.tab()
	words, in := 0, false
	for _, l := range t.lines {
		for _, r := range l {
			letter := kind(r) == 1
			if letter && !in {
				words++
			}
			in = letter
		}
		in = false
	}
	s := fmt.Sprintf("%d words   ·   %d:%d", words, t.at.Line+1, t.at.Col+1)
	if t.Old {
		s = "Windows-1251   ·   " + s
	}
	return s
}
