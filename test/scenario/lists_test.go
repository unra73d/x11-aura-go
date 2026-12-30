package scenario

import "testing"

// spec: widgets/lists
func TestWidgetLists(t *testing.T) {
	d := start(t, dock("box", "box"), panel("left", "box"), panel("right", "box"), widgets("box", "other", "wide"))
	box := d.file("box")
	dockBar := d.bar("dock")
	panelBar := d.bar("panel")

	d.step("When a widget is in a list several times, the bar shows a copy for each.")
	dockBar.colours("red").count(2)

	d.step("When a widget is in the lists of both bars, both show it.")
	panelBar.colours("red").count(2)
	dockBar.colours("red").count(2)

	d.step("When a widget shows something new, all its copies show it, also in the other bar.")
	box.set("green")
	panelBar.colours("green").count(2)
	dockBar.colours("green").count(2)
	panelBar.colours("red").count(0)
	dockBar.colours("red").count(0)

	d.step("When the user adds or removes a copy in the settings window, the other copies stay.")
	box.set("red")
	d.setting("dock.item", "box", "other")
	d.cfg("dock").has("item = box\nitem = other")
	dockBar.colours("red").count(1)
	dockBar.colours("green").count(1)
	panelBar.colours("red").count(2)
	d.setting("dock.item", "box", "box", "other")
	d.cfg("dock").has("item = box\nitem = box\nitem = other")
	dockBar.colours("red").count(2)
	dockBar.colours("green").count(1)
	panelBar.colours("red").count(2)

	d.step("When a widget needs more room than the bar has, it gets what is free, and nothing overlaps.")
	d.place("left", "wide", "other")
	blue := panelBar.colour("blue")
	green := panelBar.colour("green")
	blue.isLeftOf(green)
	blue.isInside(panelBar)
	green.isInside(panelBar)
}
