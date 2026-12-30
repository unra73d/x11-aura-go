package scenario

import "testing"

// spec: volume/control
func TestVolume(t *testing.T) {
	d := start(t, dock("volume"), fake("wpctl"))
	volume := d.file("wpctl/volume")

	d.step("When the user scrolls up over the widget, the sound gets louder. Down makes it quieter.")
	d.widget().scroll(up, 1)
	volume.is("0.55")
	d.widget().scroll(down, 1)
	volume.is("0.50")

	d.step("When the volume is at 0 or 100%, more steps leave it there.")
	d.widget().scroll(up, 20)
	volume.is("1.00")
	d.widget().scroll(down, 25)
	volume.is("0.00")

	d.step("When the user clicks the widget, the sound is muted. The next click brings it back.")
	d.widget().changes(func() { d.widget().click() })
	d.file("wpctl/muted").is("yes")
	d.widget().changes(func() { d.widget().click() })
	d.file("wpctl/muted").is("no")
}
