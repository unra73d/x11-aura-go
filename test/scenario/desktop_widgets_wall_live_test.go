package scenario

import (
	"fmt"
	"image"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
)

// spec: desktop-widgets/wall
func TestDesktopWidgetsWallLive(t *testing.T) {
	d := start(t,
		desktopWidgets("deskred"),
		config("session", "dock = false\npanel = false\nwallpaper = aura-live\ncompositor = xcompmgr\n"),
	)
	d.until("the compositor owns _NET_WM_CM_S0", func() bool {
		r, err := xproto.GetSelectionOwner(d.X.Conn, d.X.Atom("_NET_WM_CM_S0")).Reply()
		return err == nil && r.Owner != 0
	})

	skyArea := image.Rect(60, 60, 420, 300)
	moved := func() bool {
		before := d.Grab(skyArea)
		time.Sleep(time.Second)
		return pixelsDifferent(before, d.Grab(skyArea)) > 0
	}

	// Place a solid-red desktop widget mid-screen through the desktop menu.
	p := image.Pt(568, 328)
	addDesktopWidget(d, "Desk Red", p)
	r := d.deskColour("red").wait()

	d.step("Desktop widgets lie over the moving northern lights and under every window.")
	untilLong(d, 15*time.Second, "the sky moves between two samples a second apart", moved)

	// While the sky animates around it, the widget stays red at the same place above it.
	skyBefore, redBefore := d.Grab(skyArea), d.Grab(r)
	waitFor(d, "the sky moves around the widget", func() (bool, string, bool) {
		return true, "the same picture", pixelsDifferent(skyBefore, d.Grab(skyArea)) > 0
	})
	if rNow, ok := d.deskColourIn("red", r).locate(); !ok || rNow != r {
		d.fail("the widget to stay at "+r.String(), fmt.Sprint(rNow, ok))
	}
	if pixelsDifferent(redBefore, d.Grab(r)) > 0 {
		d.fail("the widget to stay red and unchanged over the moving sky", "its picture changed")
	}

	// An ordinary opaque window covers the widget: it lies over the widget and no red shows over the window.
	win := openPlainWindow(d, "cover", image.Pt(480, 240), image.Pt(400, 320), palette["blue"])
	if !r.In(win.Rect()) {
		win.SetRect(r.Inset(-60))
		waitFor(d, "the covering window covers the widget", func() (bool, string, bool) {
			return true, win.Rect().String(), r.In(win.Rect())
		})
	}
	d.deskColourIn("red", r).isGone()
	at := mid(r)
	c := d.Grab(image.Rect(at.X, at.Y, at.X+1, at.Y+1)).RGBAAt(at.X, at.Y)
	if !colorNear(c, palette["blue"], 16) {
		d.fail("the covering window blue over the widget", fmt.Sprint(c))
	}

	// Moving the window away shows the widget again at the same place.
	win.Move(image.Pt(20, 470))
	d.until("the window is away from the widget", func() bool { return !win.Rect().Overlaps(r) })
	if rAgain, ok := d.deskColourIn("red", r).locate(); !ok || rAgain != r {
		d.fail("the widget visible again at "+r.String(), fmt.Sprint(rAgain, ok))
	}

	d.stepName, d.limit = "extra: after the moving sky restacks itself below (or after switching desktops/show-desktop/activating another window), the widget stays above the moving sky, visible, not buried by the sky restack", 0
	d.patience(8 * time.Second)
	checkAbove := func(what string) {
		d.Helper()
		skySample, redSample := d.Grab(skyArea), d.Grab(r)
		waitFor(d, "the sky moves "+what, func() (bool, string, bool) {
			return true, "the same picture", pixelsDifferent(skySample, d.Grab(skyArea)) > 0
		})
		// The part lowers before raising above the sky; allow a transient frame under load,
		// but require the red patch to settle at the same place and unchanged.
		waitFor(d, "the widget above the sky "+what+" at "+r.String()+" and unchanged", func() (bool, string, bool) {
			if rNow, ok := d.deskColourIn("red", r).locate(); !ok || rNow != r {
				return true, fmt.Sprint(rNow, ok), false
			}
			return true, "its picture changed", pixelsDifferent(redSample, d.Grab(r)) == 0
		})
	}

	// The sky keeps restacking itself below as it moves; activating a window changes the stacking too.
	checkAbove("while it restacks")
	wr := win.Rect()
	d.Click(mid(wr).X, mid(wr).Y, left)
	d.until("the plain window is active", func() bool { return activeWindow(d) == win.win })
	checkAbove("after activating a window")

	// Showing the desktop hides the windows; the widget stays visible over the moving sky.
	visible := func() bool {
		a, err := xproto.GetWindowAttributes(d.X.Conn, win.win).Reply()
		return err == nil && a.MapState == xproto.MapStateViewable
	}
	d.Key("Super", "d")
	d.until("showing the desktop hides the window", func() bool { return !visible() })
	checkAbove("with the desktop shown")
	d.Key("Super", "d")
	d.until("showing the desktop again brings the window back", visible)
	checkAbove("after the window came back")
}
