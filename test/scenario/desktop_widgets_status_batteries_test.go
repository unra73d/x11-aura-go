package scenario

import (
	"image"
	"strings"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
)

// spec: desktop-widgets/status
func TestDesktopWidgetsStatusBatteries(t *testing.T) {
	d := start(t, battery(), config("session", "dock = false\npanel = false\n"))
	d.until("the compositor runs", func() bool {
		r, err := xproto.GetSelectionOwner(d.X.Conn, d.X.Atom("_NET_WM_CM_S0")).Reply()
		return err == nil && r.Owner != 0
	})
	d.patience(10 * time.Second)

	d.stepName = "the charge_now/current_now fallback pair"
	for _, name := range []string{"BAT0/energy_now", "BAT0/power_now", "BAT0/charge_now", "BAT0/current_now"} {
		d.file("battery/" + name).remove()
	}
	d.file("battery/AC/online").set("0")
	d.file("battery/BAT0/status").set("Discharging")
	d.file("battery/BAT0/capacity").set("50")
	d.file("battery/BAT0/charge_now").set("15000000")
	d.file("battery/BAT0/current_now").set("3000000")
	d.file("battery/BAT0/voltage_now").set("12000000")

	before := d.Grab(screenRect(d))
	addDesktopWidget(d, "Status", image.Pt(260, 180))
	area := batteriesWaitNewPicture(d, before)
	batteriesWaitText(d, area, "shows 50% and 5 h left", func(n string) bool {
		return batteriesHasPercent(n, "50") && batteriesHasPhrase(n, "5 h left")
	})

	d.stepName = "several batteries summed and averaged"
	d.file("battery/BAT0/capacity").set("20")
	d.file("battery/BAT0/charge_now").remove()
	d.file("battery/BAT0/current_now").remove()
	d.file("battery/BAT0/energy_now").set("3350000")
	d.file("battery/BAT0/power_now").set("3000000")
	d.file("battery/BAT1/type").set("Battery")
	d.file("battery/BAT1/capacity").set("80")
	d.file("battery/BAT1/status").set("Discharging")
	d.file("battery/BAT1/energy_now").set("10050000")
	d.file("battery/BAT1/power_now").set("3000000")
	batteriesWaitText(d, area, "shows the average 50% and 2 h 14 min left", func(n string) bool {
		return batteriesHasPercent(n, "50") && batteriesHasPhrase(n, "2 h 14 min left") && !batteriesHasPhrase(n, "5 h left")
	})

	d.stepName = "missing power data or zero power while discharging"
	d.file("battery/BAT1").remove()
	d.file("battery/BAT0/capacity").set("73")
	d.file("battery/BAT0/status").set("Discharging")
	d.file("battery/BAT0/energy_now").remove()
	d.file("battery/BAT0/power_now").remove()
	for _, name := range []string{"BAT0/charge_now", "BAT0/current_now"} {
		d.file("battery/" + name).remove()
	}
	batteriesWaitText(d, area, "shows 73%, memory and no duration without power files", func(n string) bool {
		return batteriesHasPercent(n, "73") && batteriesShowsMemory(n) && !batteriesShowsDuration(n)
	})
	d.file("battery/BAT0/energy_now").set("6700000")
	d.file("battery/BAT0/power_now").set("0")
	d.file("battery/BAT0/capacity").set("70")
	batteriesWaitText(d, area, "shows 70% and no duration with power_now 0", func(n string) bool {
		return batteriesHasPercent(n, "70") && !batteriesShowsDuration(n)
	})
	d.file("battery/BAT0/capacity").set("73")
	batteriesWaitText(d, area, "shows 73%, memory and no duration with power_now 0", func(n string) bool {
		return batteriesHasPercent(n, "73") && batteriesShowsMemory(n) && !batteriesShowsDuration(n)
	})

	d.stepName = "extra: one battery without power data does not stop the time from the other battery"
	d.file("battery/BAT0/capacity").set("73")
	d.file("battery/BAT0/status").set("Discharging")
	d.file("battery/BAT0/energy_now").set("7700000")
	d.file("battery/BAT0/power_now").set("3000000")
	d.file("battery/BAT1/type").set("Battery")
	d.file("battery/BAT1/capacity").set("50")
	d.file("battery/BAT1/status").set("Discharging")
	d.file("battery/BAT1/power_now").set("0")
	batteriesWaitText(d, area, "shows the average 61% and 2 h 34 min left from the battery with power data", func(n string) bool {
		return batteriesHasPercent(n, "61") && batteriesHasPhrase(n, "2 h 34 min left") &&
			!batteriesHasPhrase(n, "5 h left") && !batteriesHasPhrase(n, "2 h 14 min left")
	})
}

// batteriesWaitNewPicture waits for the screen to change from before and returns the changed area, with a margin.
func batteriesWaitNewPicture(d *desktop, before *image.RGBA) image.Rectangle {
	d.Helper()
	return waitFor(d, "the widget draws on the desktop", func() (image.Rectangle, string, bool) {
		after := d.Grab(screenRect(d))
		b := batteriesChangedBounds(before, after, 6)
		if b.Empty() {
			return b, "no changed pixel", false
		}
		return b.Inset(-4).Intersect(screenRect(d)), b.String(), true
	})
}

// batteriesChangedBounds is the bounding rectangle of the pixels that differ between two pictures.
func batteriesChangedBounds(a, b *image.RGBA, tol int) image.Rectangle {
	var out image.Rectangle
	found := false
	for y := a.Rect.Min.Y; y < a.Rect.Max.Y; y++ {
		for x := a.Rect.Min.X; x < a.Rect.Max.X; x++ {
			if colorNear(a.RGBAAt(x, y), b.RGBAAt(x, y), tol) {
				continue
			}
			p := image.Pt(x, y)
			if !found {
				out = image.Rectangle{Min: p, Max: p.Add(image.Pt(1, 1))}
				found = true
			} else {
				out = out.Union(image.Rectangle{Min: p, Max: p.Add(image.Pt(1, 1))})
			}
		}
	}
	return out
}

// batteriesOCRText reads all text in a screen area of the desktop, normalized. OCR is the last resort here: the status
// widget draws its numbers as pixels and has no file or D-Bus text to read; the faint pass catches its dim labels,
// notes and units.
func batteriesOCRText(d *desktop, area image.Rectangle) string {
	d.Helper()
	img := d.Grab(area)
	var lines []string
	for _, psm := range []string{"6", "11"} {
		got, err := ocrLinesFaint(img, psm)
		if err == nil {
			for _, l := range got {
				lines = append(lines, l.Text)
			}
		}
	}
	return norm(strings.Join(lines, " "))
}

// batteriesWaitText waits until the text of the status widget passes ok.
func batteriesWaitText(d *desktop, area image.Rectangle, what string, ok func(string) bool) string {
	d.Helper()
	return waitFor(d, "the status widget "+what, func() (string, string, bool) {
		n := batteriesOCRText(d, area)
		return n, n, ok(n)
	})
}

func batteriesHasWord(n, word string) bool {
	for _, f := range strings.Fields(n) {
		if f == word {
			return true
		}
	}
	return false
}

// batteriesHasPercent tells whether the OCR text shows the percent want, not depending on how the reader took the %.
func batteriesHasPercent(n, want string) bool {
	return statusPercentShown(n, want)
}

// batteriesHasPhrase compares words without depending on how the reader spaces them.
func batteriesHasPhrase(n, phrase string) bool {
	return strings.Contains(strings.ReplaceAll(n, " ", ""), strings.ReplaceAll(norm(phrase), " ", ""))
}

func batteriesShowsMemory(n string) bool {
	label := false
	for _, f := range strings.Fields(n) {
		if strings.HasPrefix(f, "mem") { // MEMORY in capitals is sometimes cut to "memo" by the reader
			label = true
			break
		}
	}
	if !label {
		return false
	}
	if batteriesHasWord(n, "gb") {
		return true
	}
	numbers := 0
	for _, f := range strings.Fields(n) {
		if strings.IndexAny(f, "0123456789") >= 0 {
			numbers++
		}
	}
	return numbers >= 2
}

func batteriesShowsDuration(n string) bool {
	for _, f := range strings.Fields(n) {
		if f == "left" || f == "min" || f == "charging" || f == "h" {
			return true
		}
	}
	return false
}
