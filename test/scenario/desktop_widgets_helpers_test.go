package scenario

// Shared helpers for the desktop-widget scenarios: fixtures, finding widgets by colour and geometry, the desktop
// add-menu, an XDamage watcher, a fake locker, DPMS, a memory holder, a light root background and a plain window.
// They use only the X server and the files of a user, never Aura's own functions or window classes for widgets.

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/damage"
	"github.com/jezek/xgb/dpms"
	"github.com/jezek/xgb/xfixes"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/test/desk"
)

// init runs the memory-holder mode of the test binary as a child process.
func init() {
	if os.Getenv("AURA_MEM_HOLD_MB") != "" {
		memHoldHelper()
		os.Exit(0)
	}
}

// memHoldHelper holds a touched block in memory until it is killed.
func memHoldHelper() {
	mb, err := strconv.Atoi(os.Getenv("AURA_MEM_HOLD_MB"))
	if err != nil || mb <= 0 {
		fmt.Fprintln(os.Stderr, "bad AURA_MEM_HOLD_MB")
		os.Exit(1)
	}
	b := make([]byte, mb<<20)
	for i := 0; i < len(b); i += 4096 {
		b[i] = 1
	}
	if ready := os.Getenv("AURA_MEM_HOLD_READY"); ready != "" {
		tmp := ready + ".tmp"
		if err := os.WriteFile(tmp, []byte("ready\n"), 0o644); err == nil {
			os.Rename(tmp, ready)
		}
	}
	for {
		b[0] = 1
		time.Sleep(time.Hour)
	}
}

// desktopWidgets copies desktop-marked test widget files from test/scenario/widgets into ~/.config/aura/widgets.
// The files themselves carry place = "desktop"; the widgets option of setup_test.go does the same.
func desktopWidgets(names ...string) opt { return widgets(names...) }

// widgetTitle returns the readable title of a test widget fixture from its first comment line.
func widgetTitle(d *desktop, name string) string {
	d.Helper()
	body, err := widgetFiles.ReadFile("widgets/" + name + ".lua")
	d.must(err)
	first, _, _ := strings.Cut(string(body), "\n")
	title := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(first), "--"))
	if title == "" {
		d.Fatalf("widget fixture %s has no title comment", name)
	}
	return title
}

// desktopMenuOldBottom returns the bottom edge of the old entries of the open desktop menu.
func desktopMenuOldBottom(d *desktop) int {
	d.Helper()
	settings := d.text("Settings").wait()
	find := d.text("Find a program").wait()
	return max(settings.Max.Y, find.Max.Y)
}

// desktopMenuRowsAfter returns the clickable rows of the open desktop menu below bottom.
func desktopMenuRowsAfter(d *desktop, bottom int) []image.Rectangle {
	d.Helper()
	var out []image.Rectangle
	for _, r := range desktopMenuRows(d) {
		if r.Min.Y >= bottom {
			out = append(out, r)
		}
	}
	return out
}

// screenRect is the whole screen as an image.Rectangle.
func screenRect(d *desktop) image.Rectangle {
	g, err := xproto.GetGeometry(d.X.Conn, xproto.Drawable(d.X.Root)).Reply()
	if err != nil {
		return d.Grab(image.Rect(0, 0, 1<<15, 1<<15)).Rect
	}
	return image.Rect(0, 0, int(g.Width), int(g.Height))
}

// barRects are the rectangles of the bars, so that a colour on a bar is not taken for a desktop widget.
func barRects(d *desktop) []image.Rectangle {
	var out []image.Rectangle
	for _, w := range d.Windows("aura-dock") {
		if r := d.Rect(w); !r.Empty() {
			out = append(out, r)
		}
	}
	return out
}

// deskColourRegions lists the patches of a named palette colour on the desktop, excluding the bars.
func (d *desktop) deskColourRegions(name string, minArea int) []image.Rectangle {
	target, ok := palette[name]
	if !ok {
		d.Fatalf("no palette colour %q", name)
	}
	img := d.Grab(screenRect(d))
	bars := barRects(d)
	var out []image.Rectangle
	for _, r := range colorRegions(img, target, 16, minArea) {
		inBar := false
		for _, b := range bars {
			if r.In(b) {
				inBar = true
				break
			}
		}
		if !inBar {
			out = append(out, r)
		}
	}
	return out
}

// largest returns the largest rectangle of the list.
func largest(regs []image.Rectangle) (image.Rectangle, bool) {
	if len(regs) == 0 {
		return image.Rectangle{}, false
	}
	best := regs[0]
	for _, r := range regs[1:] {
		if r.Dx()*r.Dy() > best.Dx()*best.Dy() {
			best = r
		}
	}
	return best, true
}

// deskColour finds the largest patch of a named colour on the desktop, outside the bars.
func (d *desktop) deskColour(name string) *thing {
	return &thing{d: d, desc: fmt.Sprintf("desktop colour %q", name), find: func() (image.Rectangle, bool) {
		return largest(d.deskColourRegions(name, 16))
	}}
}

// deskColourIn finds the largest patch of a named colour on the desktop whose rectangle overlaps area.
func (d *desktop) deskColourIn(name string, area image.Rectangle) *thing {
	return &thing{d: d, desc: fmt.Sprintf("desktop colour %q in %v", name, area), find: func() (image.Rectangle, bool) {
		var regs []image.Rectangle
		for _, r := range d.deskColourRegions(name, 16) {
			if r.Overlaps(area) {
				regs = append(regs, r)
			}
		}
		return largest(regs)
	}}
}

// deskContent returns the largest patch of a named colour on the desktop now, without waiting.
func (d *desktop) deskContent(name string) (image.Rectangle, bool) {
	return largest(d.deskColourRegions(name, 16))
}

// deskContentIn is deskContent limited to patches overlapping area.
func (d *desktop) deskContentIn(name string, area image.Rectangle) (image.Rectangle, bool) {
	var regs []image.Rectangle
	for _, r := range d.deskColourRegions(name, 16) {
		if r.Overlaps(area) {
			regs = append(regs, r)
		}
	}
	return largest(regs)
}

// deskColourCount is the number of patches of a named colour on the desktop, outside the bars.
func (d *desktop) deskColourCount(name string) int {
	return len(d.deskColourRegions(name, 16))
}

// dotsBox returns the content rectangle around the two opposite dots of the dot test widgets.
func dotsBox(regs []image.Rectangle) image.Rectangle {
	if len(regs) != 2 {
		return image.Rectangle{}
	}
	first, second := regs[0], regs[1]
	if second.Min.X < first.Min.X || second.Min.Y < first.Min.Y {
		first, second = second, first
	}
	return image.Rect(first.Min.X-6, first.Min.Y-6, second.Max.X+6, second.Max.Y+6)
}

// dotsContentBox waits for the two dots of a dot test widget and returns its content rectangle.
func dotsContentBox(d *desktop, colour string) image.Rectangle {
	d.Helper()
	return waitFor(d, fmt.Sprintf("the two %s dots of the dot widget", colour), func() (image.Rectangle, string, bool) {
		regs := d.deskColourRegions(colour, 16)
		b := dotsBox(regs)
		return b, fmt.Sprint(regs), !b.Empty()
	})
}

// deskWidgetWindow returns the smallest viewable X window containing the widget's patch.
func deskWidgetWindow(d *desktop, patch image.Rectangle) xproto.Window {
	d.Helper()
	var best xproto.Window
	var bestArea int
	var walk func(w xproto.Window, depth int)
	walk = func(w xproto.Window, depth int) {
		r, err := xproto.QueryTree(d.X.Conn, w).Reply()
		if err != nil {
			return
		}
		for _, c := range r.Children {
			a, err := xproto.GetWindowAttributes(d.X.Conn, c).Reply()
			if err != nil || a.MapState != xproto.MapStateViewable {
				continue
			}
			rr := d.Rect(c)
			if rr.Empty() || patch.Empty() || !patch.Min.In(rr) || !patch.Max.Sub(image.Pt(1, 1)).In(rr) {
				continue
			}
			if area := rr.Dx() * rr.Dy(); best == 0 || area < bestArea {
				best, bestArea = c, area
			}
		}
		if depth < 3 {
			for _, c := range r.Children {
				walk(c, depth+1)
			}
		}
	}
	walk(d.X.Root, 0)
	if best == 0 {
		d.Fatalf("no window contains the widget patch %v", patch)
	}
	return best
}

// desktopMenuRect is the visible desktop-menu popup rectangle, if there is one.
func desktopMenuRect(d *desktop) (image.Rectangle, bool) {
	var best image.Rectangle
	for _, w := range d.Windows("aura-menu") {
		if r := d.Rect(w); r.Dx()*r.Dy() > best.Dx()*best.Dy() {
			best = r
		}
	}
	return best, !best.Empty()
}

// desktopMenuLines reads the text lines of the visible menu with their screen boxes.
func desktopMenuLines(d *desktop) []desk.Line {
	var out []desk.Line
	for _, w := range d.Windows("aura-menu") {
		img := d.Grab(d.Rect(w))
		for _, psm := range []string{"6", "11"} {
			lines, err := ocrLines(img, psm)
			if err != nil {
				continue
			}
			out = append(out, lines...)
		}
	}
	return out
}

// desktopMenuRows finds the clickable rows of the visible menu from their place, top to bottom.
func desktopMenuRows(d *desktop) []image.Rectangle {
	r, ok := desktopMenuRect(d)
	if !ok {
		return nil
	}
	img := d.Grab(r)
	if img.Rect.Empty() {
		return nil
	}
	// Most of the menu is its background colour; text and a highlighted row differ from it.
	counts := map[color.RGBA]int{}
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			counts[img.RGBAAt(x, y)]++
		}
	}
	var bg color.RGBA
	best := -1
	for c, n := range counts {
		if n > best {
			bg, best = c, n
		}
	}
	const margin = 3
	ink := make([]int, img.Rect.Dy())
	for y := margin; y < img.Rect.Dy()-margin; y++ {
		for x := margin; x < img.Rect.Dx()-margin; x++ {
			if !colorNear(img.RGBAAt(img.Rect.Min.X+x, img.Rect.Min.Y+y), bg, 20) {
				ink[y]++
			}
		}
	}
	var rows []image.Rectangle
	for y := margin; y < img.Rect.Dy()-margin; {
		if ink[y] < 3 {
			y++
			continue
		}
		start := y
		for y < img.Rect.Dy()-margin && ink[y] >= 3 {
			y++
		}
		if y-start >= 4 {
			rows = append(rows, image.Rect(img.Rect.Min.X, img.Rect.Min.Y+start,
				img.Rect.Max.X, img.Rect.Min.Y+y))
		}
	}
	if len(rows) == 0 {
		for _, l := range desktopMenuLines(d) {
			rows = append(rows, l.Rect)
		}
	}
	return rows
}

// openDesktopMenu right-clicks at p on the empty desktop and returns the popup rectangle.
func openDesktopMenu(d *desktop, p image.Point) image.Rectangle {
	d.Helper()
	d.Click(p.X, p.Y, right)
	var got image.Rectangle
	waitFor(d, fmt.Sprintf("the desktop menu at %v", p), func() (bool, string, bool) {
		r, ok := desktopMenuRect(d)
		if ok {
			got = r
		}
		return true, "no menu window", ok
	})
	return got
}

// waitDesktopMenuClosed waits until no desktop-menu popup is visible.
func waitDesktopMenuClosed(d *desktop) {
	d.Helper()
	waitFor(d, "the desktop menu closes", func() (bool, string, bool) {
		_, ok := desktopMenuRect(d)
		return true, "the menu is still open", !ok
	})
}

// closeDesktopMenu closes the visible desktop menu with Escape.
func closeDesktopMenu(d *desktop) {
	d.Helper()
	if _, ok := desktopMenuRect(d); !ok {
		return
	}
	d.Key("Escape")
	waitDesktopMenuClosed(d)
}

// pickDesktopMenuRow opens the desktop menu at p and clicks its row by place, top to bottom (negative counts from
// the bottom: -1 is the last row).
func pickDesktopMenuRow(d *desktop, p image.Point, row int) {
	d.Helper()
	openDesktopMenu(d, p)
	rows := desktopMenuRows(d)
	if len(rows) == 0 {
		d.Fatal("the desktop menu has no rows")
	}
	if row < 0 {
		row = len(rows) + row
	}
	if row < 0 || row >= len(rows) {
		d.Fatalf("the desktop menu has %d rows, not row %d", len(rows), row)
	}
	q := mid(rows[row])
	d.Click(q.X, q.Y, left)
	waitDesktopMenuClosed(d)
}

// desktopMenuClickLabel clicks the row of the visible desktop menu whose text matches label (spaces and case
// ignored). It does not wait for the menu to close; a menu choice may open another menu.
func desktopMenuClickLabel(d *desktop, label string) {
	d.Helper()
	want := strings.ReplaceAll(norm(label), " ", "")
	var pt image.Point
	waitFor(d, fmt.Sprintf("the desktop menu row %q", label), func() (bool, string, bool) {
		var exact, partial *desk.Line
		for _, l := range desktopMenuLines(d) {
			got := strings.ReplaceAll(norm(l.Text), " ", "")
			if got == want {
				c := l
				exact = &c
				break
			}
			if strings.Contains(got, want) && partial == nil {
				c := l
				partial = &c
			}
		}
		var l *desk.Line
		if exact != nil {
			l = exact
		} else {
			l = partial
		}
		if l == nil {
			return true, "no such row", false
		}
		pt = mid(l.Rect)
		return true, l.Text, true
	})
	d.Click(pt.X, pt.Y, left)
}

// waitWidgetListMenu waits until the Add widget list replaces the first desktop menu.
func waitWidgetListMenu(d *desktop) image.Rectangle {
	d.Helper()
	var rect image.Rectangle
	waitFor(d, "the desktop widget list opens", func() (bool, string, bool) {
		r, ok := desktopMenuRect(d)
		if !ok {
			return true, "no menu window", false
		}
		lines := desktopMenuLines(d)
		if len(lines) == 0 {
			return true, "the menu has no text yet", false
		}
		for _, l := range lines {
			if strings.ReplaceAll(norm(l.Text), " ", "") == "addwidget" {
				return true, "still the first menu", false
			}
		}
		rect = r
		return true, r.String(), true
	})
	return rect
}

// openAddWidgetList right-clicks the empty desktop at p, chooses Add widget and waits until the desktop-widget list
// replaces the first menu. It returns the list's popup rectangle.
func openAddWidgetList(d *desktop, p image.Point) image.Rectangle {
	d.Helper()
	openDesktopMenu(d, p)
	desktopMenuClickLabel(d, "Add widget")
	return waitWidgetListMenu(d)
}

// addDesktopWidget right-clicks the empty desktop at p, picks Add widget and then picks the widget row labelled
// label (spaces and case ignored). Labels are only used to locate rows; their wording is checked by hand.
func addDesktopWidget(d *desktop, label string, p image.Point) {
	d.Helper()
	openAddWidgetList(d, p)
	desktopMenuClickLabel(d, label)
	waitDesktopMenuClosed(d)
}

// menuTextsIn reads the text lines of a popup menu picture, with a plain and a faint pass.
func menuTextsIn(d *desktop, r image.Rectangle) []string {
	var out []string
	img := d.Grab(r)
	for _, read := range []func(*image.RGBA, string) ([]desk.Line, error){ocrLines, ocrLinesFaint} {
		for _, psm := range []string{"6", "11"} {
			lines, err := read(img, psm)
			if err != nil {
				continue
			}
			for _, l := range lines {
				if t := strings.TrimSpace(l.Text); t != "" {
					out = append(out, t)
				}
			}
		}
	}
	return out
}

// menuRowBandsIn finds the horizontal clickable bands of a menu picture by its ink.
func menuRowBandsIn(d *desktop, r image.Rectangle) []image.Rectangle {
	img := d.Grab(r)
	if img.Rect.Empty() {
		return nil
	}
	counts := map[color.RGBA]int{}
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			counts[img.RGBAAt(x, y)]++
		}
	}
	var bg color.RGBA
	best := -1
	for c, n := range counts {
		if n > best {
			bg, best = c, n
		}
	}
	const margin = 3
	ink := make([]int, img.Rect.Dy())
	for y := margin; y < img.Rect.Dy()-margin; y++ {
		for x := margin; x < img.Rect.Dx()-margin; x++ {
			if !colorNear(img.RGBAAt(img.Rect.Min.X+x, img.Rect.Min.Y+y), bg, 20) {
				ink[y]++
			}
		}
	}
	var rows []image.Rectangle
	for y := margin; y < img.Rect.Dy()-margin; {
		if ink[y] < 3 {
			y++
			continue
		}
		start := y
		for y < img.Rect.Dy()-margin && ink[y] >= 3 {
			y++
		}
		if y-start >= 4 {
			rows = append(rows, image.Rect(img.Rect.Min.X, img.Rect.Min.Y+start,
				img.Rect.Max.X, img.Rect.Min.Y+y))
		}
	}
	return rows
}

// diffBox returns the bounding box of pixels that differ between two pictures of the same rectangle.
func diffBox(a, b *image.RGBA) image.Rectangle {
	if a == nil || b == nil || a.Rect != b.Rect {
		return image.Rectangle{}
	}
	var out image.Rectangle
	found := false
	for y := a.Rect.Min.Y; y < a.Rect.Max.Y; y++ {
		for x := a.Rect.Min.X; x < a.Rect.Max.X; x++ {
			if colorNear(a.RGBAAt(x, y), b.RGBAAt(x, y), 12) {
				continue
			}
			p := image.Pt(x, y)
			if !found {
				out = image.Rectangle{Min: p, Max: p.Add(image.Pt(1, 1))}
				found = true
				continue
			}
			if p.X < out.Min.X {
				out.Min.X = p.X
			}
			if p.Y < out.Min.Y {
				out.Min.Y = p.Y
			}
			if p.X+1 > out.Max.X {
				out.Max.X = p.X + 1
			}
			if p.Y+1 > out.Max.Y {
				out.Max.Y = p.Y + 1
			}
		}
	}
	return out
}

// editEnter enters the edit mode from the normal mode by choosing the only row of a widget's menu. It waits
// until the trash icon shows at the widget's content top-left.
func editEnter(d *desktop, content image.Rectangle) {
	d.Helper()
	box := image.Rect(content.Min.X, content.Min.Y, content.Min.X+24, content.Min.Y+24)
	before := d.Grab(box)
	pickWidgetMenuRow(d, content, "")
	waitFor(d, "the trash icon shows at the widget's top-left", func() (bool, string, bool) {
		n := pixelsDifferent(before, d.Grab(box))
		return true, fmt.Sprintf("%d pixels changed in the top-left corner", n), n > 20
	})
}

// editClickTrash clicks the trash icon at a widget's content top-left.
func editClickTrash(d *desktop, content image.Rectangle) {
	d.Helper()
	p := content.Min.Add(image.Pt(12, 12))
	d.Click(p.X, p.Y, left)
}

// openWidgetPopup right-clicks the middle of a widget patch and returns its popup menu window and rectangle.
func openWidgetPopup(d *desktop, patch image.Rectangle) (xproto.Window, image.Rectangle) {
	d.Helper()
	win := deskWidgetWindow(d, patch)
	p := mid(patch)
	d.Click(p.X, p.Y, right)
	var menu xproto.Window
	var mr image.Rectangle
	waitFor(d, "the widget menu at "+p.String(), func() (bool, string, bool) {
		w, r, ok := widgetMenu(d, p, win)
		if !ok {
			return true, fmt.Sprintf("no popup at %v", p), false
		}
		if len(menuRowBandsIn(d, r)) == 0 {
			return true, fmt.Sprintf("popup at %v not drawn yet", r), false
		}
		menu, mr = w, r
		return true, fmt.Sprint(r), true
	})
	return menu, mr
}

// closeWidgetPopup closes the widget popup over patch with Escape and waits until it is gone.
func closeWidgetPopup(d *desktop, patch image.Rectangle, menu image.Rectangle) {
	d.Helper()
	win := deskWidgetWindow(d, patch)
	p := mid(patch)
	d.Key("Escape")
	waitFor(d, "the widget menu closes", func() (bool, string, bool) {
		_, _, ok := widgetMenu(d, p, win)
		return true, "the widget menu is still open", !ok
	})
}

// damageWatcher counts XDamage notifications on a drawable.
type damageWatcher struct {
	d    *desktop
	conn *xgb.Conn
	dmg  damage.Damage
	area image.Rectangle // in the drawable's coordinates; empty means the whole drawable
	n    atomic.Int64
	once sync.Once
	done chan struct{}
}

// watchDamage starts watching XDamage on the whole drawable w.
func watchDamage(d *desktop, w xproto.Window) *damageWatcher {
	return watchDamageArea(d, w, image.Rectangle{})
}

// watchDamageIn starts watching XDamage on w, limited to area (in the drawable's coordinates).
func watchDamageIn(d *desktop, w xproto.Window, area image.Rectangle) *damageWatcher {
	return watchDamageArea(d, w, area)
}

// watchDamageArea is watchDamage with an optional drawable-relative area.
func watchDamageArea(d *desktop, w xproto.Window, area image.Rectangle) *damageWatcher {
	d.Helper()
	conn, err := xgb.NewConn()
	d.must(err)
	if err := xfixes.Init(conn); err != nil {
		conn.Close()
		d.Fatal(err)
	}
	if err := damage.Init(conn); err != nil {
		conn.Close()
		d.Fatal(err)
	}
	// DAMAGE wants its version asked before any other request; xgb's Init only asks its name.
	if _, err := damage.QueryVersion(conn, 1, 1).Reply(); err != nil {
		conn.Close()
		d.Fatal(err)
	}
	dmg, err := damage.NewDamageId(conn)
	if err != nil {
		conn.Close()
		d.Fatal(err)
	}
	if err := damage.CreateChecked(conn, dmg, xproto.Drawable(w), damage.ReportLevelRawRectangles).Check(); err != nil {
		conn.Close()
		d.Fatal(err)
	}
	watcher := &damageWatcher{d: d, conn: conn, dmg: dmg, area: area, done: make(chan struct{})}
	go func() {
		defer close(watcher.done)
		for {
			ev, err := conn.WaitForEvent()
			if err != nil || ev == nil {
				return
			}
			e, ok := ev.(damage.NotifyEvent)
			if !ok {
				continue
			}
			if !watcher.area.Empty() {
				a := image.Rect(int(e.Area.X), int(e.Area.Y),
					int(e.Area.X)+int(e.Area.Width), int(e.Area.Y)+int(e.Area.Height))
				if !a.Overlaps(watcher.area) {
					continue
				}
			}
			watcher.n.Add(1)
			if err := damage.SubtractChecked(conn, dmg, xfixes.RegionNone, xfixes.RegionNone).Check(); err != nil {
				return
			}
		}
	}()
	d.keep(watcher.stop)
	return watcher
}

// watchWidgetDamage watches XDamage on the widget window that contains patch.
func watchWidgetDamage(d *desktop, patch image.Rectangle) *damageWatcher {
	d.Helper()
	return watchDamage(d, deskWidgetWindow(d, patch))
}

// watchScreenDamage watches XDamage on the root window limited to area (root coordinates).
func watchScreenDamage(d *desktop, area image.Rectangle) *damageWatcher {
	d.Helper()
	return watchDamageArea(d, d.X.Root, area)
}

// count is the number of damage notifications since the watcher was made or reset.
func (w *damageWatcher) count() int64 { return w.n.Load() }

// wait waits until at least n damage notifications have been seen.
func (w *damageWatcher) wait(n int64) {
	w.d.Helper()
	waitFor(w.d, fmt.Sprintf("at least %d damage events", n), func() (bool, string, bool) {
		got := w.n.Load()
		return true, fmt.Sprint(got), got >= n
	})
}

// reset forgets the notifications counted so far.
func (w *damageWatcher) reset() { w.n.Store(0) }

// settle waits a short time for the drawable to come to rest and then clears the count.
func (w *damageWatcher) settle() {
	time.Sleep(700 * time.Millisecond)
	w.n.Store(0)
}

// stop ends the watch and frees its X connection.
func (w *damageWatcher) stop() {
	w.once.Do(func() {
		w.conn.Close()
		<-w.done
	})
}

// startFakeLocker starts a process named xlock (or the name given) on the test DISPLAY, as a real screen locker
// does, and returns its stop function. It paints nothing.
func startFakeLocker(d *desktop, name ...string) func() {
	d.Helper()
	n := "xlock"
	if len(name) > 0 && name[0] != "" {
		n = name[0]
	}
	dir := filepath.Join(d.home, "files", "locker")
	d.must(os.MkdirAll(dir, 0o755))
	path := filepath.Join(dir, n)
	body, err := os.ReadFile("/bin/sleep")
	d.must(err)
	d.must(os.WriteFile(path, body, 0o755))
	c := exec.Command(path, "3600")
	d.must(c.Start())
	var once sync.Once
	stop := func() {
		once.Do(func() {
			c.Process.Kill()
			c.Wait()
		})
	}
	d.keep(stop)
	return stop
}

// waitSessionLocked waits until aura-mcp status reports locked (or unlocked) as want.
func waitSessionLocked(d *desktop, want bool) {
	d.Helper()
	waitFor(d, fmt.Sprintf("the status reports locked=%v", want), func() (bool, string, bool) {
		var st struct {
			Locked bool `json:"locked"`
		}
		d.must(json.Unmarshal([]byte(d.mcpBasic("status", map[string]any{})), &st))
		return true, fmt.Sprintf("locked=%v", st.Locked), st.Locked == want
	})
}

// readDPMS reads the DPMS power level and state of the test X server.
func readDPMS(d *desktop) (uint16, bool, error) {
	if err := dpms.Init(d.X.Conn); err != nil {
		return 0, false, err
	}
	r, err := dpms.Info(d.X.Conn).Reply()
	if err != nil {
		return 0, false, err
	}
	return r.PowerLevel, r.State, nil
}

// forceDPMS turns the screen off (on=false) or on and waits until the X server reports that level.
func forceDPMS(d *desktop, on bool) {
	d.Helper()
	d.must(dpms.Init(d.X.Conn))
	level := uint16(dpms.DPMSModeOff)
	if on {
		level = dpms.DPMSModeOn
	}
	d.must(dpms.ForceLevelChecked(d.X.Conn, level).Check())
	waitFor(d, fmt.Sprintf("the X server reports DPMS level %d", level), func() (bool, string, bool) {
		got, state, err := readDPMS(d)
		if err != nil {
			return true, err.Error(), false
		}
		return true, fmt.Sprintf("level %d state %v", got, state), got == level
	})
}

// readMemInfo reads MemTotal and MemAvailable from /proc/meminfo in bytes.
func readMemInfo() (total, available uint64, err error) {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 0, 0, err
	}
	var haveTotal, haveAvailable bool
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		n, e := strconv.ParseUint(f[1], 10, 64)
		if e != nil {
			continue
		}
		switch strings.TrimSuffix(f[0], ":") {
		case "MemTotal":
			total, haveTotal = n*1024, true
		case "MemAvailable":
			available, haveAvailable = n*1024, true
		}
	}
	if !haveTotal || !haveAvailable {
		return total, available, fmt.Errorf("/proc/meminfo has no MemTotal or MemAvailable")
	}
	return total, available, nil
}

// holdMemory starts a child holding a touched block of memory (512 MiB by default, derived from MemTotal, or the
// size given in MiB) and returns its stop function. It waits until the block is held and MemAvailable dropped.
func holdMemory(d *desktop, mib ...int) func() {
	d.Helper()
	total, available, err := readMemInfo()
	d.must(err)
	mb := 512
	if len(mib) > 0 {
		mb = mib[0]
	} else {
		totalMiB := int(total >> 20)
		mb = min(512, max(192, totalMiB/16))
		if availMiB := int(available >> 20); availMiB > 0 && mb > availMiB/2 {
			mb = max(32, availMiB/2)
		}
	}
	if mb <= 0 {
		d.Fatalf("bad memory size %d MiB", mb)
	}
	ready := filepath.Join(d.home, fmt.Sprintf("mem-hold-%d", time.Now().UnixNano()))
	c := exec.Command(os.Args[0])
	c.Env = append(os.Environ(),
		"AURA_MEM_HOLD_MB="+strconv.Itoa(mb),
		"AURA_MEM_HOLD_READY="+ready)
	d.must(c.Start())
	var once sync.Once
	stop := func() {
		once.Do(func() {
			c.Process.Kill()
			c.Wait()
			os.Remove(ready)
		})
	}
	d.keep(stop)
	d.until(fmt.Sprintf("the memory holder holds %d MiB", mb), func() bool {
		_, err := os.Stat(ready)
		return err == nil
	})
	if mb >= 32 {
		wantDrop := uint64(mb) * (1 << 20) / 2
		d.until(fmt.Sprintf("MemAvailable drops by %d MiB", mb/2), func() bool {
			_, avail, err := readMemInfo()
			return err == nil && available > avail && available-avail >= wantDrop
		})
	}
	return stop
}

// setRootBackground paints the root window a plain solid colour and repaints it.
func setRootBackground(d *desktop, c color.RGBA) {
	d.Helper()
	conn, err := xgb.NewConn()
	d.must(err)
	defer conn.Close()
	screen := xproto.Setup(conn).DefaultScreen(conn)
	pixel := uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B)
	d.must(xproto.ChangeWindowAttributesChecked(conn, screen.Root, xproto.CwBackPixel, []uint32{pixel}).Check())
	d.must(xproto.ClearAreaChecked(conn, false, screen.Root, 0, 0, 0, 0).Check())
	conn.Sync()
}

// setLightRoot makes the root background plain white.
func setLightRoot(d *desktop) {
	d.Helper()
	setRootBackground(d, color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff})
}

// plainWindow is an ordinary opaque managed X window of the test.
type plainWindow struct {
	d    *desktop
	conn *xgb.Conn
	win  xproto.Window
	once sync.Once
}

// openPlainWindow opens an ordinary opaque 24-bit window with a title, at and size, on the session's X server.
func openPlainWindow(d *desktop, title string, at image.Point, size image.Point, bg color.RGBA) *plainWindow {
	d.Helper()
	return openTestWindow(d, title, at, size, bg, 0, 0)
}

// openARGBWindow opens a 32-bit ARGB window with semi-transparent bg (its alpha is used as given).
func openARGBWindow(d *desktop, title string, at image.Point, size image.Point, bg color.RGBA) *plainWindow {
	d.Helper()
	return openTestWindow(d, title, at, size, bg, 32, 0)
}

// openOpacityWindow opens a 24-bit window with _NET_WM_WINDOW_OPACITY set to opacity.
func openOpacityWindow(d *desktop, title string, at image.Point, size image.Point, bg color.RGBA, opacity uint32) *plainWindow {
	d.Helper()
	return openTestWindow(d, title, at, size, bg, 0, opacity)
}

// openTestWindow opens an ordinary top-level window; depth 0 uses the root depth (24-bit), depth 32 an ARGB
// visual; a non-zero opacity sets _NET_WM_WINDOW_OPACITY.
func openTestWindow(d *desktop, title string, at image.Point, size image.Point, bg color.RGBA, depth byte, opacity uint32) *plainWindow {
	d.Helper()
	conn, err := xgb.NewConn()
	d.must(err)
	screen := xproto.Setup(conn).DefaultScreen(conn)
	win, err := xproto.NewWindowId(conn)
	if err != nil {
		conn.Close()
		d.Fatal(err)
	}
	visual := xproto.Visualid(0)
	mask := uint32(xproto.CwBackPixel | xproto.CwBorderPixel)
	var pixel uint32
	values := []uint32{0, 0}
	if depth == 32 {
		for _, di := range screen.AllowedDepths {
			if di.Depth != 32 {
				continue
			}
			for _, v := range di.Visuals {
				if v.Class == xproto.VisualClassTrueColor {
					visual = v.VisualId
					break
				}
			}
			if visual != 0 {
				break
			}
		}
		if visual == 0 {
			conn.Close()
			d.Fatal("the X server has no 32-bit TrueColor visual")
		}
		cmap, err := xproto.NewColormapId(conn)
		if err != nil {
			conn.Close()
			d.Fatal(err)
		}
		if err := xproto.CreateColormapChecked(conn, xproto.ColormapAllocNone, cmap, screen.Root, visual).Check(); err != nil {
			conn.Close()
			d.Fatal(err)
		}
		a := uint32(bg.A)
		pixel = a<<24 | (uint32(bg.R)*a/255)<<16 | (uint32(bg.G)*a/255)<<8 | (uint32(bg.B) * a / 255)
		mask |= xproto.CwColormap
		values = []uint32{pixel, 0, uint32(cmap)}
	} else {
		pixel = uint32(bg.R)<<16 | uint32(bg.G)<<8 | uint32(bg.B)
		values[0] = pixel
	}
	if err := xproto.CreateWindowChecked(conn, depth, win, screen.Root,
		int16(at.X), int16(at.Y), uint16(size.X), uint16(size.Y), 0, xproto.WindowClassInputOutput, visual,
		mask, values).Check(); err != nil {
		conn.Close()
		d.Fatal(err)
	}
	setProp := func(name, kind string, format byte, data []byte) {
		prop, err := xproto.InternAtom(conn, false, uint16(len(name)), name).Reply()
		if err != nil {
			return
		}
		typ, err := xproto.InternAtom(conn, false, uint16(len(kind)), kind).Reply()
		if err != nil {
			return
		}
		xproto.ChangeProperty(conn, xproto.PropModeReplace, win, prop.Atom, typ.Atom, format, uint32(len(data))/uint32(format/8), data)
	}
	setProp("WM_NAME", "STRING", 8, []byte(title))
	setProp("_NET_WM_NAME", "UTF8_STRING", 8, []byte(title))
	setProp("WM_CLASS", "STRING", 8, []byte("test\x00Test\x00"))
	if opacity != 0 {
		data := make([]byte, 4)
		binary.LittleEndian.PutUint32(data, opacity)
		setProp("_NET_WM_WINDOW_OPACITY", "CARDINAL", 32, data)
	}
	xproto.MapWindowChecked(conn, win).Check()
	conn.Sync()
	p := &plainWindow{d: d, conn: conn, win: win}
	d.until(fmt.Sprintf("the plain window %q is visible", title), func() bool {
		a, err := xproto.GetWindowAttributes(conn, win).Reply()
		return err == nil && a.MapState == xproto.MapStateViewable
	})
	d.keep(p.Close)
	return p
}

// Rect is the client area of the window on the screen.
func (p *plainWindow) Rect() image.Rectangle { return p.d.Rect(p.win) }

// Move asks the window manager to put the client area at at.
func (p *plainWindow) Move(at image.Point) {
	p.d.Helper()
	p.d.must(xproto.ConfigureWindowChecked(p.conn, p.win, xproto.ConfigWindowX|xproto.ConfigWindowY,
		[]uint32{uint32(int16(at.X)), uint32(int16(at.Y))}).Check())
	p.conn.Sync()
}

// SetRect asks the window manager for a new place and size.
func (p *plainWindow) SetRect(r image.Rectangle) {
	p.d.Helper()
	p.d.must(xproto.ConfigureWindowChecked(p.conn, p.win,
		xproto.ConfigWindowX|xproto.ConfigWindowY|xproto.ConfigWindowWidth|xproto.ConfigWindowHeight,
		[]uint32{uint32(int16(r.Min.X)), uint32(int16(r.Min.Y)), uint32(r.Dx()), uint32(r.Dy())}).Check())
	p.conn.Sync()
}

// Close destroys the window and closes its X connection.
func (p *plainWindow) Close() {
	p.once.Do(func() {
		if p.conn != nil {
			xproto.DestroyWindow(p.conn, p.win)
			p.conn.Sync()
			p.conn.Close()
		}
	})
}
