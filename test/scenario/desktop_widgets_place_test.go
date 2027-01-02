package scenario

import (
	"fmt"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/test/desk"
)

// placeWaitCompositor waits until a compositor owns the screen, as the scenarios of desktop widgets need.
func placeWaitCompositor(d *desktop) {
	d.Helper()
	d.until("the compositor owns _NET_WM_CM_S0", func() bool {
		r, err := xproto.GetSelectionOwner(d.X.Conn, d.X.Atom("_NET_WM_CM_S0")).Reply()
		return err == nil && r.Owner != 0
	})
}

// placeViewableWindows lists the visible windows of the screen, deepest included, with their places.
func placeViewableWindows(d *desktop) map[xproto.Window]image.Rectangle {
	out := map[xproto.Window]image.Rectangle{}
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
			if rr.Dx() > 10 && rr.Dy() > 10 {
				out[c] = rr
			}
			if depth < 2 {
				walk(c, depth+1)
			}
		}
	}
	walk(d.X.Root, 0)
	return out
}

// placeAbs returns the absolute value of x.
func placeAbs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// placeRedAt waits until the biggest red patch on the desktop has its top-left near p, and checks that p lies in it.
func placeRedAt(d *desktop, p image.Point) image.Rectangle {
	d.Helper()
	var got image.Rectangle
	got = waitFor(d, fmt.Sprintf("the red content top-left near %v", p), func() (image.Rectangle, string, bool) {
		r, ok := d.deskContent("red")
		if !ok {
			return image.Rectangle{}, "no red patch", false
		}
		return r, r.String(), placeAbs(r.Min.X-p.X) <= 4 && placeAbs(r.Min.Y-p.Y) <= 4
	})
	if !p.In(got) {
		d.fail(fmt.Sprintf("the click %v inside the red patch", p), got.String())
	}
	return got
}

// placeRemoveWidget removes a widget by entering edit mode and clicking its trash icon.
func placeRemoveWidget(d *desktop, content image.Rectangle) {
	d.Helper()
	editEnter(d, content)
	editClickTrash(d, content)
}

// placeMenuHasLine says whether the visible menu has a line whose words are exactly s, ignoring spaces and case.
func placeMenuHasExact(lines []desk.Line, s string) bool {
	want := strings.ReplaceAll(norm(s), " ", "")
	for _, l := range lines {
		if strings.ReplaceAll(norm(l.Text), " ", "") == want {
			return true
		}
	}
	return false
}

// spec: desktop-widgets/place
func TestDesktopWidgetsPlace(t *testing.T) {
	d := start(t,
		config("session", "compositor = auto\n"),
		desktopWidgets("deskred", "deskprobe", "probe"))

	d.step("Out of the box, the desktop has no widgets.")
	placeWaitCompositor(d)
	time.Sleep(700 * time.Millisecond) // the session and the compositor come to rest
	if n := d.deskColourCount("red"); n != 0 {
		d.fail("no red patch on the empty desktop", fmt.Sprint(n)+" red patches")
	}
	if log := d.file("deskred").text(); strings.Contains(log, "draw") {
		d.fail("the desktop test widget never draws before it is placed", fmt.Sprintf("%q", log))
	}
	bars := map[xproto.Window]bool{}
	for _, w := range d.Windows("aura-dock") {
		bars[w] = true
	}
	var extra []string
	for w, r := range placeViewableWindows(d) {
		if !bars[w] {
			extra = append(extra, fmt.Sprintf("%v %s", r, string(d.X.Prop(w, "WM_CLASS", 64))))
		}
	}
	if len(extra) != 0 {
		d.fail("only the wallpaper (and bars) visible", strings.Join(extra, "; "))
	}
	d.Picture("empty desktop")

	deskRed := widgetTitle(d, "deskred")
	deskProbe := widgetTitle(d, "deskprobe")
	probe := widgetTitle(d, "probe")

	d.step("When the user right-clicks an empty place on the desktop, the menu offers Add widget and does not list individual widgets.")
	menuAt := image.Pt(1000, 200)
	menu := openDesktopMenu(d, menuAt)
	if !menuAt.In(menu) {
		d.fail(fmt.Sprintf("the menu at the click point %v", menuAt), menu.String())
	}
	oldBottom := desktopMenuOldBottom(d)
	lines := desktopMenuLines(d)
	if !placeMenuHasExact(lines, "Add widget") {
		d.fail("Add widget in the desktop menu", fmt.Sprintf("%q", lines))
	}
	for _, name := range []string{deskRed, deskProbe, probe, "Desktop Clock", "Status"} {
		if placeMenuHasExact(lines, name) {
			d.fail("no individual widget "+name+" in the desktop menu", fmt.Sprintf("%q", lines))
		}
	}
	if rows := desktopMenuRowsAfter(d, oldBottom); len(rows) == 0 {
		d.fail("the Add widget row after the old entries", fmt.Sprintf("no rows after y=%d", oldBottom))
	}

	d.step("When the user picks Add widget, a list of desktop widgets opens and does not include bar widgets.")
	desktopMenuClickLabel(d, "Add widget")
	waitWidgetListMenu(d)
	waitFor(d, "the desktop widget list shows the desktop widgets", func() (bool, string, bool) {
		lines = desktopMenuLines(d)
		ok := placeMenuHasExact(lines, deskRed) && placeMenuHasExact(lines, deskProbe)
		return true, fmt.Sprintf("%q", lines), ok
	})
	if placeMenuHasExact(lines, "Add widget") {
		d.fail("the first menu replaced by the widget list", "still Add widget")
	}
	if placeMenuHasExact(lines, probe) {
		d.fail("the bar-only test widget probe not offered on the desktop", fmt.Sprintf("%q", lines))
	}
	closeDesktopMenu(d)

	// One of the old entries still works from the first menu.
	oldAt := image.Pt(450, 300)
	openDesktopMenu(d, oldAt)
	d.text("Settings").click()
	waitDesktopMenuClosed(d)
	d.until("the settings window opens from the old entry of the desktop menu", func() bool {
		return len(d.Windows("aura-settings")) > 0
	})
	for _, w := range d.Windows("aura-settings") {
		closeShotWindow(d, w)
	}
	d.until("the settings window closes", func() bool { return len(d.Windows("aura-settings")) == 0 })

	d.step("When the user picks a widget from that list, it appears where the user first right-clicked the desktop.")
	a := image.Pt(780, 420)
	addDesktopWidget(d, deskRed, a)
	rA := placeRedAt(d, a)
	placeRemoveWidget(d, rA)
	d.deskColour("red").isGone()
	b := image.Pt(260, 560)
	addDesktopWidget(d, deskRed, b)
	rB := placeRedAt(d, b)
	if placeAbs(rA.Min.X-rB.Min.X) <= 20 && placeAbs(rA.Min.Y-rB.Min.Y) <= 20 {
		d.fail("the two placements give clearly different rectangles", fmt.Sprintf("%v and %v", rA, rB))
	}
}
