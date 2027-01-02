package scenario

import (
	"fmt"
	"image"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/test/desk"
)

// spec: desktop-widgets/remember
func TestDesktopWidgetsRemember(t *testing.T) {
	d := start(t, widgets("deskred", "deskgreen"), config("session", "dock = false\npanel = false\n"))
	waitCompositor := func() {
		t.Helper()
		d.until("the compositor runs", func() bool {
			r, err := xproto.GetSelectionOwner(d.X.Conn, d.X.Atom("_NET_WM_CM_S0")).Reply()
			return err == nil && r.Owner != 0
		})
	}
	waitCompositor()

	waitRect := func(colour string, want image.Rectangle) image.Rectangle {
		d.Helper()
		return waitFor(d, fmt.Sprintf("the %s desktop widget at %v", colour, want), func() (image.Rectangle, string, bool) {
			r, ok := d.deskContent(colour)
			ok = ok && abs(r.Min.X-want.Min.X) <= 2 && abs(r.Min.Y-want.Min.Y) <= 2 &&
				abs(r.Max.X-want.Max.X) <= 2 && abs(r.Max.Y-want.Max.Y) <= 2
			return r, fmt.Sprint(r, ok), ok
		})
	}

	d.step("After a new login, each widget is on the same monitor, at the same place, with the same size.")
	addDesktopWidget(d, "Desk Red", image.Pt(280, 220))
	red0 := d.deskColour("red").wait()
	addDesktopWidget(d, "Desk Green", image.Pt(720, 380))
	green0 := d.deskColour("green").wait()
	editEnter(d, red0)
	pickWidgetMenuRow(d, red0, "Small")
	red := waitFor(d, "the red widget becomes smaller", func() (image.Rectangle, string, bool) {
		r, ok := d.deskContent("red")
		return r, fmt.Sprint(r, ok), ok && r.Dy() < red0.Dy()
	})
	pickWidgetMenuRow(d, green0, "Large")
	green := waitFor(d, "the green widget becomes larger", func() (image.Rectangle, string, bool) {
		r, ok := d.deskContent("green")
		return r, fmt.Sprint(r, ok), ok && r.Dy() > green0.Dy()
	})

	d.stop()
	d.start()
	waitCompositor()
	d.patience(6 * time.Second)
	redBack := waitRect("red", red)
	greenBack := waitRect("green", green)
	d.patience(0)
	rememberExpectRect(d, "red", redBack, red)
	rememberExpectRect(d, "green", greenBack, green)

	d.step("When the user removes a widget, it is gone after a new login.")
	editEnter(d, greenBack)
	editClickTrash(d, greenBack)
	rememberGone(d, "green")
	redStays := waitRect("red", red)
	rememberExpectRect(d, "red", redStays, red)

	d.stop()
	d.start()
	waitCompositor()
	d.patience(6 * time.Second)
	redBack = waitRect("red", red)
	d.patience(0)
	rememberExpectRect(d, "red", redBack, red)
	rememberGone(d, "green")

	// Extra: a dirty end keeps the place and size of both widgets.
	addDesktopWidget(d, "Desk Green", image.Pt(650, 360))
	green = d.deskColour("green").wait()
	red = d.deskColour("red").wait()
	editEnter(d, red)
	delta := image.Pt(0, 260)
	drag(d, mid(red), mid(red).Add(delta))
	red = waitRect("red", red.Add(delta))
	pickWidgetMenuRow(d, green, "Large")
	green = waitFor(d, "the green widget becomes larger again", func() (image.Rectangle, string, bool) {
		r, ok := d.deskContent("green")
		return r, fmt.Sprint(r, ok), ok && r.Dy() > green0.Dy()
	})
	// The size pick came through the same X connection after the drag, so the drag is saved too.
	syscall.Kill(-d.session.Process.Pid, syscall.SIGKILL)
	d.start()
	waitCompositor()
	d.patience(6 * time.Second)
	redBack = waitRect("red", red)
	greenBack = waitRect("green", green)
	d.patience(0)
	rememberExpectRect(d, "red", redBack, red)
	rememberExpectRect(d, "green", greenBack, green)
}

// rememberDeskWindowIDs are the viewable desktop-widget windows, including an open widget menu.
func rememberDeskWindowIDs(d *desktop) map[xproto.Window]bool {
	out := map[xproto.Window]bool{}
	for _, w := range d.Windows("aura-deskwidget") {
		out[w] = true
	}
	return out
}

// rememberMenuLines reads the text lines of a widget menu window.
func rememberMenuLines(d *desktop, w xproto.Window) []desk.Line {
	img := d.Grab(d.Rect(w))
	var out []desk.Line
	for _, psm := range []string{"6", "11"} {
		lines, err := ocrLines(img, psm)
		if err == nil {
			out = append(out, lines...)
		}
	}
	return out
}

// rememberPickWidgetMenu right-clicks a widget patch and chooses the menu row labelled label.
func rememberPickWidgetMenu(d *desktop, patch image.Rectangle, label string) {
	d.Helper()
	before := rememberDeskWindowIDs(d)
	p := mid(patch)
	d.Click(p.X, p.Y, right)
	menu := waitFor(d, "the widget menu opens", func() (xproto.Window, string, bool) {
		for _, w := range d.Windows("aura-deskwidget") {
			if !before[w] {
				return w, fmt.Sprint(w), true
			}
		}
		return 0, "no new window", false
	})
	want := strings.ReplaceAll(norm(label), " ", "")
	pt := waitFor(d, fmt.Sprintf("the widget menu row %q", label), func() (image.Point, string, bool) {
		for _, l := range rememberMenuLines(d, menu) {
			got := strings.ReplaceAll(norm(l.Text), " ", "")
			if got == want || strings.Contains(got, want) {
				return mid(l.Rect), l.Text, true
			}
		}
		return image.Point{}, "no such row", false
	})
	d.Click(pt.X, pt.Y, left)
	waitFor(d, "the widget menu closes", func() (bool, string, bool) {
		for _, w := range d.Windows("aura-deskwidget") {
			if w == menu {
				return true, "still open", false
			}
		}
		return true, "closed", true
	})
}

func rememberPatchHeight(d *desktop, colour string, height int) image.Rectangle {
	d.Helper()
	return waitFor(d, fmt.Sprintf("the %s desktop widget with content height %d", colour, height), func() (image.Rectangle, string, bool) {
		r, ok := d.deskContent(colour)
		return r, fmt.Sprintf("%v", r), ok && r.Dy() == height
	})
}

func rememberPatchRect(d *desktop, colour string, want image.Rectangle) image.Rectangle {
	d.Helper()
	return waitFor(d, fmt.Sprintf("the %s desktop widget at %v", colour, want), func() (image.Rectangle, string, bool) {
		r, ok := d.deskContent(colour)
		near := ok &&
			abs(r.Min.X-want.Min.X) <= 2 && abs(r.Min.Y-want.Min.Y) <= 2 &&
			abs(r.Max.X-want.Max.X) <= 2 && abs(r.Max.Y-want.Max.Y) <= 2
		return r, fmt.Sprint(r), near
	})
}

func rememberGone(d *desktop, colour string) {
	d.Helper()
	d.deskColour(colour).isGone()
}

func rememberExpectRect(d *desktop, colour string, got, want image.Rectangle) {
	d.Helper()
	if abs(got.Min.X-want.Min.X) > 2 || abs(got.Min.Y-want.Min.Y) > 2 ||
		abs(got.Max.X-want.Max.X) > 2 || abs(got.Max.Y-want.Max.Y) > 2 {
		d.fail(fmt.Sprintf("the %s desktop widget at %v, within 2 px", colour, want), got.String())
	}
}
