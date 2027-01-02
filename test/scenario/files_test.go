package scenario

import (
	"testing"
	"time"
)

// spec: widgets/files
func TestWidgetFiles(t *testing.T) {
	d := start(t, panel("left", "clock"), widgets("probe", "clock"))
	bar := d.bar("panel")
	probe := d.file("probe")

	d.step("When a file is in the folder for widgets, the user can put its widget where it lives; without a mark it lives in a bar, and the settings window offers it.")
	d.must(d.With("aura-settings", []string{"-page", "Panel"}, func() error {
		d.word("Add a widget").clickAt(0.9, 0.5) // its line may begin with a page name on the left
		d.text("My Test Widget").click()
		// Wait for the bar before the settings window closes, so it is not stopped before it tells the bar.
		d.cfg("panel").has("left = probe")
		bar.colour("red").isThere()
		return nil
	}))

	d.step("When the file has the name of a widget of Aura, it replaces that widget.")
	bar.colour("orange").isThere()
	d.word(time.Now().Format("15:04")).isGone()

	d.step("When the file changes, the bars and the desktop show the new widget after a reload, without a new login.")
	d.cfg("widgets/clock.lua").replace("#ff8000", "#00c0c0")
	reload(d)
	bar.colour("cyan").isThere()
	bar.colour("orange").isGone()

	d.step("When the user points at, clicks or scrolls over a part of the picture, the widget learns which part it was.")
	bar.colour("green").point()
	probe.has("hover green")
	bar.colour("red").click()
	probe.has("click red left")
	bar.colour("green").click(middle)
	probe.has("click green middle")
	bar.colour("red").scroll(up, 1)
	probe.has("scroll red up")
	bar.colour("green").scroll(down, 1)
	probe.has("scroll green down")

	d.step("When a widget has a tooltip, a menu, a popup or a question for the user, the bar shows it.")
	bar.colour("green").point()
	d.text("Tip for green").isThere()
	bar.colour("red").click(right)
	d.text("Run it").click()
	probe.has("menu run")
	bar.colour("blue").click()
	d.colour("purple").isThere()
	d.Key("Escape")
	bar.colour("yellow").click()
	d.text("Your name").isThere()
	d.Type("Ann")
	d.Key("Return")
	probe.has("answer Ann")

	d.step("When the file of a widget is gone, the lists keep its place until it comes back.")
	d.cfg("panel").replace("left = probe", "left = later\nleft = probe")
	reload(d)
	bar.colour("cyan").isLeftOf(bar.colour("red"))
	bar.colour("cyan").dragTo(bar.third("center"))
	d.cfg("panel").has("center = clock")
	d.cfg("panel").has("left = later\nleft = probe")

	d.step("When the theme changes, the widget gets the new colours.")
	d.setting("theme.accent", "#ff00ff")
	bar.colour("magenta").isThere()
}
