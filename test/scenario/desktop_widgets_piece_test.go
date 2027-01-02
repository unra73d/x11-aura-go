package scenario

import (
	"fmt"
	"image"
	"testing"
	"time"
)

// spec: desktop-widgets/updates
func TestDesktopWidgetsPiece(t *testing.T) {
	d := start(t, widgets("deskvalue", "deskgreen"), config("session", "dock = false\npanel = false\n"))
	value := d.file("deskvalue")
	value.set("red")

	place := image.Pt(300, 250)
	addDesktopWidget(d, "Desk Value", place)
	patch := d.deskColour("red").wait()

	// openAt opens an ordinary opaque managed window at want.
	openAt := func(title string, want image.Rectangle) *plainWindow {
		d.Helper()
		return openPlainWindow(d, title, want.Min, want.Size(), palette["blue"])
	}
	moveTo := func(w *plainWindow, want image.Rectangle) {
		d.Helper()
		before := w.Rect()
		w.SetRect(want)
		got := waitFor(d, "the covering window moves", func() (image.Rectangle, string, bool) {
			r := w.Rect()
			return r, fmt.Sprint(r), r != before || r == want
		})
		if got == want {
			return
		}
		// A configure request is taken relative to the frame; shift it by how far the client came.
		delta := want.Min.Sub(got.Min)
		w.SetRect(image.Rect(want.Min.X+delta.X, want.Min.Y+delta.Y, want.Max.X+delta.X, want.Max.Y+delta.Y))
		waitFor(d, fmt.Sprintf("the covering window at %v", want), func() (bool, string, bool) {
			r := w.Rect()
			return true, fmt.Sprint(r), r == want
		})
	}

	// Cover the whole widget except a 20x20 corner at its top-left. Frame borders and title bars of the
	// covering windows reach one pixel to the left/right and titleH+1 above their client areas.
	sliver := image.Rect(patch.Min.X, patch.Min.Y, patch.Min.X+20, patch.Min.Y+20)
	frame := titleH + 1
	rightWant := image.Rect(sliver.Max.X+1, patch.Min.Y-frame-20,
		sliver.Max.X+1+patch.Dx()+40, patch.Max.Y+frame+20)
	bottomWant := image.Rect(patch.Min.X-1, sliver.Max.Y+frame,
		patch.Min.X-1+sliver.Dx()+2, patch.Max.Y+60)
	right := openAt("cover right", rightWant)
	bottom := openAt("cover bottom", bottomWant)
	moveTo(right, rightWant)
	moveTo(bottom, bottomWant)

	redRegions := func() []image.Rectangle {
		return colorRegions(d.Grab(patch), palette["red"], 16, 8)
	}
	greenRegions := func() []image.Rectangle {
		return colorRegions(d.Grab(patch), palette["green"], 16, 8)
	}
	smallCorner := func(regs []image.Rectangle) bool {
		if len(regs) != 1 {
			return false
		}
		r := regs[0]
		return r.In(sliver.Inset(-1)) && r.Dx() >= sliver.Dx()-4 && r.Dy() >= sliver.Dy()-4
	}

	waitFor(d, "only the small red corner visible, the rest covered", func() (bool, string, bool) {
		regs := redRegions()
		return true, fmt.Sprint(regs), smallCorner(regs)
	})

	d.step("When at least a piece of a widget is visible, it updates.")
	value.set("green")
	waitFor(d, "the visible piece turns green, covered part stays hidden", func() (bool, string, bool) {
		reds, greens := redRegions(), greenRegions()
		return true, fmt.Sprintf("red %v, green %v", reds, greens),
			len(reds) == 0 && smallCorner(greens)
	})

	// Extra (auto): with the moving northern lights wallpaper, sky frames do not redraw a static widget.
	right.Close()
	bottom.Close()
	d.patience(20 * time.Second)

	place2 := image.Pt(760, 380)
	addDesktopWidget(d, "Desk Green", place2)
	greenPatch := d.deskColourIn("green", image.Rect(place2.X-4, place2.Y-4, place2.X+260, place2.Y+260)).wait()
	d.setConfig("session", "wallpaper", "aura-live")
	sky := image.Rect(1000, 80, 1180, 240)
	base := d.Grab(sky)
	waitFor(d, "the northern lights wallpaper moves", func() (bool, string, bool) {
		n := pixelsDifferent(base, d.Grab(sky))
		return true, fmt.Sprintf("%d pixels differ", n), n > 0
	})
	d.patience(0)

	win := deskWidgetWindow(d, greenPatch)
	watcher := watchDamage(d, win)
	watcher.settle() // let the starting draw and restack settle, then forget them
	before := d.Grab(sky)
	time.Sleep(3 * time.Second)
	if pixelsDifferent(before, d.Grab(sky)) == 0 {
		d.fail("the moving wallpaper to change during the watch", "it stood still")
	}
	if n := watcher.count(); n != 0 {
		d.fail("zero damage on the desktop widget's window while only the sky moves", fmt.Sprintf("%d damage events", n))
	}
}
