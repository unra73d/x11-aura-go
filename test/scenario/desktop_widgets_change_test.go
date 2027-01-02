package scenario

import (
	"fmt"
	"image"
	"strings"
	"testing"
	"time"

	"github.com/unra73d/x11-aura-go/test/desk"
)

// statusLines reads the text in the status widget's content area.
func statusLines(d *desktop, r image.Rectangle) []string {
	img := d.Grab(r)
	var out []string
	for _, psm := range []string{"6", "11"} {
		for _, ocr := range []func(*image.RGBA, string) ([]desk.Line, error){
			ocrLines, ocrLinesFaint,
		} {
			lines, err := ocr(img, psm)
			if err != nil {
				continue
			}
			for _, l := range lines {
				out = append(out, l.Text)
			}
		}
	}
	return out
}

// statusFlat is the widget's text in one lower-case line, spaces single and % kept.
func statusFlat(lines []string) string {
	return strings.Join(strings.Fields(strings.ToLower(strings.Join(lines, " "))), " ")
}

// statusHas tells whether the compacted status text contains want, with % kept.
func statusHas(flat, want string) bool {
	return strings.Contains(strings.ReplaceAll(flat, " ", ""), strings.ReplaceAll(want, " ", ""))
}

// spec: desktop-widgets/updates
func TestDesktopWidgetsChangeLong(t *testing.T) {
	d := start(t, config("session", "compositor = auto\n"), battery())
	cap := d.file("battery/BAT0/capacity")
	statusFile := d.file("battery/BAT0/status")
	energy := d.file("battery/BAT0/energy_now")
	power := d.file("battery/BAT0/power_now")
	cap.set("73")
	statusFile.set("Discharging")
	energy.set("6700000")
	power.set("3000000")
	d.file("battery/AC/online").set("0")

	const h = 144
	clockAt := image.Pt(100, 100)
	statusAt := image.Pt(700, 100)
	clockCrop := image.Rect(clockAt.X-20, clockAt.Y, clockAt.X+403+20, clockAt.Y+110)
	statusArea := image.Rect(statusAt.X, statusAt.Y, statusAt.X+345, statusAt.Y+h)

	d.step("When the time or a value changes, a visible widget shows the new one.")
	placeWaitCompositor(d)
	addDesktopWidget(d, "Desktop Clock", clockAt)
	addDesktopWidget(d, "Status", statusAt)
	initialClock := clockLookReadTime(d, clockCrop)
	initialStatus := waitFor(d, "the status widget shows 73% and 2 h 14 min left", func() (string, string, bool) {
		flat := statusFlat(statusLines(d, statusArea))
		return flat, flat, statusPercentShown(flat, "73") && statusHas(flat, "2 h 14 min left")
	})
	t.Logf("initial clock %q, status %q", initialClock, initialStatus)
	if !statusPercentShown(initialStatus, "73") {
		d.fail("the initial battery percent 73%", initialStatus)
	}

	// (a) Wait for the next minute without touching the session, then see the clock show it.
	minute := time.Now().Minute()
	untilLong(d, 70*time.Second, "a new minute begins", func() bool { return time.Now().Minute() != minute })
	want := time.Now().Format("15:04")
	d.patience(8 * time.Second)
	shown := waitFor(d, "the visible clock shows the new time "+want+" shortly after the minute changes", func() (string, string, bool) {
		img := d.Grab(clockCrop)
		var got []string
		for _, psm := range []string{"6", "7", "11"} {
			for _, ocr := range []func(*image.RGBA, string) ([]desk.Line, error){ocrLines, ocrLinesFaint} {
				lines, err := ocr(img, psm)
				if err != nil {
					continue
				}
				for _, l := range lines {
					got = append(got, l.Text)
					digits := clockLookDigits(l.Text)
					wantDigits := clockLookDigits(want)
					// Thin digits are read wrongly now and then; a leading thin 1 may be dropped.
					if digits == wantDigits || len(digits) == len(wantDigits)-1 && strings.HasSuffix(wantDigits, digits) {
						return l.Text, l.Text, true
					}
				}
			}
		}
		return "", fmt.Sprintf("%v", got), false
	})
	d.patience(0)
	t.Logf("clock after the minute changed: %q (want %s)", shown, want)

	// (b) Change the battery values and see the status show the new ones, old ones gone.
	cap.set("20")
	energy.set("2250000")
	d.patience(8 * time.Second)
	newStatus := waitFor(d, "the status widget shows 20% and 45 min left", func() (string, string, bool) {
		flat := statusFlat(statusLines(d, statusArea))
		return flat, flat, statusPercentShown(flat, "20") && statusHas(flat, "45 min left") &&
			!statusPercentShown(flat, "73") && !statusHas(flat, "2 h 14 min left")
	})
	t.Logf("status after the battery changed: %q", newStatus)
}
