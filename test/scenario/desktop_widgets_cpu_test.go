package scenario

import (
	"fmt"
	"image"
	"math"
	"testing"
	"time"
)

// waitMinuteRoom waits until a measurement of need length fits before the next minute boundary, so the desktop
// clock does not change and redraw while CPU is measured.
func waitMinuteRoom(d *desktop, need time.Duration) {
	d.Helper()
	for {
		now := time.Now()
		until := time.Duration(60-now.Second())*time.Second - time.Duration(now.Nanosecond())
		if until >= need+300*time.Millisecond {
			return
		}
		time.Sleep(until + 50*time.Millisecond)
	}
}

// memDisplayKey is the memory values as the status widget shows them: one decimal GiB for used and total.
func memDisplayKey() (key string, err error) {
	total, avail, err := readMemInfo()
	if err != nil {
		return "", err
	}
	toTenth := func(b uint64) int { return int(math.Round(float64(b) / (1 << 30) * 10)) }
	return fmt.Sprintf("%d/%d", toTenth(total-avail), toTenth(total)), nil
}

// cpuWindow measures the CPU ticks of the session for secs seconds, avoiding a clock minute change and (when
// memoryStable) retrying when the memory shown by the status widget would legitimately change.
func cpuWindow(d *desktop, secs int, memoryStable bool, what string) int64 {
	d.Helper()
	need := time.Duration(secs)*time.Second + 500*time.Millisecond
	var ticks int64
	for attempt := 1; attempt <= 4; attempt++ {
		waitMinuteRoom(d, need)
		before := ""
		if memoryStable {
			var err error
			before, err = memDisplayKey()
			d.must(err)
		}
		u := d.load(time.Duration(secs) * time.Second)
		ticks = u.ticks
		if memoryStable {
			after, err := memDisplayKey()
			d.must(err)
			if after != before {
				d.T.Logf("%s: attempt %d discarded, memory display %s became %s", what, attempt, before, after)
				continue
			}
		}
		d.T.Logf("%s: %d ticks in %ds (%.2f%% of one core)", what, ticks, secs, float64(ticks)*100/float64(secs*100))
		return ticks
	}
	d.T.Logf("%s: memory kept changing, using last %d ticks in %ds", what, ticks, secs)
	return ticks
}

// hasInk tells whether a part of the desktop changed from the plain wallpaper by some pixels.
func hasInk(d *desktop, area image.Rectangle, bg *image.RGBA) bool {
	return pixelsDifferent(bg, d.Grab(area)) > 40
}

// spec: desktop-widgets/updates
func TestDesktopWidgetsCpu(t *testing.T) {
	d := start(t, battery(), config("session", "dock = false\npanel = false\n"))
	d.file("battery/AC/online").set("0")
	d.file("battery/BAT0/capacity").set("73")
	d.file("battery/BAT0/status").set("Discharging")
	d.file("battery/BAT0/energy_now").set("6700000")
	d.file("battery/BAT0/power_now").set("3000000")
	d.Move(8, 8)

	const secs = 5
	base1 := cpuWindow(d, secs, false, "without widgets, window 1")
	base2 := cpuWindow(d, secs, false, "without widgets, window 2")
	base := min(base1, base2)

	statusAt := image.Pt(320, 280)
	clockAt := image.Pt(760, 280)
	statusAreaRect := image.Rect(statusAt.X, statusAt.Y, statusAt.X+380, statusAt.Y+170).Intersect(screenRect(d))
	clockAreaRect := image.Rect(clockAt.X, clockAt.Y, clockAt.X+430, clockAt.Y+170).Intersect(screenRect(d))
	plainStatus := d.Grab(statusAreaRect)
	plainClock := d.Grab(clockAreaRect)
	addDesktopWidget(d, "Status", statusAt)
	addDesktopWidget(d, "Desktop Clock", clockAt)
	waitFor(d, "the status and clock widgets are drawn", func() (bool, string, bool) {
		return true, "no ink yet", hasInk(d, statusAreaRect, plainStatus) && hasInk(d, clockAreaRect, plainClock)
	})
	time.Sleep(1500 * time.Millisecond)
	d.Move(8, 8)

	with1 := cpuWindow(d, secs, true, "with clock and status, window 1")
	with2 := cpuWindow(d, secs, true, "with clock and status, window 2")
	with := min(with1, with2)
	delta := with - base
	if delta < 0 {
		delta = 0
	}

	// The main check is the cost the widgets add (at most 2% of one core); the total session stays under 8% of
	// one core.
	deltaMax := int64(2 * secs)
	absMax := int64(8 * secs)
	d.T.Logf("CPU: without=%d,%d (base %d) with=%d,%d (with %d) delta=%d ticks in %ds = %.2f%% of one core; limits delta<=%d, with<=%d",
		base1, base2, base, with1, with2, with, delta, secs, float64(delta)*100/float64(secs*100), deltaMax, absMax)
	if with > absMax {
		d.fail(fmt.Sprintf("the session with widgets at most %d ticks in %ds (8%% of one core)", absMax, secs),
			fmt.Sprintf("%d ticks (without %d,%d, with %d,%d, delta %d)", with, base1, base2, with1, with2, delta))
	}
	if delta > deltaMax {
		d.fail(fmt.Sprintf("desktop widgets add at most %d ticks in %ds (%.0f%% of one core)", deltaMax, secs, 100*float64(deltaMax)/float64(secs*100)),
			fmt.Sprintf("%d ticks (without %d,%d, with %d,%d, delta %d)", delta, base1, base2, with1, with2, delta))
	}
}
