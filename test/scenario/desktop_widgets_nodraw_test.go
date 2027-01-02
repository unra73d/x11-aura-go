package scenario

import (
	"fmt"
	"image"
	"image/color"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
)

// spec: desktop-widgets/updates
func TestDesktopWidgetsNoDraw(t *testing.T) {
	d := start(t, widgets("deskredraw", "deskvalue"), config("session", "dock = false\npanel = false\n"))
	d.until("the compositor runs", func() bool {
		r, err := xproto.GetSelectionOwner(d.X.Conn, d.X.Atom("_NET_WM_CM_S0")).Reply()
		return err == nil && r.Owner != 0
	})
	d.Move(5, 5)

	d.step("When the time or a value does not change, the widget does not draw again.")
	beforeClock := d.Grab(screenRect(d))
	clockAt := image.Pt(260, 180)
	addDesktopWidget(d, "Desktop Clock", clockAt)
	waitFor(d, "the desktop clock draws", func() (bool, string, bool) {
		n := pixelsDifferent(beforeClock, d.Grab(screenRect(d)))
		return true, fmt.Sprintf("%d pixels changed", n), n > 0
	})
	clockWin := deskWidgetWindow(d, image.Rect(clockAt.X+1, clockAt.Y+1, clockAt.X+2, clockAt.Y+2))

	redrawAt := image.Pt(760, 420)
	addDesktopWidget(d, "Desk Redraw", redrawAt)
	purple := d.deskColour("purple").wait()
	redrawWin := deskWidgetWindow(d, image.Rect(mid(purple).X, mid(purple).Y, mid(purple).X+1, mid(purple).Y+1))

	clockWatch := watchDamage(d, clockWin)
	redrawWatch := watchDamage(d, redrawWin)
	d.Move(5, 5)
	untilLong(d, 70*time.Second, "a moment away from a minute boundary", func() bool {
		return time.Now().Second() < 48
	})
	clockWatch.settle()
	redrawWatch.reset()
	nodrawExpectQuiet(d, []*damageWatcher{clockWatch, redrawWatch}, screenRect(d), "on the desktop")
	clockWatch.stop()
	redrawWatch.stop()

	d.step("When opaque windows cover a widget completely, the widget does not draw.")
	d.file("deskvalue").set("red")
	valueAt := image.Pt(320, 440)
	addDesktopWidget(d, "Desk Value", valueAt)
	red := d.deskColour("red").wait()
	valueWin := deskWidgetWindow(d, image.Rect(mid(red).X, mid(red).Y, mid(red).X+1, mid(red).Y+1))

	cover := openPlainWindow(d, "cover", image.Pt(red.Min.X-60, red.Min.Y-80),
		image.Pt(red.Dx()+120, red.Dy()+160), color.RGBA{0x30, 0x30, 0x30, 0xff})
	cover.Move(image.Pt(red.Min.X-60, red.Min.Y-80))
	waitFor(d, "the covering window covers the widget", func() (bool, string, bool) {
		r := cover.Rect()
		return true, r.String(), red.In(r)
	})
	d.deskColour("red").isGone()

	valueWatch := watchDamage(d, valueWin)
	valueWatch.settle()
	coverArea := cover.Rect()
	coverShot := d.Grab(coverArea)
	d.file("deskvalue").set("green")
	end := time.Now().Add(3 * time.Second)
	for {
		if n := valueWatch.count(); n != 0 {
			d.fail("no draw or damage while covered", fmt.Sprintf("%d damage events", n))
		}
		if n := pixelsDifferent(coverShot, d.Grab(coverArea)); n != 0 {
			d.fail("the covering window unchanged", fmt.Sprintf("%d pixels changed", n))
		}
		if !time.Now().Before(end) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	valueWatch.stop()

	// Extra: after the covering window moves away, the widget shows the value that changed while covered.
	d.stepName = "uncovering shows the value changed while covered"
	cover.Move(image.Pt(900, 300))
	waitFor(d, "the covering window moves away", func() (bool, string, bool) {
		r := cover.Rect()
		return true, r.String(), !r.Overlaps(red)
	})
	d.patience(5 * time.Second)
	green := d.deskColour("green").wait()
	d.patience(0)
	if abs(green.Min.X-red.Min.X) > 2 || abs(green.Min.Y-red.Min.Y) > 2 ||
		abs(green.Max.X-red.Max.X) > 2 || abs(green.Max.Y-red.Max.Y) > 2 {
		d.fail(fmt.Sprintf("the green widget at %v, where the red one was", red), green.String())
	}
	d.deskColour("red").isGone()
	cover.Close()
	waitFor(d, "the opaque covering window is gone", func() (bool, string, bool) {
		a, err := xproto.GetWindowAttributes(d.X.Conn, cover.win).Reply()
		if err != nil {
			return true, err.Error(), true
		}
		return true, fmt.Sprint(a.MapState), a.MapState != xproto.MapStateViewable
	})

	d.step("When only translucent windows cover a widget, it still updates.")
	d.patience(8 * time.Second)
	transWatch := watchDamage(d, valueWin)
	coverAt := image.Pt(red.Min.X-60, red.Min.Y-80)
	coverSize := image.Pt(red.Dx()+120, red.Dy()+160)

	argb := openARGBWindow(d, "translucent argb", coverAt, coverSize, color.RGBA{R: 0x30, G: 0x60, B: 0xc0, A: 0x80})
	argb.Move(coverAt)
	waitFor(d, "the ARGB window covers the widget", func() (bool, string, bool) {
		r := argb.Rect()
		return true, r.String(), red.In(r)
	})
	transWatch.settle()
	beforeARGB := d.Grab(red.Inset(-4))
	d.file("deskvalue").set("red")
	waitFor(d, "the widget under the ARGB window draws its new value", func() (bool, string, bool) {
		n := transWatch.count()
		diff := pixelsDifferent(beforeARGB, d.Grab(red.Inset(-4)))
		return true, fmt.Sprintf("%d damage events, %d pixels changed", n, diff), n > 0 && diff > 0
	})
	argb.Close()
	waitFor(d, "the ARGB window is gone", func() (bool, string, bool) {
		a, err := xproto.GetWindowAttributes(d.X.Conn, argb.win).Reply()
		if err != nil {
			return true, err.Error(), true
		}
		return true, fmt.Sprint(a.MapState), a.MapState != xproto.MapStateViewable
	})
	redNow := d.deskColour("red").wait()
	if abs(redNow.Min.X-red.Min.X) > 2 || abs(redNow.Min.Y-red.Min.Y) > 2 {
		d.fail(fmt.Sprintf("the widget back at %v showing red", red), redNow.String())
	}

	op := openOpacityWindow(d, "translucent opacity", coverAt, coverSize,
		color.RGBA{R: 0x30, G: 0x30, B: 0x30, A: 0xff}, 0x7fffffff)
	op.Move(coverAt)
	waitFor(d, "the opacity window covers the widget", func() (bool, string, bool) {
		r := op.Rect()
		return true, r.String(), red.In(r)
	})
	transWatch.settle()
	d.file("deskvalue").set("green")
	waitFor(d, "the widget under the opacity window draws its new value", func() (bool, string, bool) {
		n := transWatch.count()
		return true, fmt.Sprintf("%d damage events", n), n > 0
	})
	op.Close()
	waitFor(d, "the opacity window is gone", func() (bool, string, bool) {
		a, err := xproto.GetWindowAttributes(d.X.Conn, op.win).Reply()
		if err != nil {
			return true, err.Error(), true
		}
		return true, fmt.Sprint(a.MapState), a.MapState != xproto.MapStateViewable
	})
	greenNow := d.deskColour("green").wait()
	if abs(greenNow.Min.X-red.Min.X) > 2 || abs(greenNow.Min.Y-red.Min.Y) > 2 {
		d.fail(fmt.Sprintf("the widget back at %v showing green", red), greenNow.String())
	}
	transWatch.stop()
	d.patience(0)
}

// nodrawExpectQuiet waits three seconds while the watchers see no damage and the area keeps its pixels.
func nodrawExpectQuiet(d *desktop, watchers []*damageWatcher, area image.Rectangle, what string) {
	d.Helper()
	shot := d.Grab(area)
	end := time.Now().Add(3 * time.Second)
	for {
		for _, w := range watchers {
			if n := w.count(); n != 0 {
				d.fail("no draw or damage "+what, fmt.Sprintf("%d damage events", n))
			}
		}
		if n := pixelsDifferent(shot, d.Grab(area)); n != 0 {
			d.fail("no pixel change "+what, fmt.Sprintf("%d pixels changed", n))
		}
		if !time.Now().Before(end) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}
