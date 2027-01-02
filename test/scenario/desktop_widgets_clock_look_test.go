package scenario

import (
	"fmt"
	"image"
	"image/color"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

var (
	clockLookText    = color.RGBA{0xee, 0xee, 0xee, 0xff}
	clockLookAccent  = color.RGBA{0xff, 0x00, 0xff, 0xff}
	clockLookAccent2 = color.RGBA{0x00, 0xff, 0x00, 0xff}
)

// clockLookChannelDiff is the difference of two colour channels.
func clockLookChannelDiff(a, b uint8) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

// clockLookChanged tells whether two pixels differ enough to be part of something drawn over the wallpaper.
func clockLookChanged(a, b color.RGBA) bool {
	return clockLookChannelDiff(a.R, b.R) > 8 || clockLookChannelDiff(a.G, b.G) > 8 ||
		clockLookChannelDiff(a.B, b.B) > 8
}

// clockLookInkMasks finds the pixels that changed from before to after and have the text or the accent colour.
func clockLookInkMasks(before, after *image.RGBA, accent color.RGBA, tol int) (text, acc []bool) {
	r := after.Rect
	w, h := r.Dx(), r.Dy()
	text, acc = make([]bool, w*h), make([]bool, w*h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			px, py := r.Min.X+x, r.Min.Y+y
			c, b := after.RGBAAt(px, py), before.RGBAAt(px, py)
			if !clockLookChanged(c, b) {
				continue
			}
			i := y*w + x
			if colorNear(c, clockLookText, tol) {
				text[i] = true
			}
			if colorNear(c, accent, tol) {
				acc[i] = true
			}
		}
	}
	return text, acc
}

// clockLookBand is one horizontal line of ink on the screen.
type clockLookBand struct {
	y0, y1, x0, x1 int // y1 and x1 are exclusive, in screen coordinates
}

// clockLookBands groups the ink pixels of the masks into lines, top to bottom.
func clockLookBands(r image.Rectangle, masks ...[]bool) []clockLookBand {
	w, h := r.Dx(), r.Dy()
	row := make([]int, h)
	for y := 0; y < h; y++ {
		for _, m := range masks {
			if m == nil {
				continue
			}
			for x := 0; x < w; x++ {
				if m[y*w+x] {
					row[y]++
				}
			}
		}
	}
	var bands []clockLookBand
	for y := 0; y < h; {
		if row[y] < 2 {
			y++
			continue
		}
		y0 := y
		for y < h && row[y] >= 2 {
			y++
		}
		y1 := y
		b := clockLookBand{y0: r.Min.Y + y0, y1: r.Min.Y + y1, x0: r.Max.X, x1: r.Min.X}
		for yy := y0; yy < y1; yy++ {
			for x := 0; x < w; x++ {
				hit := false
				for _, m := range masks {
					if m != nil && m[yy*w+x] {
						hit = true
						break
					}
				}
				if hit {
					xx := r.Min.X + x
					if xx < b.x0 {
						b.x0 = xx
					}
					if xx+1 > b.x1 {
						b.x1 = xx + 1
					}
				}
			}
		}
		if b.x1 > b.x0 {
			bands = append(bands, b)
		}
	}
	return bands
}

// clockLookMaskBounds returns the bounding box and count of the mask's pixels within the screen rows y0..y1.
func clockLookMaskBounds(r image.Rectangle, mask []bool, y0, y1 int) (image.Rectangle, int) {
	w := r.Dx()
	box := image.Rectangle{Min: image.Pt(r.Max.X, y1), Max: image.Pt(r.Min.X, y0)}
	n := 0
	for y := y0; y < y1; y++ {
		for x := 0; x < w; x++ {
			if yy := y - r.Min.Y; yy >= 0 && yy < r.Dy() && mask[yy*w+x] {
				px := r.Min.X + x
				box.Min.X, box.Min.Y = min(box.Min.X, px), min(box.Min.Y, y)
				box.Max.X, box.Max.Y = max(box.Max.X, px+1), max(box.Max.Y, y+1)
				n++
			}
		}
	}
	if n == 0 {
		return image.Rectangle{}, 0
	}
	return box, n
}

// clockLookStemWidth measures the width of vertical strokes of the mask in rows y0..y1: columns whose longest run
// of ink is at least two fifths of the line height, grouped where they touch.
func clockLookStemWidth(r image.Rectangle, mask []bool, y0, y1 int) (int, []int) {
	w := r.Dx()
	maxRun := make([]int, w)
	for x := 0; x < w; x++ {
		cur, best := 0, 0
		for y := y0; y < y1; y++ {
			yy := y - r.Min.Y
			if yy < 0 || yy >= r.Dy() {
				continue
			}
			if mask[yy*w+x] {
				cur++
				best = max(best, cur)
			} else {
				cur = 0
			}
		}
		maxRun[x] = best
	}
	threshold := (y1 - y0) * 2 / 5
	var widths []int
	for x := 0; x < w; {
		if maxRun[x] < threshold {
			x++
			continue
		}
		x0 := x
		for x < w && maxRun[x] >= threshold {
			x++
		}
		widths = append(widths, x-x0)
	}
	if len(widths) == 0 {
		return 0, nil
	}
	sorted := append([]int(nil), widths...)
	sort.Ints(sorted)
	return sorted[len(sorted)/2], widths
}

// clockLookDigits keeps only the digits of s.
func clockLookDigits(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// clockLookReadTime reads the clock time from the picture and checks it against the current HH:MM.
func clockLookReadTime(d *desktop, r image.Rectangle) string {
	d.Helper()
	deadline := time.Now().Add(8 * time.Second)
	var seen []string
	for time.Now().Before(deadline) {
		before, after := time.Now(), time.Now()
		img := d.Grab(r)
		after = time.Now()
		wants := map[string]bool{clockLookDigits(before.Format("15:04")): true, clockLookDigits(after.Format("15:04")): true}
		for _, psm := range []string{"7", "11"} {
			lines, err := ocrLines(img, psm)
			if err != nil {
				continue
			}
			for _, l := range lines {
				seen = append(seen, l.Text)
				digits := clockLookDigits(l.Text)
				if wants[digits] {
					return l.Text
				}
				for want := range wants {
					// Thin digits are read wrongly now and then; a leading thin 1 may be dropped.
					if len(digits) == len(want)-1 && strings.HasSuffix(want, digits) {
						return l.Text
					}
				}
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	d.fail("the clock time to read as current "+time.Now().Format("15:04"), fmt.Sprintf("%v", seen))
	return ""
}

// clockLookDateMatches tells whether text is the lowercase English date of one of the times, with any separator.
func clockLookDateMatches(text string, times ...time.Time) bool {
	if text != strings.ToLower(text) {
		return false
	}
	n := norm(text)
	for _, t := range times {
		want := strings.ToLower(t.Weekday().String()) + " " + strconv.Itoa(t.Day()) + " " + strings.ToLower(t.Month().String())
		if n == want {
			return true
		}
	}
	return false
}

// clockLookReadDate reads the small date line and checks it against today's lowercase English date.
func clockLookReadDate(d *desktop, r image.Rectangle) string {
	d.Helper()
	deadline := time.Now().Add(8 * time.Second)
	var seen []string
	for time.Now().Before(deadline) {
		before := time.Now()
		img := d.Grab(r)
		after := time.Now()
		for _, psm := range []string{"7", "6", "11"} {
			lines, err := ocrLines(img, psm)
			if err != nil {
				continue
			}
			for _, l := range lines {
				seen = append(seen, l.Text)
				if clockLookDateMatches(l.Text, before, after) {
					return l.Text
				}
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	d.fail("the date line as today's lowercase English weekday, day and month",
		fmt.Sprintf("%v (want %q)", seen, strings.ToLower(time.Now().Format("Monday 2 January"))))
	return ""
}

// spec: desktop-widgets/look
func TestDesktopWidgetsClockLook(t *testing.T) {
	d := start(t,
		config("session", "compositor = auto\n"),
		config("theme", "accent = #ff00ff\n"))

	const height = 144
	const width = 403 // floor(2.8 * 144), the medium clock
	at := image.Pt(200, 200)
	area := image.Rect(at.X-20, at.Y-20, at.X+width+20, at.Y+height+20)
	before := d.Grab(area)

	d.step("The clock shows the time in large, truly thin digits.")
	placeWaitCompositor(d)
	addDesktopWidget(d, "Desktop Clock", at)
	after := waitFor(d, "the desktop clock draws over the wallpaper", func() (*image.RGBA, string, bool) {
		img := d.Grab(area)
		n := pixelsDifferent(before, img)
		return img, fmt.Sprint(n) + " changed pixels", n > 50
	})
	textMask, accentMask := clockLookInkMasks(before, after, clockLookAccent, 55)
	bands := clockLookBands(area, textMask, accentMask)
	r := after.Rect
	t.Logf("clock look bands: %+v", bands)
	if len(bands) < 2 {
		d.fail("a time line and a date line in the clock", fmt.Sprintf("%+v", bands))
	}
	timeBand, dateBand := bands[0], bands[len(bands)-1]
	timeBounds, timePixels := clockLookMaskBounds(r, textMask, timeBand.y0, timeBand.y1)
	if timePixels == 0 {
		d.fail("text-coloured digits in the time line", fmt.Sprintf("%+v", timeBand))
	}
	digitH := timeBounds.Dy()
	timeOCR := clockLookReadTime(d, image.Rect(area.Min.X, max(area.Min.Y, timeBand.y0-4), area.Max.X, min(area.Max.Y, timeBand.y1+4)))
	stem, widths := clockLookStemWidth(r, textMask, timeBounds.Min.Y, timeBounds.Max.Y)
	t.Logf("clock look time: ocr=%q bounds=%v pixels=%d digitH=%d stem=%d widths=%v", timeOCR, timeBounds, timePixels, digitH, stem, widths)
	if stem == 0 {
		d.fail("vertical stems in the time digits", fmt.Sprintf("widths %v", widths))
	}
	if ratio := float64(stem) / float64(digitH); ratio > 0.06 {
		d.fail(fmt.Sprintf("a truly thin digit stem of at most 6%% of the digit height %d (at most %d px)", digitH, digitH*6/100),
			fmt.Sprintf("stem %d px, %.1f%%", stem, ratio*100))
	}
	if digitH < height*45/100 || digitH > height*80/100 {
		d.fail(fmt.Sprintf("a large time font of about 0.82 of the %.0f px height (digits about 0.5-0.75 H tall)", float64(height)),
			fmt.Sprintf("digit height %d px", digitH))
	}
	_, accentTimePixels := clockLookMaskBounds(r, accentMask, timeBand.y0, timeBand.y1)
	accentBox, _ := clockLookMaskBounds(r, accentMask, timeBand.y0, timeBand.y1)
	t.Logf("clock look colon: accent pixels=%d box=%v", accentTimePixels, accentBox)
	if accentTimePixels < 10 {
		d.fail("the colon in the accent colour", fmt.Sprintf("%d accent pixels", accentTimePixels))
	}
	if accentBox.Dx() > timeBounds.Dx()*35/100 {
		d.fail("the colon as a narrow part between the hour and the minute", accentBox.String())
	}

	d.step("Under the time, the date is small, in lowercase, in the accent colour of the theme.")
	dateOCR := clockLookReadDate(d, image.Rect(area.Min.X, max(area.Min.Y, dateBand.y0-4), area.Max.X, min(area.Max.Y, dateBand.y1+4)))
	dateH := dateBand.y1 - dateBand.y0
	dateAccent, dateAccentPixels := clockLookMaskBounds(r, accentMask, dateBand.y0, dateBand.y1)
	_, dateTextPixels := clockLookMaskBounds(r, textMask, dateBand.y0, dateBand.y1)
	t.Logf("clock look date: ocr=%q band=%+v h=%d accent=%d text=%d accentBox=%v", dateOCR, dateBand, dateH, dateAccentPixels, dateTextPixels, dateAccent)
	if dateBand.y0 < timeBand.y0 || dateBand.y0 > timeBand.y1+height*20/100 {
		d.fail("the date line directly below the time line", fmt.Sprintf("time %+v, date %+v", timeBand, dateBand))
	}
	if dateH*2 > digitH {
		d.fail("a date line smaller than half the time line", fmt.Sprintf("date %d px, time %d px", dateH, digitH))
	}
	if dateH < height*4/100 || dateH > height*14/100 {
		d.fail("a small date font of about 0.095 H", fmt.Sprintf("date line %d px", dateH))
	}
	if dateAccentPixels < 15 || dateTextPixels*4 > dateAccentPixels {
		d.fail("the date ink in the theme accent #ff00ff, not the text colour",
			fmt.Sprintf("%d accent pixels, %d text pixels", dateAccentPixels, dateTextPixels))
	}

	// Extra: changing the theme accent changes the clock date without a new login, keeping its place and size.
	d.cfg("theme").set("accent = #00ff00\n")
	reload(d)
	after2 := waitFor(d, "the date takes the new theme accent", func() (*image.RGBA, string, bool) {
		img := d.Grab(area)
		_, newAcc := clockLookInkMasks(before, img, clockLookAccent2, 55)
		bands2 := clockLookBands(area, newAcc)
		if len(bands2) == 0 {
			return img, "no new accent pixels", false
		}
		last := bands2[len(bands2)-1]
		n := 0
		for y := last.y0; y < last.y1; y++ {
			for x := area.Min.X; x < area.Max.X; x++ {
				if y >= area.Min.Y && y < area.Max.Y && newAcc[(y-area.Min.Y)*area.Dx()+(x-area.Min.X)] {
					n++
				}
			}
		}
		return img, fmt.Sprintf("%d new accent pixels", n), n >= 15
	})
	text2, acc2 := clockLookInkMasks(before, after2, clockLookAccent2, 55)
	_, oldAcc := clockLookInkMasks(before, after2, clockLookAccent, 55)
	bands2 := clockLookBands(area, text2, acc2)
	t.Logf("clock look after accent change: bands=%+v", bands2)
	if len(bands2) < 2 {
		d.fail("the time and date lines after the theme accent change", fmt.Sprintf("%+v", bands2))
	}
	time2, date2 := bands2[0], bands2[len(bands2)-1]
	if time2.y0 != timeBand.y0 || time2.y1 != timeBand.y1 || date2.y0 != dateBand.y0 || date2.y1 != dateBand.y1 {
		d.fail("the clock keeps its place and size after the theme accent change",
			fmt.Sprintf("before time %+v date %+v, after time %+v date %+v", timeBand, dateBand, time2, date2))
	}
	_, newDateAccent := clockLookMaskBounds(area, acc2, date2.y0, date2.y1)
	_, oldDateAccent := clockLookMaskBounds(area, oldAcc, date2.y0, date2.y1)
	if newDateAccent < 15 || oldDateAccent*4 > newDateAccent {
		d.fail("the date ink in the new accent #00ff00, the old #ff00ff gone",
			fmt.Sprintf("%d new accent pixels, %d old accent pixels", newDateAccent, oldDateAccent))
	}
}
