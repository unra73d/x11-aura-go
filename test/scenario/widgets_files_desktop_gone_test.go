package scenario

import (
	"fmt"
	"image"
	"testing"
)

// spec: widgets/files
func TestWidgetsDesktopFileGone(t *testing.T) {
	d := start(t, widgets("deskred", "deskgreen"), config("session", "dock = false\npanel = false\n"))

	nearRect := func(got, want image.Rectangle) bool {
		abs := func(n int) int {
			if n < 0 {
				return -n
			}
			return n
		}
		return abs(got.Min.X-want.Min.X) <= 1 && abs(got.Min.Y-want.Min.Y) <= 1 && got.Dx() == want.Dx() && got.Dy() == want.Dy()
	}

	addDesktopWidget(d, "Desk Red", image.Pt(300, 220))
	redRect := d.deskColour("red").wait()
	addDesktopWidget(d, "Desk Green", image.Pt(700, 450))
	greenRect := d.deskColour("green").wait()

	checkGreen := func(what string) {
		d.Helper()
		got := d.deskColour("green").wait()
		if !nearRect(got, greenRect) {
			d.fail(fmt.Sprintf("the other desktop widget at %v %s", greenRect, what), fmt.Sprintf("%v", got))
		}
	}
	checkRedGone := func(what string) {
		d.Helper()
		d.deskColour("red").isGone()
		if n := d.deskColourCount("red"); n != 0 {
			d.fail("no red widget "+what, fmt.Sprintf("%d red patches", n))
		}
	}
	checkRedBack := func(what string) {
		d.Helper()
		got := d.deskColour("red").wait()
		if !nearRect(got, redRect) {
			d.fail(fmt.Sprintf("the red widget back at %v with the same size %s", redRect, what), fmt.Sprintf("%v", got))
		}
	}

	// Removing the file of a placed desktop widget keeps its placement line and the other widget.
	body := d.cfg("widgets/deskred.lua").text()
	d.cfg("widgets/deskred.lua").remove()
	reload(d)
	checkRedGone("after the file is gone and a reload")
	checkGreen("after the file is gone and a reload")
	d.cfg("desktop-widgets").has("deskred")

	d.stop()
	d.start()
	checkRedGone("after the file is gone and a new login")
	checkGreen("after the file is gone and a new login")
	d.cfg("desktop-widgets").has("deskred")

	// Putting the file back brings the widget back at the same place and size.
	d.cfg("widgets/deskred.lua").set(body)
	reload(d)
	checkRedBack("after the file comes back and a reload")
	checkGreen("after the file comes back and a reload")

	d.stop()
	d.start()
	checkRedBack("after the file comes back and a new login")
	checkGreen("after the file comes back and a new login")
}
