package scenario

import (
	"testing"
	"time"
)

// spec: clock/time
func TestClock(t *testing.T) {
	d := start(t, dock("clock"))
	clock := d.widget()
	now := time.Now()
	month := now.Format("January 2006")
	next := time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, now.Location()).Format("January 2006")

	d.step("When a new minute begins, the clock shows it.")
	minute := time.Now().Minute()
	untilLong(d, 70*time.Second, "a new minute begins", func() bool { return time.Now().Minute() != minute })
	d.text(time.Now().Format("15:04")).isThere()

	d.step("When the user points at the clock, the tooltip shows the full date.")
	clock.point()
	d.text(time.Now().Format("Monday, 2 January 2006")).isThere()

	d.step("When the user clicks the clock, a calendar of this month opens, and today is marked.")
	clock.click()
	d.colour("accent").isThere()
	d.text(month).isThere()

	d.step("When the user clicks an arrow or scrolls, the calendar shows another month. A click on its name goes back to today.")
	d.text(month).clickAt(0.95, 0.5)
	d.text(next).isThere()
	d.text(next).click()
	d.text(month).isThere()
	d.colour("accent").isThere()
	d.text(month).scroll(down, 1)
	d.text(next).isThere()
	d.text(next).click()
	d.text(month).isThere()
	d.colour("accent").isThere()
}
