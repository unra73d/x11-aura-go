package scenario

import (
	"testing"
	"time"
)

// spec: widgets/harmless
func TestWidgetHarmless(t *testing.T) {
	d := start(t, dock("good", "broken", "blue"), widgets("good", "broken", "fails", "exits", "hangs", "sleeps", "waits", "redraws", "blue"))
	good, blue := d.colour("magenta"), d.colour("blue")
	goodLog := d.file("good")
	// takesClick: the good widget beside the bad one reacts at once.
	takesClick := func() {
		goodLog.set("")
		good.click()
		goodLog.has("click")
	}

	d.step("When a widget has an error, an error sign stands in its place, and the tooltip says what is wrong.")
	good.between(blue).point()
	d.text("near").isThere()
	takesClick()
	d.setting("dock.item", "good", "fails", "blue")
	good.between(blue).point()
	d.text("boom widget").isThere()
	takesClick()
	d.setting("dock.item", "good", "exits", "blue")
	good.between(blue).point()
	d.text("cannot end").isThere()
	takesClick()

	d.step("When a widget is slow or waits, the bars and the other widgets still react.")
	d.setting("dock.item", "good", "waits", "blue")
	good.between(blue).click()
	d.file("waits").has("start")
	takesClick()

	d.step("When a widget redraws all the time, the computer still does not get busy.")
	d.setting("dock.item", "good", "redraws", "blue")
	d.colour("purple").isThere()
	takesClick()
	d.at(0.5, 0.5).point()
	d.load(2 * time.Second).below(130)

	d.step("When a widget hangs, Aura stops it and shows the same sign.")
	d.setting("dock.item", "good", "hangs", "blue")
	takesClick()
	d.patience(10 * time.Second)
	good.between(blue).tipShows("5 seconds")
	d.load(2 * time.Second).below(130)
	d.setting("dock.item", "good", "sleeps", "blue")
	good.between(blue).tipShows("5 seconds")
	takesClick()
}
