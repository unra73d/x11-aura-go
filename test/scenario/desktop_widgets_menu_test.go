package scenario

import (
	"fmt"
	"image"
	"testing"
)

// spec: desktop-widgets/edit
func TestDesktopWidgetsMenu(t *testing.T) {
	d := start(t, widgets("deskred", "deskblank"), config("session", "dock = false\npanel = false\n"))
	screen := screenRect(d)
	wallpaper := waitScreenStable(d, screen)

	redAt := image.Pt(220, 200)
	addDesktopWidget(d, "Desk Red", redAt)
	red := d.deskColour("red").wait()
	if !redAt.In(red) {
		d.fail(fmt.Sprintf("a widget at the first click %v", redAt), red.String())
	}
	blankAt := image.Pt(900, 520)
	addDesktopWidget(d, "Desk Blank", blankAt)
	blankBox := dotsContentBox(d, "blue")

	// Extra: in normal mode a right click on a blank spot of the transparent widget opens the widget menu;
	// outside the widget opens the desktop menu.
	_, mr := openWidgetPopup(d, blankBox)
	if rows := menuRowBandsIn(d, mr); len(rows) != 1 {
		d.fail("a one-row widget menu from the transparent widget's blank spot", fmt.Sprintf("%d rows in %v", len(rows), mr))
	}
	closeWidgetPopup(d, blankBox, mr)
	if r := openDesktopMenu(d, image.Pt(600, 700)); r.Empty() {
		d.fail("the desktop menu outside the widget rectangle", "no menu")
	}
	if rows := menuRowBandsIn(d, desktopMenuRectOrZero(d)); len(rows) < 2 {
		d.fail("the desktop menu with its entries outside the widget", fmt.Sprintf("%d rows", len(rows)))
	}
	closeDesktopMenu(d)

	// Enter edit mode from the red widget; the edit menu of a widget has only the three sizes.
	editEnter(d, red)

	d.step("After picking Edit, a left drag anywhere in a widget's rectangle moves it; a right click offers Small, Medium and Large, no Remove; a picked size changes it.")
	// The red widget's edit menu has only the three sizes, worded Small, Medium and Large.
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
	// The transparent widget's blank spot opens the edit menu too.
	_, mr = openWidgetPopup(d, blankBox)
	if rows := menuRowBandsIn(d, mr); len(rows) != 3 {
		d.fail("a three-row edit-mode widget menu from the transparent widget", fmt.Sprintf("%d rows in %v", len(rows), mr))
	}
	closeWidgetPopup(d, blankBox, mr)

	extent := red
	pad := 0
	pickSize := func(label string) image.Rectangle {
		d.Helper()
		before, ok := d.deskContent("red")
		if !ok {
			d.fail("the red widget before picking "+label, "none")
		}
		pickWidgetMenuRow(d, before, label)
		got := waitFor(d, fmt.Sprintf("the red widget changes at once for %s", label), func() (image.Rectangle, string, bool) {
			r, ok := d.deskContent("red")
			if !ok {
				return image.Rectangle{}, "no red patch", false
			}
			return r, fmt.Sprint(r), r.Dy() != before.Dy()
		})
		// The soft shadow needs padding outside the red content.
		win := deskWidgetWindow(d, got)
		wr := d.Rect(win)
		if wr.Min.X >= got.Min.X || wr.Min.Y >= got.Min.Y || wr.Max.X <= got.Max.X || wr.Max.Y <= got.Max.Y {
			d.fail(fmt.Sprintf("the window %v with shadow padding outside the red content %v", wr, got), wr.String())
		}
		pad = max(pad, got.Min.X-wr.Min.X, got.Min.Y-wr.Min.Y, wr.Max.X-got.Max.X, wr.Max.Y-got.Max.Y)
		extent = extent.Union(got)
		return got
	}
	small := pickSize("Small")
	large := pickSize("Large")
	medium := pickSize("Medium")
	if !(small.Dy() < medium.Dy() && medium.Dy() < large.Dy() &&
		small.Dx() < medium.Dx() && medium.Dx() < large.Dx()) {
		d.fail("small < medium < large in height and width",
			fmt.Sprintf("small %v, medium %v, large %v", small, medium, large))
	}
	if abs(medium.Dy()-red.Dy()) > 2 || abs(medium.Dx()-red.Dx()) > 2 {
		d.fail(fmt.Sprintf("the default widget at the medium (middle) size %dx%d", medium.Dx(), medium.Dy()),
			fmt.Sprintf("%dx%d", red.Dx(), red.Dy()))
	}

	// Extra: removing the red widget in edit mode leaves only wallpaper where it was, no ghost pixels.
	editClickTrash(d, medium)
	d.deskColour("red").isGone()
	area := extent.Inset(-(pad + 8)).Intersect(screen)
	baseWall := cropRGBA(wallpaper, area)
	waitFor(d, "only the wallpaper where the red widget was, no ghost pixels", func() (bool, string, bool) {
		now := d.Grab(area)
		diff := pixelsDifferent(baseWall, now)
		return true, fmt.Sprintf("%d pixels differ", diff), diff == 0
	})
}

func desktopMenuRectOrZero(d *desktop) image.Rectangle {
	r, _ := desktopMenuRect(d)
	return r
}
