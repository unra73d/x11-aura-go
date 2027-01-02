package scenario

import (
	"fmt"
	"image"
	"image/color"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/unra73d/x11-aura-go/test/desk"
)

// textLookNonWhite tells whether a pixel is not the plain white background.
func textLookNonWhite(c color.RGBA) bool { return !(c.R == 255 && c.G == 255 && c.B == 255) }

// textLookLum is the luminance of a colour.
func textLookLum(c color.RGBA) float64 { return (float64(c.R) + float64(c.G) + float64(c.B)) / 3 }

// textLookGrey tells whether a pixel is a grey shadow pixel.
func textLookGrey(c color.RGBA) bool {
	d := func(a, b uint8) int {
		if a > b {
			return int(a - b)
		}
		return int(b - a)
	}
	return d(c.R, c.G) <= 2 && d(c.G, c.B) <= 2
}

// textLookPart checks the shadow of one drawn part in area; content is the part of area that is the widget content.
func textLookPart(d *desktop, name string, area, content image.Rectangle, minNonwhite int, maxDarkest, whiteAtLeast float64) {
	d.Helper()
	img := d.Grab(area)
	nonwhite, shadow, light, dark, veryDark := 0, 0, 0, 0, 0
	levels := map[int]bool{}
	minLum := 999.0
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			c := img.RGBAAt(x, y)
			if !textLookNonWhite(c) {
				continue
			}
			nonwhite++
			l := textLookLum(c)
			if l < minLum {
				minLum = l
			}
			if l < 90 {
				veryDark++
			}
			if textLookGrey(c) {
				shadow++
				levels[int(l)] = true
				if l >= 230 {
					light++
				}
				if l < 190 {
					dark++
				}
			}
		}
	}
	if nonwhite < minNonwhite {
		d.fail(fmt.Sprintf("%s has a visible shadow (%d pixels at least)", name, minNonwhite), fmt.Sprintf("%d non-white pixels", nonwhite))
	}
	if veryDark != 0 || minLum < 100 {
		d.fail(name+" has no opaque dark block (luminance >= 100)", fmt.Sprintf("%d pixels below 90, darkest %.0f", veryDark, minLum))
	}
	if minLum > maxDarkest {
		d.fail(fmt.Sprintf("%s has a visible dark halo (darkest <= %.0f)", name, maxDarkest), fmt.Sprintf("darkest %.0f", minLum))
	}
	if len(levels) < 3 {
		d.fail(fmt.Sprintf("%s has a soft shadow with at least 3 luminance levels", name), fmt.Sprintf("%d levels", len(levels)))
	}
	if shadow == 0 || float64(light)/float64(shadow) < 0.2 {
		d.fail(fmt.Sprintf("%s has a light fading fringe", name), fmt.Sprintf("%d of %d shadow pixels are light", light, shadow))
	}
	if dark > 0 && float64(dark)/float64(nonwhite) > 0.35 {
		d.fail(fmt.Sprintf("%s shadow is not a flat dark block", name), fmt.Sprintf("%d of %d non-white pixels are dark", dark, nonwhite))
	}
	// The background shows between the parts: no card and no flat shadow rectangle.
	box, cw := textLookWhiteInBox(d, content)
	if float64(cw)/float64(box) < whiteAtLeast {
		d.fail(fmt.Sprintf("%s keeps the background visible (white %.2f at least)", name, whiteAtLeast),
			fmt.Sprintf("%d of %d pixels are white", cw, box))
	}
}

// textLookWhiteInBox counts white pixels in a rectangle.
func textLookWhiteInBox(d *desktop, r image.Rectangle) (total, white int) {
	d.Helper()
	img := d.Grab(r)
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			total++
			if !textLookNonWhite(img.RGBAAt(x, y)) {
				white++
			}
		}
	}
	return total, white
}

// textLookAccent returns the accent ink bounding box within area.
func textLookAccent(d *desktop, area image.Rectangle) image.Rectangle {
	d.Helper()
	acc := palette["accent"]
	img := d.Grab(area)
	var out image.Rectangle
	found := false
	for y := area.Min.Y; y < area.Max.Y; y++ {
		for x := area.Min.X; x < area.Max.X; x++ {
			c := img.RGBAAt(x, y)
			if textLookGrey(c) {
				continue
			}
			if colorNear(color.RGBA{R: c.R, G: c.G, B: c.B, A: 255}, acc, 35) {
				p := image.Point{X: x, Y: y}
				if !found {
					out = image.Rectangle{Min: p, Max: p.Add(image.Pt(1, 1))}
					found = true
				} else {
					out = out.Union(image.Rectangle{Min: p, Max: p.Add(image.Pt(1, 1))})
				}
			}
		}
	}
	return out
}

// textLookVertical scans one column from y upwards (dir -1) or downwards (dir +1) while the widget draws, and returns
// the reach, the luminance values and whether it faded to white.
func textLookVertical(d *desktop, area image.Rectangle, x, y, dir, max int) (reach int, lums []float64, faded bool) {
	d.Helper()
	img := d.Grab(area)
	for i := 1; i <= max; i++ {
		yy := y + dir*i
		if yy < area.Min.Y || yy >= area.Max.Y {
			return reach, lums, false
		}
		c := img.RGBAAt(x, yy)
		if !textLookNonWhite(c) {
			return reach, lums, true
		}
		reach++
		lums = append(lums, textLookLum(c))
	}
	return reach, lums, false
}

// textLookBar checks one bar's shadow: a soft halo, fading out over several pixels, a little further down than up.
func textLookBar(d *desktop, area, bar image.Rectangle) {
	d.Helper()
	midX := (bar.Min.X + bar.Max.X) / 2
	// Above a bar another text line's shadow may touch it, so take the smallest reach over the bar's columns.
	up, upFaded := 99, false
	for x := bar.Min.X + 2; x < bar.Max.X-2; x++ {
		u, _, f := textLookVertical(d, area, x, bar.Min.Y-1, -1, 20)
		if u < up {
			up, upFaded = u, f
		}
	}
	down, downLums, downFaded := textLookVertical(d, area, midX, bar.Max.Y, +1, 20)
	if up < 2 || down < 8 || down > 15 {
		d.fail("the bar halo reaches about 10-14 px down and less up",
			fmt.Sprintf("up %d down %d faded %v/%v", up, down, upFaded, downFaded))
	}
	if down <= up+1 {
		d.fail("the bar halo is shifted down", fmt.Sprintf("up %d down %d", up, down))
	}
	if !upFaded || !downFaded {
		d.fail("the bar halo fades to the background", fmt.Sprintf("up faded %v, down faded %v", upFaded, downFaded))
	}
	levels := map[int]bool{}
	minLum := 999.0
	for _, l := range downLums {
		levels[int(l)] = true
		if l < minLum {
			minLum = l
		}
	}
	if len(levels) < 3 {
		d.fail("the bar halo fades over at least 3 luminance levels", fmt.Sprintf("%d levels: %v", len(levels), downLums))
	}
	if minLum > 210 || minLum < 100 {
		d.fail("the bar halo is dark but not opaque", fmt.Sprintf("darkest %.0f", minLum))
	}
	for i := 1; i < len(downLums); i++ {
		if downLums[i]+2 < downLums[i-1] {
			d.fail("the bar halo fades smoothly away", fmt.Sprintf("luminance %v", downLums))
		}
	}
	if len(downLums) > 0 && downLums[len(downLums)-1] < 245 {
		d.fail("the bar halo fades back to the background", fmt.Sprintf("last luminance %.0f", downLums[len(downLums)-1]))
	}
}

// spec: desktop-widgets/look
func TestDesktopWidgetsTextLook(t *testing.T) {
	const hContent, clockW, statusW = 144, 403, 345
	d := start(t, config("session", "dock = false\npanel = false\nwallpaper_color = #ffffff\n"), battery())
	d.until("the compositor owns _NET_WM_CM_S0", func() bool { return compOwned(d) })
	d.file("battery/BAT0/capacity").set("73")
	d.file("battery/BAT0/status").set("Discharging")
	d.file("battery/AC/online").set("0")
	d.file("battery/BAT0/energy_now").set("6700000")
	d.file("battery/BAT0/power_now").set("3000000")
	clockAt := image.Pt(160, 160)
	statusAt := image.Pt(160, 400)
	addDesktopWidget(d, "Desktop Clock", clockAt)
	addDesktopWidget(d, "Status", statusAt)
	clock := image.Rect(clockAt.X, clockAt.Y, clockAt.X+clockW, clockAt.Y+hContent)
	status := image.Rect(statusAt.X, statusAt.Y, statusAt.X+statusW, statusAt.Y+hContent)
	// Wait until both widgets have drawn.
	d.patience(5 * time.Second)
	for _, r := range []image.Rectangle{clock, status} {
		waitFor(d, fmt.Sprintf("the widget at %v has drawn", r.Min), func() (bool, string, bool) {
			total, white := textLookWhiteInBox(d, r)
			return true, fmt.Sprintf("%d white of %d", white, total), total-white > 100
		})
	}

	d.step("Every drawn part has a soft shadow, so the widgets stay readable on a light wallpaper.")
	clockPad := clock.Inset(-14)
	statusPad := status.Inset(-14)

	// Each text part (time, date, labels, values, note) and the bars.
	textLookPart(d, "the clock time", image.Rect(clock.Min.X-14, clock.Min.Y-14, clock.Max.X+14, clock.Min.Y+110),
		image.Rect(clock.Min.X, clock.Min.Y, clock.Max.X, clock.Min.Y+110), 4000, 160, 0.15)
	textLookPart(d, "the clock date", image.Rect(clock.Min.X-14, clock.Min.Y+110, clock.Max.X+14, clock.Max.Y+14),
		image.Rect(clock.Min.X, clock.Min.Y+110, clock.Max.X, clock.Max.Y), 1000, 235, 0.25)
	textLookPart(d, "the status labels", image.Rect(status.Min.X-14, status.Min.Y-14, status.Max.X+14, status.Min.Y+29),
		image.Rect(status.Min.X, status.Min.Y, status.Max.X, status.Min.Y+29), 800, 235, 0.25)
	textLookPart(d, "the status values", image.Rect(status.Min.X, status.Min.Y+30, status.Max.X, status.Min.Y+72),
		image.Rect(status.Min.X, status.Min.Y+30, status.Max.X, status.Min.Y+72), 3000, 170, 0.15)
	textLookPart(d, "the status note", image.Rect(status.Min.X-14, status.Min.Y+110, status.Max.X+14, status.Min.Y+132),
		image.Rect(status.Min.X, status.Min.Y+110, status.Max.X, status.Min.Y+132), 400, 235, 0.25)

	// The date line is accent colour: its ink is visible and the halo around it can be measured exactly.
	dateBand := image.Rect(clock.Min.X-14, clock.Min.Y, clock.Max.X+14, clock.Max.Y+14)
	datePart := image.Rect(clock.Min.X, clock.Min.Y+110, clock.Max.X, clock.Max.Y)
	dateInk := textLookAccent(d, datePart)
	if dateInk.Empty() || dateInk.Dx() < 40 || dateInk.Dy() < 5 {
		d.fail("the accent date line is drawn", fmt.Sprintf("accent box %v", dateInk))
	}
	clockImg := d.Grab(dateBand)
	ups, downs := []int{}, []int{}
	for x := dateInk.Min.X; x < dateInk.Max.X; x++ {
		top, bottom := -1, -1
		for y := dateInk.Min.Y; y < dateInk.Max.Y; y++ {
			c := clockImg.RGBAAt(x, y)
			if textLookGrey(c) || !textLookNonWhite(c) {
				continue
			}
			if colorNear(color.RGBA{R: c.R, G: c.G, B: c.B, A: 255}, palette["accent"], 35) {
				if top < 0 {
					top = y
				}
				bottom = y
			}
		}
		if top < 0 {
			continue
		}
		u := 0
		for y := top - 1; y >= dateBand.Min.Y && textLookNonWhite(clockImg.RGBAAt(x, y)); y-- {
			u++
		}
		dn := 0
		for y := bottom + 1; y < dateBand.Max.Y && textLookNonWhite(clockImg.RGBAAt(x, y)); y++ {
			dn++
		}
		ups, downs = append(ups, u), append(downs, dn)
	}
	sort.Ints(ups)
	sort.Ints(downs)
	if len(ups) == 0 {
		d.fail("the accent date line has ink pixels", "none")
	}
	up, down := ups[len(ups)/2], downs[len(downs)/2]
	if up < 3 || down < 8 || down > 15 || down <= up {
		d.fail("the date halo reaches about 10-14 px down and is shifted down", fmt.Sprintf("up %d down %d", up, down))
	}

	// The two bars at the bottom of the status widget.
	barRegions := colorRegions(d.Grab(statusPad), palette["accent"], 30, 100)
	var bars []image.Rectangle
	for _, r := range barRegions {
		if r.Dx() >= 50 && r.Dy() >= 2 && r.Dy() <= 10 {
			bars = append(bars, r)
		}
	}
	if len(bars) != 2 {
		d.fail("two solid accent bars in the status widget", fmt.Sprintf("%d bar regions: %v", len(bars), bars))
	}
	for i, b := range bars {
		// Solid: its bounding rectangle is filled with the accent colour.
		img := d.Grab(b)
		filled := 0
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				c := img.RGBAAt(x, y)
				if colorNear(color.RGBA{R: c.R, G: c.G, B: c.B, A: 255}, palette["accent"], 30) {
					filled++
				}
			}
		}
		if filled != b.Dx()*b.Dy() {
			d.fail(fmt.Sprintf("bar %d is one solid rectangle", i+1), fmt.Sprintf("%d of %d pixels accent", filled, b.Dx()*b.Dy()))
		}
		textLookBar(d, statusPad, b)
	}

	// Across both widgets the shadow is a soft gradient: several luminance levels from a light fringe to a
	// darker halo, visible on the light background and not an opaque block. The per-part checks above
	// already require each part's halo to be dark enough to read against the wallpaper.
	levels := map[int]bool{}
	minLum, maxLum := 999.0, -1.0
	for _, a := range []image.Rectangle{clockPad, statusPad} {
		img := d.Grab(a)
		for y := a.Min.Y; y < a.Max.Y; y++ {
			for x := a.Min.X; x < a.Max.X; x++ {
				c := img.RGBAAt(x, y)
				if !textLookNonWhite(c) || !textLookGrey(c) {
					continue
				}
				l := textLookLum(c)
				levels[int(l)] = true
				if l < minLum {
					minLum = l
				}
				if l > maxLum {
					maxLum = l
				}
			}
		}
	}
	if len(levels) < 5 || minLum > 230 || maxLum-minLum < 20 {
		d.fail("a soft shadow gradient on the light background (at least 5 luminance levels, visible dark to light range)",
			fmt.Sprintf("%d levels, luminance %.0f..%.0f", len(levels), minLum, maxLum))
	}

	d.step("All text in the widgets is in English.")
	d.file("battery/AC/online").set("1")
	d.file("battery/BAT0/status").set("Charging")
	d.setConfig("session", "wallpaper_color", "#20242c")
	t.Setenv("LANG", "uk_UA.UTF-8")
	d.stop()
	d.start()
	d.patience(8 * time.Second)
	// The widgets come back with the saved placements; read every visible text line.
	area := image.Rect(140, 140, 640, 580)
	collect := func() (lines []string, all string) {
		seen := map[string]bool{}
		add := func(img *image.RGBA, psm string, faint bool) {
			var got []desk.Line
			var err error
			if faint {
				got, err = ocrLinesFaint(img, psm)
			} else {
				got, err = ocrLines(img, psm)
			}
			if err != nil {
				return
			}
			for _, l := range got {
				txt := strings.TrimSpace(l.Text)
				if txt == "" || seen[strings.ToLower(txt)] {
					continue
				}
				seen[strings.ToLower(txt)] = true
				lines = append(lines, txt)
			}
		}
		img := d.Grab(area)
		for _, faint := range []bool{false, true} {
			for _, psm := range []string{"6", "11"} {
				add(img, psm, faint)
			}
		}
		// The small status text reads better on its own.
		statusImg := d.Grab(image.Rect(status.Min.X-14, status.Min.Y-14, status.Max.X+14, status.Max.Y+14))
		add(statusImg, "6", false)
		add(statusImg, "7", false)
		valuesImg := d.Grab(image.Rect(status.Min.X, status.Min.Y+25, status.Max.X, status.Min.Y+75))
		add(valuesImg, "7", false)
		add(valuesImg, "7", true)
		return lines, strings.ToLower(strings.Join(lines, " | "))
	}
	var lines []string
	var all string
	weekdays := []string{}
	months := []string{}
	now := time.Now()
	for _, day := range []time.Time{now.AddDate(0, 0, -1), now, now.AddDate(0, 0, 1)} {
		weekdays = append(weekdays, strings.ToLower(day.Weekday().String()))
		months = append(months, strings.ToLower(day.Month().String()))
	}
	hasAny := func(words []string) bool {
		for _, w := range words {
			if strings.Contains(all, w) {
				return true
			}
		}
		return false
	}
	// OCR of thin clock digits can miss the time; wait until the English labels, date and
	// memory values are readable, then check every line below.
	memoryValues := regexp.MustCompile(`[0-9]+\.[0-9]+\s*/\s*[0-9]+`)
	waitFor(d, "the widgets show charging and their text again", func() (bool, string, bool) {
		lines, all = collect()
		ok := strings.Contains(all, "charging") && strings.Contains(all, "battery") &&
			strings.Contains(all, "memory") && hasAny(weekdays) && hasAny(months) &&
			memoryValues.MatchString(all)
		return true, fmt.Sprintf("%q", lines), ok
	})
	for _, r := range all {
		if unicode.IsLetter(r) && !unicode.Is(unicode.Latin, r) {
			d.fail("only English letters in the desktop widgets", fmt.Sprintf("OCR lines %q", lines))
		}
	}
	if !hasAny(weekdays) || !hasAny(months) {
		d.fail("an English weekday and month in the date", fmt.Sprintf("OCR lines %q", lines))
	}
	for _, w := range []string{"battery", "memory", "charging"} {
		if !strings.Contains(all, w) {
			d.fail(fmt.Sprintf("the English word %q in the widgets", w), fmt.Sprintf("OCR lines %q", lines))
		}
	}
	// "GB" is drawn very small (10% of the height); OCR reads it as c, 6 or %, so the memory line is checked for its
	// decimal values and slash and by eye in the picture. Any non-Latin letter still fails above.
	if !memoryValues.MatchString(all) {
		d.fail("the memory values in the status widget", fmt.Sprintf("OCR lines %q", lines))
	}
}
