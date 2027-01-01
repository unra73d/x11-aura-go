package scenario

import (
	"testing"
	"time"
)

// spec: widgets/places
func TestWidgetPlaces(t *testing.T) {
	d := start(t, dock("red", "green"), panel("left", "red"), widgets("red", "green", "blue"))
	bar := d.bar("panel")
	dockBar := d.bar("dock")
	red := bar.colour("red")

	d.step("When the user drops a widget on the left, in the middle or on the right of the panel, it stays there, also after a new login.")
	for _, zone := range []string{"center", "right", "left"} {
		red.dragTo(bar.third(zone))
		d.cfg("panel").has(zone + " = red")
		red.isInside(bar.third(zone))
		d.start()
		red.isInside(bar.third(zone))
		d.cfg("panel").has(zone + " = red")
	}

	d.step("When the user drops it between others, they make room for it.")
	d.setting("panel.left", "red", "green", "blue")
	green, blue := bar.colour("green"), bar.colour("blue")
	red.isLeftOf(green)
	green.isLeftOf(blue)
	red.dragTo(green.between(blue))
	green.isLeftOf(red)
	red.isLeftOf(blue)
	d.cfg("panel").has("left = red")
	d.cfg("panel").has("left = green")
	d.cfg("panel").has("left = blue")

	d.step("When one of these places is empty, the user can drop a widget there too.")
	red.dragTo(bar.third("center"))
	red.isInside(bar.third("center"))
	d.cfg("panel").has("center = red")
	d.cfg("panel").hasNot("left = red")
	d.start()
	red.isInside(bar.third("center"))

	d.step("When the widgets of the dock are small icons, the user can drag them to another place there too.")
	d.setting("dock.item", "red", "green", "blue")
	d.setting("dock.tray", "true")
	smallRed, smallGreen, smallBlue := dockBar.colour("red"), dockBar.colour("green"), dockBar.colour("blue")
	smallRed.isLeftOf(smallGreen)
	smallRed.dragTo(smallGreen)
	smallRed.isLeftOf(smallBlue)
	d.cfg("dock").has("item = green\nitem = red\nitem = blue")
	smallRed.dragTo(smallBlue)
	smallBlue.isLeftOf(smallRed)
	d.cfg("dock").has("item = green\nitem = blue\nitem = red")
	smallBlue.dragTo(smallGreen)
	d.cfg("dock").has("item = blue\nitem = green\nitem = red")
	d.setting("dock.item", "red", "green")
	d.setting("dock.tray", "false")

	d.step("When the user drops it anywhere outside of its bar, this copy goes away. Other copies stay.")
	red.dragTo(d.at(0.5, 0.5))
	red.isGone()
	d.cfg("panel").hasNot("red")
	dockBar.colour("red").isThere()
	d.cfg("dock").has("item = red")
	d.setting("panel.left", "red")
	dockBar.colour("red").dragTo(d.at(0.5, 0.5))
	dockBar.colour("red").isGone()
	d.cfg("dock").hasNot("red")
	bar.colour("red").isThere()
	d.cfg("panel").has("left = red")

	d.step("When the config is from an older version of Aura, every widget of the panel is still there, on the right.")
	d.cfg("panel").set("position = top\nheight = 40\nmenu = false\ntitle = false\nclock_center = true\nautohide = false\nitem = red\nitem = green\nitem = blue\nitem = clock")
	d.start()
	// The clock shows the weekday too; OCR takes the day 1 for the letter l.
	clock, clockPlace := d.text(time.Now().Format("Mon")), d.at(0.85, 0) // it is wide, so it begins before that
	for range 2 {
		bar.colour("red").isLeftOf(bar.colour("green"))
		bar.colour("green").isLeftOf(bar.colour("blue"))
		bar.colour("blue").isLeftOf(clockPlace)
		bar.third("center").isLeftOf(bar.colour("green"))
		clock.isThere()
		d.start()
	}
}
