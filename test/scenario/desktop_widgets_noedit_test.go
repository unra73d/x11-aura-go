package scenario

import (
	"fmt"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
)

// topWindows lists the viewable children of the root window with their rectangles.
func topWindows(d *desktop) []xproto.Window {
	d.Helper()
	r, err := xproto.QueryTree(d.X.Conn, d.X.Root).Reply()
	if err != nil {
		return nil
	}
	var out []xproto.Window
	for _, c := range r.Children {
		a, err := xproto.GetWindowAttributes(d.X.Conn, c).Reply()
		if err != nil || a.MapState != xproto.MapStateViewable {
			continue
		}
		if d.Rect(c).Empty() {
			continue
		}
		out = append(out, c)
	}
	return out
}

// widgetMenu finds a popup menu that appeared at the pointer after a right click on a widget: a small viewable
// top-level window containing at, other than the widget's own window.
func widgetMenu(d *desktop, at image.Point, widgetWin xproto.Window) (xproto.Window, image.Rectangle, bool) {
	d.Helper()
	for _, w := range topWindows(d) {
		if w == widgetWin {
			continue
		}
		r := d.Rect(w)
		if r.Dx() > 600 || r.Dy() > 600 {
			continue
		}
		if at.In(r) {
			return w, r, true
		}
	}
	return 0, image.Rectangle{}, false
}

// pickWidgetMenuRow right-clicks the widget patch at p, waits for its popup menu and clicks the row whose text
// contains label (spaces and case ignored). An empty label picks the last row.
func pickWidgetMenuRow(d *desktop, patch image.Rectangle, label string) {
	d.Helper()
	win := deskWidgetWindow(d, patch)
	p := mid(patch)
	d.Click(p.X, p.Y, right)
	var menu xproto.Window
	var mr image.Rectangle
	waitFor(d, "the widget menu at "+p.String(), func() (bool, string, bool) {
		w, r, ok := widgetMenu(d, p, win)
		if ok {
			menu, mr = w, r
		}
		return true, fmt.Sprintf("no popup at %v; windows %v", p, len(topWindows(d))), ok
	})
	if label == "" {
		// Last row of the menu: the bottom band with ink; wait until the popup has been drawn.
		rows := waitFor(d, "the widget menu has rows", func() ([]image.Rectangle, string, bool) {
			got := menuRowBandsIn(d, mr)
			if len(got) == 0 {
				got = desktopMenuRowsOf(d, menu, mr)
			}
			return got, fmt.Sprintf("%d rows in %v", len(got), mr), len(got) > 0
		})
		q := mid(rows[len(rows)-1])
		d.Click(q.X, q.Y, left)
	} else {
		want := strings.ReplaceAll(norm(label), " ", "")
		var pt image.Point
		waitFor(d, fmt.Sprintf("the widget menu row %q", label), func() (bool, string, bool) {
			img := d.Grab(mr)
			for _, psm := range []string{"6", "11"} {
				lines, err := ocrLines(img, psm)
				if err != nil {
					continue
				}
				for _, l := range lines {
					if strings.Contains(strings.ReplaceAll(norm(l.Text), " ", ""), want) {
						pt = mid(l.Rect)
						return true, l.Text, true
					}
				}
			}
			return true, "no such row", false
		})
		d.Click(pt.X, pt.Y, left)
	}
	waitFor(d, "the widget menu closes", func() (bool, string, bool) {
		_, _, ok := widgetMenu(d, p, win)
		return true, "the widget menu is still open", !ok
	})
}

// desktopMenuRowsOf finds the rows of a menu window from their place, top to bottom.
func desktopMenuRowsOf(d *desktop, w xproto.Window, r image.Rectangle) []image.Rectangle {
	return desktopMenuRowsOfImage(d.Grab(r), r)
}

// desktopMenuRowsOfImage finds the horizontal bands of ink of a menu picture.
func desktopMenuRowsOfImage(img *image.RGBA, r image.Rectangle) []image.Rectangle {
	if img.Rect.Empty() {
		return nil
	}
	var out []image.Rectangle
	lines, err := ocrLines(img, "6")
	if err == nil && len(lines) > 0 {
		for _, l := range lines {
			if strings.TrimSpace(l.Text) != "" {
				out = append(out, l.Rect)
			}
		}
	}
	return out
}

// spec: desktop-widgets/place
func TestDesktopWidgetsSettings(t *testing.T) {
	d := start(t, desktopWidgets("deskred"))
	d.step("Nothing about desktop widgets appears in the settings window.")

	addDesktopWidget(d, "Desk Red", image.Pt(780, 420))
	patch := d.deskColour("red").wait()

	// Settings list through aura-mcp: no option or entry about desktop widgets, their position, size or edit.
	for _, s := range d.settings("") {
		low := strings.ToLower(s.ID + " " + s.Label)
		for _, bad := range []string{"desktop widget", "desktop-widget", "deskprobe", "deskred", "edit"} {
			if strings.Contains(low, bad) {
				d.fail("no setting about desktop widgets or edit mode", s.ID+" "+s.Label)
			}
		}
	}

	// The settings window: its pages and options do not mention desktop widgets.
	d.must(d.With("aura-settings", []string{}, func() error {
		waitFor(d, "the settings window shows text", func() (bool, string, bool) {
			text := settingsText(d)
			return true, text, strings.TrimSpace(text) != ""
		})
		text := settingsText(d)
		low := strings.ToLower(text)
		for _, bad := range []string{"desktop widget", "desktop-widget", "deskred", "edit mode", "resize"} {
			if strings.Contains(low, bad) {
				d.fail("no settings page or option about desktop widgets or edit mode", text)
			}
		}
		return nil
	}))

	// Extra: hover and left click the widget in normal mode; no frame, border, handles or edit bar appears.
	d.stepName, d.limit = "extra: hover and click show no handles and move nothing in the normal mode", 0
	area := patch.Inset(-40)
	before := d.Grab(area)
	p := mid(patch)
	d.Move(p.X, p.Y)
	time.Sleep(500 * time.Millisecond)
	if now := d.Grab(area); pixelsDifferent(before, now) != 0 {
		d.fail("the desktop around the widget unchanged on hover", fmt.Sprintf("%d pixels differ", pixelsDifferent(before, now)))
	}
	d.Click(p.X, p.Y, left)
	time.Sleep(500 * time.Millisecond)
	if now := d.Grab(area); pixelsDifferent(before, now) != 0 {
		d.fail("the desktop around the widget unchanged on a left click", fmt.Sprintf("%d pixels differ", pixelsDifferent(before, now)))
	}
	if got := d.deskColour("red").wait(); got != patch {
		d.fail("the widget stays at "+patch.String(), got.String())
	}
}

// spec: desktop-widgets/place
// spec: desktop-widgets/edit
func TestDesktopWidgetsNoEditCopies(t *testing.T) {
	d := start(t, desktopWidgets("deskgreen"))
	d.step("When the user picks a widget from that list, it appears where the user first right-clicked the desktop.")

	// First copy.
	addDesktopWidget(d, "Desk Green", image.Pt(260, 220))
	first := d.deskColour("green").wait()
	// The widget list still offers the widget after one copy exists; add a second at another place.
	addDesktopWidget(d, "Desk Green", image.Pt(900, 520))
	regs := waitFor(d, "two green desktop widgets", func() ([]image.Rectangle, string, bool) {
		got := d.deskColourRegions("green", 16)
		return got, fmt.Sprint(got), len(got) == 2
	})
	var at1, at2 image.Rectangle
	for _, r := range regs {
		if image.Pt(260, 220).In(r) {
			at1 = r
		}
		if image.Pt(900, 520).In(r) {
			at2 = r
		}
	}
	if at1.Empty() || at2.Empty() {
		d.fail("one copy at each first click point", fmt.Sprint(regs))
	}
	if at1.Overlaps(at2) {
		d.fail("two separate copies", fmt.Sprintf("%v and %v overlap", at1, at2))
	}
	if first.Empty() {
		d.fail("the first copy appeared", "gone")
	}
	medH := at1.Dy()

	d.step("After picking Edit, a left drag anywhere in a widget's rectangle moves it; a right click offers Small, Medium and Large, no Remove; a picked size changes it.")
	// Make one copy small through its edit-mode menu; the other keeps its medium size.
	editEnter(d, at2)
	pickWidgetMenuRow(d, at2, "Small")
	var small image.Rectangle
	waitFor(d, "the second copy becomes smaller", func() (bool, string, bool) {
		small = image.Rectangle{}
		for _, r := range d.deskColourRegions("green", 16) {
			if image.Pt(900, 520).In(r) && r.Dy() < medH {
				small = r
				return true, fmt.Sprint(r), true
			}
		}
		return true, fmt.Sprint(d.deskColourRegions("green", 16)), false
	})
	regs = d.deskColourRegions("green", 16)
	if len(regs) != 2 {
		d.fail("both green copies still there after a size change", fmt.Sprint(regs))
	}
	keptMedium := false
	for _, r := range regs {
		if absDiff(r.Min.X, at1.Min.X) <= 2 && absDiff(r.Min.Y, at1.Min.Y) <= 2 && r.Dy() == medH {
			keptMedium = true
		}
	}
	if !keptMedium {
		d.fail("the other copy stays at "+at1.String()+" with its medium height", fmt.Sprint(regs))
	}

	d.step("When the user clicks a widget's trash icon, that widget is removed.")
	// The small copy is already in edit mode; click its top-left trash icon.
	editClickTrash(d, small)
	waitFor(d, "only the medium copy stays", func() (bool, string, bool) {
		got := d.deskColourRegions("green", 16)
		ok := len(got) == 1 && got[0].Dy() == medH &&
			absDiff(got[0].Min.X, at1.Min.X) <= 2 && absDiff(got[0].Min.Y, at1.Min.Y) <= 2
		return true, fmt.Sprint(got), ok
	})

	// Extra: after a new login the removed copy is still gone and the other is at its saved place and size.
	d.stepName, d.limit = "extra: the removed copy is gone and the other stays after a new login", 0
	d.start()
	waitFor(d, "one green widget after a new login", func() (bool, string, bool) {
		got := d.deskColourRegions("green", 16)
		ok := len(got) == 1 && got[0].Dy() == medH &&
			absDiff(got[0].Min.X, at1.Min.X) <= 2 && absDiff(got[0].Min.Y, at1.Min.Y) <= 2
		return true, fmt.Sprint(got), ok
	})
}
