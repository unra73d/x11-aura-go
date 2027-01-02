package scenario

import (
	"fmt"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
)

// lockedNear tells whether two rectangles are within tol pixels.
func lockedNear(a, b image.Rectangle, tol int) bool {
	abs := func(x int) int {
		if x < 0 {
			return -x
		}
		return x
	}
	return abs(a.Min.X-b.Min.X) <= tol && abs(a.Min.Y-b.Min.Y) <= tol &&
		abs(a.Max.X-b.Max.X) <= tol && abs(a.Max.Y-b.Max.Y) <= tol
}

// spec: desktop-widgets/updates
func TestDesktopWidgetsLocked(t *testing.T) {
	d := start(t,
		desktopWidgets("deskvalue"),
		battery(),
		config("session", "dock = false\npanel = false\nwallpaper_color = #203040\n"),
	)
	d.until("the compositor owns _NET_WM_CM_S0", func() bool {
		r, err := xproto.GetSelectionOwner(d.X.Conn, d.X.Atom("_NET_WM_CM_S0")).Reply()
		return err == nil && r.Owner != 0
	})
	value := d.file("deskvalue")
	value.set("red")
	draws := d.file("deskvalue.log")
	capacity := d.file("battery/BAT0/capacity")

	p := image.Pt(360, 320)
	addDesktopWidget(d, "Desk Value", p)
	redRect := d.deskColour("red").wait()
	area := redRect.Inset(-8)
	watch := watchWidgetDamage(d, redRect)

	// The watcher sees a draw while the widget is visible, so a zero count later proves no draw.
	waitFor(d, "the widget logs its draws while visible", func() (bool, string, bool) {
		n := strings.Count(draws.text(), "draw")
		return true, fmt.Sprintf("%d draws", n), n >= 2
	})
	watch.settle()
	value.set("green")
	firstGreen := d.deskColourIn("green", area).wait()
	if !lockedNear(firstGreen, redRect, 2) {
		d.fail("the widget at "+redRect.String()+" after a value change while visible", firstGreen.String())
	}
	watch.wait(1)
	value.set("red")
	d.deskColourIn("red", area).wait()

	d.step("When the screen is locked or off, the widget does not draw.")
	d.patience(8 * time.Second)

	// Part 1: the screen is locked.
	stopLocker := startFakeLocker(d)
	waitSessionLocked(d, true)
	time.Sleep(2500 * time.Millisecond) // the part checks lock on a two-second timer
	watch.settle()
	draws.set("")
	before := d.Grab(redRect)
	value.set("green")
	capacity.set("20")
	time.Sleep(3 * time.Second)
	if n := watch.count(); n != 0 {
		d.fail("zero damage events from the widget while locked", fmt.Sprint(n))
	}
	if pixelsDifferent(before, d.Grab(redRect)) != 0 {
		d.fail("the widget's picture unchanged while locked", "its pixels changed")
	}
	if _, ok := d.deskColourIn("green", area).locate(); ok {
		d.fail("no green drawn while locked", "a green patch is visible")
	}
	if got := strings.TrimSpace(draws.text()); got != "" {
		d.fail("no draw logged while locked (the widget's timers stay paused)", fmt.Sprintf("draw log: %q", got))
	}
	stopLocker()
	waitSessionLocked(d, false)
	green := d.deskColourIn("green", area).wait()
	if !lockedNear(green, redRect, 2) {
		d.fail("the widget at "+redRect.String()+" showing the current value green after unlock", green.String())
	}
	d.deskColourIn("red", area).isGone()
	waitFor(d, "the widget draws again after unlock", func() (bool, string, bool) {
		n := strings.Count(draws.text(), "draw")
		return true, fmt.Sprintf("%d draws", n), n > 0
	})

	// Part 2: the screen is off.
	forceDPMS(d, false)
	time.Sleep(2500 * time.Millisecond) // the part checks DPMS on a two-second timer
	watch.settle()
	draws.set("")
	before = d.Grab(redRect)
	value.set("red")
	capacity.set("50")
	time.Sleep(3 * time.Second)
	if n := watch.count(); n != 0 {
		d.fail("zero damage events from the widget while the screen is off", fmt.Sprint(n))
	}
	if pixelsDifferent(before, d.Grab(redRect)) != 0 {
		d.fail("the widget's picture unchanged while the screen is off", "its pixels changed")
	}
	if _, ok := d.deskColourIn("red", area).locate(); ok {
		d.fail("no red drawn while the screen is off", "a red patch is visible")
	}
	if got := strings.TrimSpace(draws.text()); got != "" {
		d.fail("no draw logged while the screen is off (the widget's timers stay paused)", fmt.Sprintf("draw log: %q", got))
	}
	forceDPMS(d, true)
	red := d.deskColourIn("red", area).wait()
	if !lockedNear(red, redRect, 2) {
		d.fail("the widget at "+redRect.String()+" showing the current value red after the screen is on", red.String())
	}
	d.deskColourIn("green", area).isGone()
	waitFor(d, "the widget draws again after the screen is on", func() (bool, string, bool) {
		n := strings.Count(draws.text(), "draw")
		return true, fmt.Sprintf("%d draws", n), n > 0
	})

	// Extra: a value changed while locked or off shows after unlock or on, and the widget updates again.
	d.stepName, d.limit = "extra: value changes while locked or off; after unlock or on the widget shows the current value and resumes updating", 0
	d.patience(8 * time.Second)

	stopLocker2 := startFakeLocker(d)
	waitSessionLocked(d, true)
	time.Sleep(2500 * time.Millisecond)
	watch.settle()
	draws.set("")
	value.set("green")
	time.Sleep(1500 * time.Millisecond)
	if n := watch.count(); n != 0 {
		d.fail("zero damage events from the widget while locked again", fmt.Sprint(n))
	}
	if got := strings.TrimSpace(draws.text()); got != "" {
		d.fail("no draw logged while locked again", fmt.Sprintf("draw log: %q", got))
	}
	stopLocker2()
	waitSessionLocked(d, false)
	green = d.deskColourIn("green", area).wait()
	if !lockedNear(green, redRect, 2) {
		d.fail("the widget at "+redRect.String()+" showing the current value green after unlock", green.String())
	}
	value.set("red")
	red = d.deskColourIn("red", area).wait()
	if !lockedNear(red, redRect, 2) {
		d.fail("the widget updating again to red after unlock at "+redRect.String(), red.String())
	}

	forceDPMS(d, false)
	time.Sleep(2500 * time.Millisecond)
	watch.settle()
	draws.set("")
	value.set("green")
	time.Sleep(1500 * time.Millisecond)
	if n := watch.count(); n != 0 {
		d.fail("zero damage events from the widget while the screen is off again", fmt.Sprint(n))
	}
	if got := strings.TrimSpace(draws.text()); got != "" {
		d.fail("no draw logged while the screen is off again", fmt.Sprintf("draw log: %q", got))
	}
	forceDPMS(d, true)
	green = d.deskColourIn("green", area).wait()
	if !lockedNear(green, redRect, 2) {
		d.fail("the widget at "+redRect.String()+" showing the current value green after the screen is on", green.String())
	}
	value.set("red")
	red = d.deskColourIn("red", area).wait()
	if !lockedNear(red, redRect, 2) {
		d.fail("the widget updating again to red after the screen is on at "+redRect.String(), red.String())
	}
}
