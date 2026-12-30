package scenario

import "testing"

// spec: dock/wheel
func TestDockWheel(t *testing.T) {
	d := start(t, dock("wheel"), panel("right", "wheel"), widgets("wheel"))
	dockWheel := d.bar("dock").colour("red")
	panelWheel := d.bar("panel").colour("red")

	d.step("When the hand goes up, the widget gets up, whether the device has natural scrolling or not.")
	wheelFollowsHand(d, dockWheel)

	d.step("When another device is set up differently, only the one that scrolls counts.")
	onlyScrollingCounts(d, dockWheel)

	d.step("When the setting of the device has just changed, the next step follows the new one.")
	changeCounts(d, dockWheel)

	d.step("When the bar is the panel, all this is the same as in the dock.")
	wheelFollowsHand(d, panelWheel)
	onlyScrollingCounts(d, panelWheel)
	changeCounts(d, panelWheel)
}

// turn scrolls w as the hand goes, and expects the widget to have got that direction.
func turn(d *desktop, w *thing, up bool) {
	d.Helper()
	got := d.file("wheel")
	got.remove()
	w.scroll(up, 1)
	want := "down"
	if up {
		want = "up"
	}
	got.is(want)
}

// wheelFollowsHand turns the wheel both ways, with the natural scrolling of the pointer off and on.
func wheelFollowsHand(d *desktop, w *thing) {
	pointer := d.pointer()
	for _, natural := range []bool{false, true} {
		pointer.setNatural(natural)
		turn(d, w, up)
		turn(d, w, down)
	}
}

// onlyScrollingCounts sets the other device the opposite way, before each turn of the pointer's wheel.
func onlyScrollingCounts(d *desktop, w *thing) {
	pointer, mouse := d.pointer(), d.mouse()
	pointer.setNatural(false)
	mouse.setNatural(true)
	turn(d, w, up)
	turn(d, w, down)
	pointer.setNatural(true)
	mouse.setNatural(false)
	turn(d, w, up)
	turn(d, w, down)
}

// changeCounts changes the pointer's setting and turns the wheel at once: the new setting must count.
func changeCounts(d *desktop, w *thing) {
	pointer := d.pointer()
	pointer.setNatural(false)
	turn(d, w, up)
	pointer.setNatural(true)
	turn(d, w, up)
	pointer.setNatural(false)
	turn(d, w, up)
}
