package scenario

import (
	"fmt"
	"image"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/test/desk"
)

// spec: desktop-widgets/status
func TestDesktopWidgetsStatusChange(t *testing.T) {
	d := start(t, battery(), config("session", "dock = false\npanel = false\n"))
	d.file("battery/AC/online").set("0")
	d.file("battery/BAT0/capacity").set("73")
	d.file("battery/BAT0/status").set("Discharging")
	d.file("battery/BAT0/energy_now").set("6700000")
	d.file("battery/BAT0/power_now").set("3000000")

	// The status widget draws no solid colour patch, so find its window as the new viewable window at the click.
	viewable := func() map[xproto.Window]image.Rectangle {
		out := map[xproto.Window]image.Rectangle{}
		var walk func(w xproto.Window, depth int)
		walk = func(w xproto.Window, depth int) {
			r, err := xproto.QueryTree(d.X.Conn, w).Reply()
			if err != nil {
				return
			}
			for _, c := range r.Children {
				a, err := xproto.GetWindowAttributes(d.X.Conn, c).Reply()
				if err == nil && a.MapState == xproto.MapStateViewable {
					if rr := d.Rect(c); !rr.Empty() {
						out[c] = rr
					}
				}
				if depth < 3 {
					walk(c, depth+1)
				}
			}
		}
		walk(d.X.Root, 0)
		return out
	}

	place := image.Pt(280, 240)
	before := viewable()
	addDesktopWidget(d, "Status", place)
	var win xproto.Window
	var winRect image.Rectangle
	waitFor(d, fmt.Sprintf("a status widget window at %v", place), func() (bool, string, bool) {
		var best xproto.Window
		var br image.Rectangle
		for w, r := range viewable() {
			if _, existed := before[w]; existed {
				continue
			}
			if !place.In(r) || r.Dx() < 40 || r.Dy() < 40 || r.Dx() >= screenRect(d).Dx() {
				continue
			}
			if best == 0 || r.Dx()*r.Dy() < br.Dx()*br.Dy() {
				best, br = w, r
			}
		}
		if best == 0 {
			return true, "no new widget window at the pointer", false
		}
		win, winRect = best, br
		return true, fmt.Sprint(br), true
	})
	content := winRect.Inset(14)

	// Reading the displayed values: they are text in the widget, so OCR of the widget area is the only way.
	widgetText := func() string {
		var out []string
		img := d.Grab(content)
		for _, read := range []func(*image.RGBA, string) ([]desk.Line, error){ocrLines, ocrLinesFaint} {
			for _, psm := range []string{"6", "11"} {
				lines, err := read(img, psm)
				if err != nil {
					continue
				}
				for _, l := range lines {
					out = append(out, l.Text)
				}
			}
		}
		return strings.Join(out, "\n")
	}
	compact := func(s string) string { return strings.ReplaceAll(norm(s), " ", "") }
	phrase := func(text, want string) bool { return strings.Contains(compact(text), compact(want)) }
	percentRe := regexp.MustCompile(`[0-9]+\s*%`)
	// The unit "GB" is short, faded text that OCR takes for "%" or "6"; the one-decimal numbers read well.
	memRe := regexp.MustCompile(`(?i)([0-9]+\.[0-9])[ \t]*/[ \t]*([0-9]+\.[0-9])[ \t]*([A-Za-z%0-9]{1,3})`)
	memAnyRe := regexp.MustCompile(`[0-9]+[.,][0-9]\s*/\s*[0-9]+[.,][0-9][ \t]*[^\s]*`)
	parseMemory := func(text string) (used, total float64, ok bool) {
		m := memRe.FindStringSubmatch(text)
		if m == nil {
			return 0, 0, false
		}
		u, err1 := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
		tt, err2 := strconv.ParseFloat(strings.ReplaceAll(m[2], ",", "."), 64)
		return u, tt, err1 == nil && err2 == nil
	}
	// expectMemory waits until the widget shows used / total GB matching /proc/meminfo at that moment.
	expectMemory := func(what string) float64 {
		d.Helper()
		var gotUsed float64
		waitFor(d, "the status memory text "+what, func() (bool, string, bool) {
			text := widgetText()
			u, tt, ok := parseMemory(text)
			if !ok {
				return true, fmt.Sprintf("no one-decimal used / total GB in %q", text), false
			}
			totalB, availB, err := readMemInfo()
			if err != nil {
				return true, err.Error(), false
			}
			wantUsed := float64(totalB-availB) / (1 << 30)
			wantTotal := float64(totalB) / (1 << 30)
			if math.Abs(u-wantUsed) > 0.12 || math.Abs(tt-wantTotal) > 0.12 {
				return true, fmt.Sprintf("shows %.1f / %.1f GB, meminfo says %.2f / %.2f GB (text %q)",
					u, tt, wantUsed, wantTotal, text), false
			}
			gotUsed = u
			return true, "", true
		})
		return gotUsed
	}
	accentBars := func() []image.Rectangle {
		return colorRegions(d.Grab(content), palette["accent"], 16, 8)
	}

	d.step("When the battery charge or the memory use changes, the widget shows the new values.")
	d.patience(20 * time.Second)

	waitFor(d, "the status shows 73% and 2 h 14 min left", func() (bool, string, bool) {
		text := widgetText()
		ok := statusPercentShown(text, "73") && phrase(text, "2 h 14 min left")
		return true, strconv.Quote(text), ok
	})
	usedBefore := expectMemory("before the allocation")

	// (a) The battery drops to 20% with 45 minutes left.
	d.file("battery/BAT0/capacity").set("20")
	d.file("battery/BAT0/energy_now").set("2250000")
	d.file("battery/BAT0/power_now").set("3000000")
	waitFor(d, "the status shows 20% and 45 min left, without the old battery values", func() (bool, string, bool) {
		text := widgetText()
		ok := statusPercentShown(text, "20") && phrase(text, "45 min left") &&
			!statusPercentShown(text, "73") && !phrase(text, "2 h 14 min left")
		return true, strconv.Quote(text), ok
	})

	// (b) More memory is used and kept.
	holdMemory(d)
	usedAfter := expectMemory("after the allocation")
	if math.Abs(usedAfter-usedBefore) < 0.05 {
		d.fail("the memory value to change after allocating", fmt.Sprintf("%.1f GB before, %.1f GB after", usedBefore, usedAfter))
	}
	d.patience(0)

	d.step("When the computer has no battery, the status widget shows only the memory.")
	d.patience(20 * time.Second)

	// Confirm battery and memory are both there before taking the battery away.
	waitFor(d, "the status with battery and memory visible", func() (bool, string, bool) {
		text := widgetText()
		ok := phrase(text, "Battery") && phrase(text, "Memory") && statusPercentShown(text, "20") && phrase(text, "45 min left")
		return true, strconv.Quote(text), ok
	})
	if bars := accentBars(); len(bars) != 2 {
		d.fail("two bars with a battery", fmt.Sprint(bars))
	}

	d.file("battery/BAT0").remove()
	d.file("battery/BAT1").remove()

	waitFor(d, "the status with only memory and no battery words", func() (bool, string, bool) {
		text := widgetText()
		c := compact(text)
		// The unit of the memory value may be read as a percent sign, so take the memory value out first.
		rest := memAnyRe.ReplaceAllString(text, " ")
		noBattery := !strings.Contains(c, "battery") && !strings.Contains(c, "charging") &&
			!strings.Contains(c, "left") && !percentRe.MatchString(rest)
		ok := noBattery && strings.Contains(c, "memory")
		return true, strconv.Quote(text), ok
	})
	expectMemory("without a battery")
	if bars := accentBars(); len(bars) != 1 {
		d.fail("only the memory bar left without a battery", fmt.Sprint(bars))
	} else {
		totalB, availB, err := readMemInfo()
		d.must(err)
		fraction := float64(totalB-availB) / float64(totalB)
		got := float64(bars[0].Dx()) / float64(content.Dx())
		if math.Abs(got-fraction) > 0.05 {
			d.fail(fmt.Sprintf("the memory bar to fill the whole widget width (%.2f of it)", fraction),
				fmt.Sprintf("%.2f of the content width, bar %v", got, bars[0]))
		}
	}
	if got := d.Rect(win); got != winRect {
		d.fail(fmt.Sprintf("the widget staying at %v", winRect), fmt.Sprint(got))
	}
	d.patience(0)
}
