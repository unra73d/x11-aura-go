package scenario

import "testing"

// spec: battery/charge
func TestBattery(t *testing.T) {
	d := start(t, dock("battery"), battery())
	charge := d.file("battery/BAT0/capacity")
	status := d.file("battery/BAT0/status")

	d.step("When the charge changes, the widget shows the new one.")
	d.widget().point()
	d.text("50%").isThere()
	charge.set("30")
	d.text("30%").isThere()
	charge.set("50")
	d.text("50%").isThere()

	d.step("When 15% or less is left and no charger is connected, the widget has a warning colour.")
	charge.set("16")
	d.text("16%").isThere()
	d.colour("warning").isGone()
	charge.set("15")
	d.text("15%").isThere()
	d.colour("warning").isThere()

	d.step("When the user connects a charger, the widget and its tooltip show it.")
	d.file("battery/AC/online").set("1")
	status.set("Charging")
	d.text("plugged in").isThere()
	d.colour("warning").isGone()

	d.step("When the computer has several batteries, the widget shows their average.")
	d.file("battery/AC").remove()
	status.set("Discharging")
	charge.set("20")
	d.file("battery/BAT1/type").set("Battery")
	d.file("battery/BAT1/status").set("Discharging")
	d.file("battery/BAT1/capacity").set("80")
	d.text("50%").isThere()

	d.step("When there is no battery, the tooltip says so.")
	d.file("battery/BAT0").remove()
	d.file("battery/BAT1").remove()
	d.text("No battery").isThere()
}
