package scenario

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/unra73d/x11-aura-go/test/desk"
)

// statusArea is a generous rectangle around the status widget placed with its content top-left at.
func statusArea(d *desktop, at image.Point) image.Rectangle {
	return image.Rect(at.X-8, at.Y-8, at.X+400, at.Y+200).Intersect(screenRect(d))
}

var statusNums = regexp.MustCompile(`(?i)(\d+)[.,](\d+)\s*/\s*(\d+)[.,](\d+)`)

var statusOCRWord = regexp.MustCompile(`[A-Za-z0-9]+`)

// statusPercentShown tells whether OCR text shows the whole percent number want.
// The percent sign often disappears in OCR or is read as a stray "1", so a token with one extra "1"
// inside or after the digits is the same number; a different value is not. Parts of a decimal are ignored.
func statusPercentShown(text, want string) bool {
	text = strings.ToLower(text)
	for _, m := range statusOCRWord.FindAllStringIndex(text, -1) {
		if m[0] > 0 && (text[m[0]-1] == '.' || text[m[0]-1] == ',') {
			continue
		}
		if m[1] < len(text) && (text[m[1]] == '.' || text[m[1]] == ',') {
			continue
		}
		tok := strings.NewReplacer("l", "1", "i", "1", "o", "0").Replace(text[m[0]:m[1]])
		digits := true
		for _, r := range tok {
			if r < '0' || r > '9' {
				digits = false
				break
			}
		}
		if !digits {
			continue
		}
		if tok == want {
			return true
		}
		if len(tok) == len(want)+1 {
			for i := 1; i < len(tok); i++ {
				if tok[i] == '1' && tok[:i]+tok[i+1:] == want {
					return true
				}
			}
		}
	}
	return false
}

// readStatus reads the status text from its picture.
// Text is read from the picture only because the built-in status widget draws its strings as an SVG picture
// and gives them out by no file or D-Bus call; its place and solid bars are checked by pixels.
func readStatus(d *desktop, img *image.RGBA) (text string, hasGB bool) {
	d.Helper()
	var lines []desk.Line
	var parts []string
	add := func(ls []desk.Line) {
		for _, l := range ls {
			if strings.TrimSpace(l.Text) == "" {
				continue
			}
			lines = append(lines, l)
			parts = append(parts, l.Text)
		}
	}
	for _, psm := range []string{"6", "11"} {
		if ls, err := ocrLines(img, psm); err == nil {
			add(ls)
		}
	}
	text = strings.Join(parts, " ")
	if !statusNums.MatchString(text) {
		// The plain pass sometimes mangles the decimal values; the faint pass sees them again.
		for _, psm := range []string{"6", "11"} {
			if ls, err := ocrLinesFaint(img, psm); err == nil {
				add(ls)
			}
		}
		text = strings.Join(parts, " ")
	}
	// The small, faded GB unit is often missed or misread next to the large value; read its glyphs on their own.
	for _, l := range lines {
		if statusNums.MatchString(l.Text) {
			if hasGB = readUnitGB(d, img, l.Rect); hasGB {
				break
			}
		}
	}
	if !hasGB {
		for _, psm := range []string{"6", "11"} {
			if ls, err := ocrLinesFaint(img, psm); err == nil {
				for _, l := range ls {
					if statusNums.MatchString(l.Text) {
						if hasGB = readUnitGB(d, img, l.Rect); hasGB {
							break
						}
					}
				}
			}
		}
	}
	return text, hasGB
}

// readUnitGB finds the rightmost pair of glyphs of the value line (the unit) by their ink and reads them.
func readUnitGB(d *desktop, img *image.RGBA, band image.Rectangle) bool {
	d.Helper()
	band = band.Intersect(img.Rect)
	if band.Dy() < 4 {
		return false
	}
	// The wallpaper at the corners of the area is the brightest background; text is lighter still.
	bg := color.RGBA{}
	bgGray := -1
	for _, p := range []image.Point{{img.Rect.Min.X, img.Rect.Min.Y}, {img.Rect.Max.X - 1, img.Rect.Min.Y},
		{img.Rect.Min.X, img.Rect.Max.Y - 1}, {img.Rect.Max.X - 1, img.Rect.Max.Y - 1}} {
		c := img.RGBAAt(p.X, p.Y)
		g := (int(c.R) + int(c.G) + int(c.B)) / 3
		if g > bgGray {
			bg, bgGray = c, g
		}
	}
	bgL := (int(bg.R) + int(bg.G) + int(bg.B)) / 3
	ink := func(x, y int) bool {
		c := img.RGBAAt(x, y)
		return (int(c.R)+int(c.G)+int(c.B))/3 > bgL+20
	}
	var runs [][2]int
	start := -1
	for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
		on := false
		for y := band.Min.Y; y < band.Max.Y; y++ {
			if ink(x, y) {
				on = true
				break
			}
		}
		if on && start < 0 {
			start = x
		}
		if !on && start >= 0 {
			runs = append(runs, [2]int{start, x - 1})
			start = -1
		}
	}
	if start >= 0 {
		runs = append(runs, [2]int{start, img.Rect.Max.X - 1})
	}
	if len(runs) == 0 {
		return false
	}
	last := len(runs) - 1
	from := runs[last][0]
	for last > 0 && runs[last][0]-runs[last-1][1]-1 <= 2 {
		last--
		from = runs[last][0]
	}
	to := runs[len(runs)-1][1]
	if to-from+1 < 5 || to-from+1 > 60 {
		return false
	}
	r := image.Rect(from-2, band.Min.Y-2, to+3, band.Max.Y+2).Intersect(img.Rect)
	if r.Empty() {
		return false
	}
	crop := image.NewRGBA(r)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			crop.SetRGBA(x, y, img.RGBAAt(x, y))
		}
	}
	for _, ocr := range []func(*image.RGBA, string) ([]desk.Line, error){ocrLines, ocrLinesFaint} {
		for _, psm := range []string{"7", "6"} {
			ls, err := ocr(crop, psm)
			if err != nil {
				continue
			}
			for _, l := range ls {
				letters := strings.ToUpper(regexp.MustCompile(`[^A-Za-z]`).ReplaceAllString(l.Text, ""))
				if letters == "GB" {
					return true
				}
			}
		}
	}
	return false
}

// memoryShown parses the memory string used / total GB from status text.
func memoryShown(text string) (used, total float64, ok bool) {
	m := statusNums.FindStringSubmatch(text)
	if m == nil {
		return 0, 0, false
	}
	u, _ := strconv.ParseFloat(m[1]+"."+m[2], 64)
	t, _ := strconv.ParseFloat(m[3]+"."+m[4], 64)
	return u, t, true
}

// memMatches tells whether the status text shows used / total GB from /proc/meminfo read around the capture,
// one decimal in GiB, within rounding and the small drift between the two reads.
func memMatches(text string, hasGB bool, totalBefore, availBefore, totalAfter, availAfter uint64) bool {
	if !hasGB {
		return false
	}
	used, total, ok := memoryShown(text)
	if !ok {
		return false
	}
	toGiB := func(b uint64) float64 { return float64(b) / (1 << 30) }
	wantTotal := toGiB(totalAfter)
	usedBefore := toGiB(totalBefore - availBefore)
	usedAfter := toGiB(totalAfter - availAfter)
	lo, hi := math.Min(usedBefore, usedAfter), math.Max(usedBefore, usedAfter)
	return math.Abs(total-wantTotal) <= 0.11 && used >= lo-0.11 && used <= hi+0.11
}

// statusWait waits until the status text passes ok, with /proc/meminfo read around the capture, and returns
// the text and picture of the capture that passed.
func statusWait(d *desktop, area image.Rectangle, what string, ok func(text string, hasGB bool, totalBefore, availBefore, totalAfter, availAfter uint64) bool) (string, *image.RGBA) {
	d.Helper()
	var text string
	var img *image.RGBA
	waitFor(d, what, func() (bool, string, bool) {
		tb, ab, err := readMemInfo()
		if err != nil {
			return true, err.Error(), false
		}
		img = d.Grab(area)
		ta, aa, err := readMemInfo()
		if err != nil {
			return true, err.Error(), false
		}
		var hasGB bool
		text, hasGB = readStatus(d, img)
		good := ok(text, hasGB, tb, ab, ta, aa)
		return true, fmt.Sprintf("%q GB=%v (meminfo used %.3f..%.3f, total %.3f GiB)",
			text, hasGB, float64(tb-ab)/(1<<30), float64(ta-aa)/(1<<30), float64(ta)/(1<<30)), good
	})
	return text, img
}

// compact returns the text with spaces removed and in lower case.
func compact(text string) string {
	return strings.Join(strings.Fields(strings.ToLower(text)), "")
}

// noDuration tells whether no remaining-time text is in the status text.
func noDuration(text string) bool {
	c := compact(text)
	return !strings.Contains(c, "left") && !strings.Contains(c, "min") && !regexp.MustCompile(`\d+h`).MatchString(c)
}

// twoBars finds two solid accent bars side by side in the status picture.
func twoBars(d *desktop, img *image.RGBA) (image.Rectangle, image.Rectangle, bool) {
	var bars []image.Rectangle
	for _, r := range colorRegions(img, palette["accent"], 16, 8) {
		if r.Dy() >= 2 && r.Dy() <= 10 && r.Dx() >= 8 {
			bars = append(bars, r)
		}
	}
	if len(bars) < 2 {
		return image.Rectangle{}, image.Rectangle{}, false
	}
	for i := range bars {
		for j := range bars {
			if i == j {
				continue
			}
			a, b := bars[i], bars[j]
			if absDiff(a.Min.Y, b.Min.Y) <= 2 && absDiff(a.Dy(), b.Dy()) <= 1 && a.Max.X <= b.Min.X {
				return a, b, true
			}
		}
	}
	return image.Rectangle{}, image.Rectangle{}, false
}

// spec: desktop-widgets/status
func TestDesktopWidgetsStatus(t *testing.T) {
	d := start(t, battery())
	at := image.Pt(320, 280)
	area := statusArea(d, at)

	d.file("battery/AC/online").set("0")
	d.file("battery/BAT0/capacity").set("73")
	d.file("battery/BAT0/status").set("Discharging")
	d.file("battery/BAT0/energy_now").set("6700000")
	d.file("battery/BAT0/power_now").set("3000000")

	addDesktopWidget(d, "Status", at)
	d.patience(10 * time.Second)

	d.step("The status widget shows the battery percent, how long it will last, and memory use out of total.")
	_, img := statusWait(d, area, "73%, 2 h 14 min left and memory used / total GB from /proc/meminfo", func(text string, hasGB bool, tb, ab, ta, aa uint64) bool {
		c := compact(text)
		return statusPercentShown(text, "73") && strings.Contains(c, "2h14minleft") && memMatches(text, hasGB, tb, ab, ta, aa)
	})
	if _, _, ok := twoBars(d, img); !ok {
		d.fail("two solid accent bars side by side in the status widget", fmt.Sprint(colorRegions(img, palette["accent"], 16, 8)))
	}

	d.step(`When a charger is connected, the battery shows "charging" and no time.`)
	d.file("battery/AC/online").set("1")
	d.file("battery/BAT0/status").set("Charging")
	statusWait(d, area, "charging (lowercase) and no time, with the memory still shown", func(text string, hasGB bool, tb, ab, ta, aa uint64) bool {
		return strings.Contains(text, "charging") && noDuration(text) && memMatches(text, hasGB, tb, ab, ta, aa)
	})

	// Mains online with status "Not charging" is still plugged: charging and no time.
	d.file("battery/BAT0/status").set("Not charging")
	statusWait(d, area, "charging with mains online and status Not charging", func(text string, hasGB bool, tb, ab, ta, aa uint64) bool {
		return strings.Contains(text, "charging") && noDuration(text) && memMatches(text, hasGB, tb, ab, ta, aa)
	})
}
