package scenario

import (
	"fmt"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
)

// filesComposited waits until a compositor owns _NET_WM_CM_S0.
func filesComposited(d *desktop) {
	d.Helper()
	d.until("the compositor owns _NET_WM_CM_S0", func() bool {
		r, err := xproto.GetSelectionOwner(d.X.Conn, d.X.Atom("_NET_WM_CM_S0")).Reply()
		return err == nil && r.Owner != 0
	})
}

// filesRectNear tells whether two rectangles are within tol pixels.
func filesRectNear(a, b image.Rectangle, tol int) bool {
	abs := func(x int) int {
		if x < 0 {
			return -x
		}
		return x
	}
	return abs(a.Min.X-b.Min.X) <= tol && abs(a.Min.Y-b.Min.Y) <= tol &&
		abs(a.Max.X-b.Max.X) <= tol && abs(a.Max.Y-b.Max.Y) <= tol
}

// filesMenuLabels read the lines of the visible desktop menu, normalised to letters and digits only.
func filesMenuLabels(d *desktop) []string {
	var out []string
	for _, l := range desktopMenuLines(d) {
		out = append(out, strings.ReplaceAll(norm(l.Text), " ", ""))
	}
	return out
}

func filesLabelHas(labels []string, want string) bool {
	want = strings.ReplaceAll(norm(want), " ", "")
	for _, l := range labels {
		if strings.Contains(l, want) {
			return true
		}
	}
	return false
}

// spec: widgets/files
func TestWidgetsFilesDesktop(t *testing.T) {
	d := start(t, panel("left", "clock"), widgets("probe", "deskprobe"))
	filesComposited(d)
	bar := d.bar("panel")
	deskProbe := widgetTitle(d, "deskprobe")
	deskRed := widgetTitle(d, "deskred")
	probe := widgetTitle(d, "probe")

	d.step("When a file is in the folder for widgets, the user can put its widget where it lives; without a mark it lives in a bar, and the settings window offers it.")
	// The settings window offers the unmarked bar widget, not the desktop one, and adding it puts it in the panel.
	d.must(d.With("aura-settings", []string{"-page", "Panel"}, func() error {
		d.word("Add a widget").clickAt(0.9, 0.5) // its line may begin with a page name on the left
		d.text(probe).isThere()
		d.text(deskProbe).isGone()
		d.text(probe).click()
		d.cfg("panel").has("left = probe")
		bar.colour("red").isThere()
		return nil
	}))

	// The Add widget list offers the desktop widget and the built-ins, not the bar widget.
	p := image.Pt(700, 360)
	openAddWidgetList(d, p)
	var widgetMenuCount int
	waitFor(d, "the Add widget list shows the desktop widgets", func() (bool, string, bool) {
		labels := filesMenuLabels(d)
		rows := desktopMenuRows(d)
		widgetMenuCount = len(rows)
		ok := filesLabelHas(labels, deskProbe) && len(rows) >= 3
		return true, fmt.Sprintf("labels %v, %d rows", labels, len(rows)), ok
	})
	if labels := filesMenuLabels(d); filesLabelHas(labels, probe) {
		d.fail("no bar widget in the Add widget list", fmt.Sprint(labels))
	}
	closeDesktopMenu(d)

	// Picking it places the green desktop widget on the desktop.
	addDesktopWidget(d, deskProbe, p)
	green := d.deskColourIn("green", image.Rect(p.X-4, p.Y-4, p.X+200, p.Y+200)).wait()
	off := green.Min.Sub(p)
	if off.X < -4 || off.X > 4 || off.Y < -4 || off.Y > 4 {
		d.fail(fmt.Sprintf("the green widget at %v", p), green.String())
	}

	// Extra: a user file with the name of a built-in desktop widget replaces it on the desktop.
	d.stepName, d.limit = "extra: a user file replaces a built-in desktop widget on the desktop", 0
	d.patience(8 * time.Second)
	statusAt := image.Pt(180, 380)
	statusArea := image.Rect(statusAt.X-10, statusAt.Y-10, statusAt.X+400, statusAt.Y+180)
	addDesktopWidget(d, "Status", statusAt)
	accent := d.deskColourIn("accent", statusArea).wait()

	body, err := widgetFiles.ReadFile("widgets/deskred.lua")
	d.must(err)
	d.cfg("widgets/status.lua").set(string(body))
	reload(d)
	red := d.deskColourIn("red", statusArea).wait()
	if absDiff(red.Min.X, statusAt.X) > 4 || absDiff(red.Min.Y, statusAt.Y) > 4 {
		d.fail(fmt.Sprintf("the user's red drawing at %v", statusAt), red.String())
	}
	if absDiff(red.Dx(), green.Dx()) > 2 || absDiff(red.Dy(), green.Dy()) > 2 {
		d.fail(fmt.Sprintf("the replaced widget with the user file's size %dx%d", green.Dx(), green.Dy()), red.String())
	}
	d.deskColourIn("accent", accent.Inset(-4)).isGone()

	// The Add widget list shows the user's file instead of the built-in, with no duplicate.
	openAddWidgetList(d, image.Pt(980, 650))
	waitFor(d, "the Add widget list shows the replacing widget and the other desktop widgets", func() (bool, string, bool) {
		labels := filesMenuLabels(d)
		rows := desktopMenuRows(d)
		ok := filesLabelHas(labels, deskRed) && filesLabelHas(labels, deskProbe) && len(rows) == widgetMenuCount
		return true, fmt.Sprintf("labels %v, %d rows (before %d)", labels, len(rows), widgetMenuCount), ok
	})
	closeDesktopMenu(d)

	// After a new login the user's file still replaces the built-in at the same place.
	d.start()
	filesComposited(d)
	redAgain := d.deskColourIn("red", statusArea).wait()
	if !filesRectNear(redAgain, red, 3) {
		d.fail("the user's red drawing back at "+red.String(), redAgain.String())
	}
}

// spec: widgets/files
func TestWidgetsFilesReload(t *testing.T) {
	d := start(t, panel("left", "red"), widgets("red", "deskred"))
	filesComposited(d)
	bar := d.bar("panel")
	p := image.Pt(700, 360)
	addDesktopWidget(d, "Desk Red", p)
	barRed := bar.colour("red").wait()
	deskRed := d.deskColour("red").wait()

	d.step("When the file changes, the bars and the desktop show the new widget after a reload, without a new login.")
	d.cfg("widgets/red.lua").replace("#ff0000", "#00c0c0")
	d.cfg("widgets/deskred.lua").replace("#ff0000", "#00c0c0")
	reload(d)

	barCyan := bar.colour("cyan").wait()
	bar.colour("red").isGone()
	deskCyan := d.deskColour("cyan").wait()
	d.deskColour("red").isGone()
	if !filesRectNear(barCyan, barRed, 2) {
		d.fail("the cyan bar widget at "+barRed.String(), barCyan.String())
	}
	if !filesRectNear(deskCyan, deskRed, 2) {
		d.fail("the cyan desktop widget at "+deskRed.String(), deskCyan.String())
	}
}
