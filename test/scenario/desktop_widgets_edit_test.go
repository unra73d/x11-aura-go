package scenario

import (
	"fmt"
	"image"
	"strings"
	"testing"
	"time"
)

func waitScreenStable(d *desktop, area image.Rectangle) *image.RGBA {
	d.Helper()
	var stable *image.RGBA
	d.until("the screen is still", func() bool {
		a := d.Grab(area)
		time.Sleep(300 * time.Millisecond)
		b := d.Grab(area)
		if pixelsDifferent(a, b) == 0 {
			stable = b
			return true
		}
		return false
	})
	return stable
}

// cropRGBA copies a part of a picture into a dense picture of that rectangle, so pixel comparisons line up with
// a fresh Grab of the same area.
func cropRGBA(img *image.RGBA, r image.Rectangle) *image.RGBA {
	out := image.NewRGBA(r)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		copy(out.Pix[out.PixOffset(r.Min.X, y):out.PixOffset(r.Min.X, y)+r.Dx()*4],
			img.Pix[img.PixOffset(r.Min.X, y):img.PixOffset(r.Min.X, y)+r.Dx()*4])
	}
	return out
}

func testMenuHasText(d *desktop, r image.Rectangle, want string) bool {
	want = strings.ReplaceAll(norm(want), " ", "")
	for _, t := range menuTextsIn(d, r) {
		if strings.Contains(strings.ReplaceAll(norm(t), " ", ""), want) {
			return true
		}
	}
	return false
}

// spec: desktop-widgets/edit
func TestDesktopWidgetsEdit(t *testing.T) {
	d := start(t, widgets("deskred", "deskblank"), config("session", "dock = false\npanel = false\n"))
	placeWaitCompositor(d)
	screen := screenRect(d)
	topRight := image.Rect(screen.Max.X-180, screen.Min.Y, screen.Max.X, screen.Min.Y+120)

	// Place a solid red user widget and a transparent user widget, both without any controls of their own.
	addDesktopWidget(d, "Desk Red", image.Pt(280, 180))
	red := d.deskColour("red").wait()
	addDesktopWidget(d, widgetTitle(d, "deskblank"), image.Pt(900, 540))
	blankBox := dotsContentBox(d, "blue")
	blankTop := image.Rect(blankBox.Min.X, blankBox.Min.Y, blankBox.Min.X+24, blankBox.Min.Y+24)
	beforeEdit := waitScreenStable(d, screen)
	baseTR := cropRGBA(beforeEdit, topRight)
	baseBlankTop := cropRGBA(beforeEdit, blankTop)

	d.step("In the normal mode, a drag does not move a widget and a right click offers Edit.")
	drag(d, mid(red), mid(red).Add(image.Pt(180, 200)))
	time.Sleep(400 * time.Millisecond)
	if got, ok := d.deskContent("red"); !ok ||
		abs(got.Min.X-red.Min.X) > 2 || abs(got.Min.Y-red.Min.Y) > 2 {
		d.fail("the red widget still at "+red.String()+" after a normal-mode drag", fmt.Sprint(got, ok))
	}
	_, mr := openWidgetPopup(d, red)
	if rows := menuRowBandsIn(d, mr); len(rows) != 1 {
		d.fail("a one-row widget menu in the normal mode", fmt.Sprintf("%d rows in %v", len(rows), mr))
	}
	if !testMenuHasText(d, mr, "Edit") {
		d.fail("the normal-mode widget menu offers Edit", fmt.Sprintf("%q", menuTextsIn(d, mr)))
	}
	closeWidgetPopup(d, red, mr)

	d.step("After picking Edit, a left drag anywhere in a widget's rectangle moves it; a right click offers Small, Medium and Large, no Remove; a picked size changes it.")
	editEnter(d, red)
	delta := image.Pt(180, 220)
	drag(d, mid(red), mid(red).Add(delta))
	red = waitFor(d, "the red widget moves by the drag in edit mode", func() (image.Rectangle, string, bool) {
		r, ok := d.deskContent("red")
		return r, fmt.Sprint(r, ok), ok && abs(r.Min.X-(red.Min.X+delta.X)) <= 2 && abs(r.Min.Y-(red.Min.Y+delta.Y)) <= 2
	})
	_ = red

	_, mr = openWidgetPopup(d, red)
	if rows := menuRowBandsIn(d, mr); len(rows) != 3 {
		d.fail("a three-row size menu in the edit mode", fmt.Sprintf("%d rows in %v", len(rows), mr))
	}
	for _, word := range []string{"Small", "Medium", "Large"} {
		if !testMenuHasText(d, mr, word) {
			d.fail("the edit-mode widget menu offers "+word, fmt.Sprintf("%q", menuTextsIn(d, mr)))
		}
	}
	if testMenuHasText(d, mr, "Remove") {
		d.fail("no Remove in the edit-mode widget menu", fmt.Sprintf("%q", menuTextsIn(d, mr)))
	}
	closeWidgetPopup(d, red, mr)
	oldH := red.Dy()
	pickWidgetMenuRow(d, red, "Small")
	red = waitFor(d, "the red widget becomes smaller at once", func() (image.Rectangle, string, bool) {
		r, ok := d.deskContent("red")
		return r, fmt.Sprint(r, ok), ok && r.Dy() < oldH
	})

	d.step("In edit mode, Aura draws a trash icon at each widget's top-left and × at the top-right of each monitor with widgets, even on a widget with no controls.")
	// The red widget's solid top-left corner now has the Aura-drawn trash icon over it.
	redTop := d.Grab(image.Rect(red.Min.X, red.Min.Y, red.Min.X+24, red.Min.Y+24))
	notRed := 0
	for y := redTop.Rect.Min.Y; y < redTop.Rect.Max.Y; y++ {
		for x := redTop.Rect.Min.X; x < redTop.Rect.Max.X; x++ {
			if !colorNear(redTop.RGBAAt(x, y), palette["red"], 16) {
				notRed++
			}
		}
	}
	if notRed < 20 {
		d.fail("the trash icon drawn over the red widget's top-left", fmt.Sprintf("%d non-red pixels", notRed))
	}
	// The transparent user widget also gets the trash icon in its top-left corner.
	if diff := pixelsDifferent(baseBlankTop, d.Grab(blankTop)); diff <= 10 {
		d.fail("the trash icon drawn on the transparent widget without controls", fmt.Sprintf("%d pixels differ from normal", diff))
	}
	// One cross appears at the monitor's top-right, where the normal desktop had only wallpaper.
	cross := diffBox(baseTR, d.Grab(topRight))
	if cross.Empty() || cross.Dx() < 4 || cross.Dy() < 4 {
		d.fail("a cross at the monitor's top-right in edit mode", cross.String())
	}
	crossPoint := mid(cross)

	d.step("When the user clicks a widget's trash icon, that widget is removed.")
	editClickTrash(d, red)
	d.deskColour("red").isGone()
	gotBlank := dotsContentBox(d, "blue")
	if abs(gotBlank.Min.X-blankBox.Min.X) > 2 || abs(gotBlank.Min.Y-blankBox.Min.Y) > 2 {
		d.fail("the other widget stays at "+blankBox.String()+" after the trash click", gotBlank.String())
	}
	cross = diffBox(baseTR, d.Grab(topRight))
	if cross.Empty() {
		d.fail("the cross stays while the monitor still has a widget", "no cross pixels")
	}
	// The remaining widget still has its trash icon.
	if diff := pixelsDifferent(baseBlankTop, d.Grab(blankTop)); diff <= 10 {
		d.fail("the remaining widget keeps its trash icon", fmt.Sprintf("%d pixels differ", diff))
	}

	d.step("When the user clicks ×, the edit mode ends and the trash and × icons disappear.")
	crossPoint = mid(cross)
	d.Click(crossPoint.X, crossPoint.Y, left)
	waitFor(d, "the cross disappears after clicking it", func() (bool, string, bool) {
		tr := d.Grab(topRight)
		diff := pixelsDifferent(baseTR, tr)
		return true, fmt.Sprintf("%d pixels differ from the normal top-right", diff), diff == 0
	})
	waitFor(d, "the trash icon disappears after leaving edit mode", func() (bool, string, bool) {
		diff := pixelsDifferent(baseBlankTop, d.Grab(blankTop))
		return true, fmt.Sprintf("%d pixels differ from normal", diff), diff == 0
	})
	// Back in normal mode the widget menu has one row again.
	_, mr = openWidgetPopup(d, blankBox)
	if rows := menuRowBandsIn(d, mr); len(rows) != 1 {
		d.fail("a one-row normal widget menu after leaving edit mode", fmt.Sprintf("%d rows in %v", len(rows), mr))
	}
	closeWidgetPopup(d, blankBox, mr)

	d.step("After a reload or a new login, the edit mode is off.")
	// Reload while edit mode is active.
	editEnter(d, blankBox)
	waitFor(d, "the cross shows in edit mode before reload", func() (bool, string, bool) {
		diff := diffBox(baseTR, d.Grab(topRight))
		return true, fmt.Sprint(diff), !diff.Empty()
	})
	reload(d)
	d.patience(8 * time.Second)
	waitFor(d, "the blank widget is back after reload", func() (bool, string, bool) {
		got := dotsBox(d.deskColourRegions("blue", 16))
		return true, fmt.Sprint(got), abs(got.Min.X-blankBox.Min.X) <= 2 && abs(got.Min.Y-blankBox.Min.Y) <= 2
	})
	waitFor(d, "reload turns edit mode off", func() (bool, string, bool) {
		tr := d.Grab(topRight)
		bt := d.Grab(blankTop)
		diffTR := pixelsDifferent(baseTR, tr)
		diffBT := pixelsDifferent(baseBlankTop, bt)
		return true, fmt.Sprintf("%d top-right pixels and %d top-left pixels differ", diffTR, diffBT), diffTR == 0 && diffBT == 0
	})
	d.patience(0)

	// A new login while edit mode is active also turns it off.
	editEnter(d, blankBox)
	waitFor(d, "the cross shows in edit mode before a new login", func() (bool, string, bool) {
		diff := diffBox(baseTR, d.Grab(topRight))
		return true, fmt.Sprint(diff), !diff.Empty()
	})
	d.stop()
	d.start()
	placeWaitCompositor(d)
	d.patience(8 * time.Second)
	waitFor(d, "the blank widget is back after a new login", func() (bool, string, bool) {
		got := dotsBox(d.deskColourRegions("blue", 16))
		return true, fmt.Sprint(got), abs(got.Min.X-blankBox.Min.X) <= 2 && abs(got.Min.Y-blankBox.Min.Y) <= 2
	})
	waitFor(d, "a new login turns edit mode off", func() (bool, string, bool) {
		tr := d.Grab(topRight)
		bt := d.Grab(blankTop)
		diffTR := pixelsDifferent(baseTR, tr)
		diffBT := pixelsDifferent(baseBlankTop, bt)
		return true, fmt.Sprintf("%d top-right pixels and %d top-left pixels differ", diffTR, diffBT), diffTR == 0 && diffBT == 0
	})
	_, mr = openWidgetPopup(d, blankBox)
	if rows := menuRowBandsIn(d, mr); len(rows) != 1 {
		d.fail("a one-row normal widget menu after a new login", fmt.Sprintf("%d rows in %v", len(rows), mr))
	}
	closeWidgetPopup(d, blankBox, mr)
	d.patience(0)

	// Extra: a widget dragged over the monitor's top-right corner does not hide the cross; clicking the cross
	// still leaves edit mode, and normal mode drags nothing.
	d.stepName, d.limit = "extra: a widget covering the top-right corner does not hide the cross", 0
	addDesktopWidget(d, "Desk Red", image.Pt(280, 300))
	red2 := d.deskColour("red").wait()
	baseTRNormal := d.Grab(topRight)
	editEnter(d, red2)
	crossNow := waitFor(d, "the cross at the monitor's top-right in edit mode", func() (image.Rectangle, string, bool) {
		c := diffBox(baseTRNormal, d.Grab(topRight))
		return c, fmt.Sprint(c), !c.Empty()
	})
	crossPoint = mid(crossNow)
	target := image.Pt(screen.Max.X-red2.Dx(), screen.Min.Y)
	drag(d, mid(red2), mid(red2).Add(target.Sub(red2.Min)))
	redMoved := waitFor(d, "the red widget at the top-right corner under the cross", func() (image.Rectangle, string, bool) {
		r, ok := d.deskContent("red")
		return r, fmt.Sprint(r, ok), ok && abs(r.Min.X-target.X) <= 4 && abs(r.Min.Y-target.Y) <= 4
	})
	if !crossPoint.In(redMoved) {
		d.fail(fmt.Sprintf("the widget %v covering the cross at %v", redMoved, crossPoint), "not covered")
	}
	nonRed := func(r image.Rectangle) int {
		img := d.Grab(r)
		n := 0
		for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
			for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
				if !colorNear(img.RGBAAt(x, y), palette["red"], 16) {
					n++
				}
			}
		}
		return n
	}
	crossArea := image.Rect(crossPoint.X-16, crossPoint.Y-16, crossPoint.X+16, crossPoint.Y+16).Intersect(screen)
	if n := nonRed(crossArea); n < 10 {
		d.fail("the cross drawn above the widget at the corner", fmt.Sprintf("%d non-red pixels in %v", n, crossArea))
	}
	d.Click(crossPoint.X, crossPoint.Y, left)
	waitFor(d, "the cross above the widget leaves edit mode when clicked", func() (bool, string, bool) {
		n := nonRed(crossArea)
		return true, fmt.Sprintf("%d non-red pixels in %v", n, crossArea), n < 5
	})
	redAfter, ok := d.deskContent("red")
	if !ok {
		d.fail("the red widget stays after leaving edit mode", "gone")
	}
	topLeftRed := image.Rect(redAfter.Min.X, redAfter.Min.Y, redAfter.Min.X+24, redAfter.Min.Y+24)
	waitFor(d, "the trash icon disappears from the moved widget", func() (bool, string, bool) {
		n := nonRed(topLeftRed)
		return true, fmt.Sprintf("%d non-red pixels in %v", n, topLeftRed), n < 5
	})
	redAfter, _ = d.deskContent("red")
	_, mr = openWidgetPopup(d, redAfter)
	if rows := menuRowBandsIn(d, mr); len(rows) != 1 {
		d.fail("a one-row normal widget menu on the widget over the corner", fmt.Sprintf("%d rows in %v", len(rows), mr))
	}
	closeWidgetPopup(d, redAfter, mr)
	drag(d, mid(redAfter), mid(redAfter).Add(image.Pt(-160, 180)))
	time.Sleep(400 * time.Millisecond)
	if got, ok := d.deskContent("red"); !ok || abs(got.Min.X-redAfter.Min.X) > 2 || abs(got.Min.Y-redAfter.Min.Y) > 2 {
		d.fail("the widget stays at "+redAfter.String()+" in normal mode after leaving edit", fmt.Sprint(got, ok))
	}
}
