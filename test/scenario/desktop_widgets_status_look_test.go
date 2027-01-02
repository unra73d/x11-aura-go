package scenario

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"testing"
	"time"
)

// spec: desktop-widgets/look
func TestDesktopWidgetsStatusLook(t *testing.T) {
	d := start(t, battery(), config("session", "dock = false\npanel = false\nwallpaper = aura\n"))
	d.file("battery/BAT0/capacity").set("73")
	d.file("battery/BAT0/status").set("Discharging")
	d.file("battery/BAT0/energy_now").set("6700000")
	d.file("battery/BAT0/power_now").set("3000000")

	screen := screenRect(d)
	var before *image.RGBA
	d.until("the static wallpaper is drawn and still", func() bool {
		a := d.Grab(screen)
		time.Sleep(300 * time.Millisecond)
		b := d.Grab(screen)
		if pixelsDifferent(a, b) != 0 {
			return false
		}
		seen := map[color.RGBA]bool{}
		for y := screen.Min.Y; y < screen.Max.Y; y += 8 {
			for x := screen.Min.X; x < screen.Max.X; x += 8 {
				seen[b.RGBAAt(x, y)] = true
				if len(seen) > 16 {
					before = b
					return true
				}
			}
		}
		return false
	})

	absV := func(n int) int {
		if n < 0 {
			return -n
		}
		return n
	}
	near := func(a, b color.RGBA, tol int) bool {
		return absV(int(a.R)-int(b.R)) <= tol && absV(int(a.G)-int(b.G)) <= tol && absV(int(a.B)-int(b.B)) <= tol
	}

	statusAt := image.Pt(300, 240)
	statusBox := image.Rect(statusAt.X, statusAt.Y, statusAt.X+345, statusAt.Y+144)
	clockAt := image.Pt(300, 450)
	clockBox := image.Rect(clockAt.X, clockAt.Y, clockAt.X+403, clockAt.Y+144)
	cellW := float64(statusBox.Dx()-1) / 2
	memRatio := func() float64 {
		total, avail, err := readMemInfo()
		d.must(err)
		used := uint64(0)
		if total > avail {
			used = total - avail
		}
		return float64(used) / float64(total)
	}
	barsIn := func(frame *image.RGBA) []image.Rectangle {
		img := frame.SubImage(statusBox).(*image.RGBA)
		return colorRegions(img, palette["accent"], 16, 8)
	}
	var frame1, frame2 *image.RGBA
	var regs1, regs2 []image.Rectangle
	var mem1, mem2 float64
	barFits := func(dx int, ratio float64) bool {
		return absV(dx-int(math.Round(ratio*cellW))) <= 2
	}
	barsFit := func(r []image.Rectangle, batRatio, memRatio float64) bool {
		if len(r) != 2 {
			return false
		}
		for i := range r {
			for j := range r {
				if i != j && barFits(r[i].Dx(), batRatio) && barFits(r[j].Dx(), memRatio) {
					return true
				}
			}
		}
		return false
	}

	d.step("The status widget has a solid bar, not in pieces, for the battery and one for the memory.")
	addDesktopWidget(d, "Status", statusAt)
	d.until("the status widget draws two solid accent bars matching memory", func() bool {
		frame := d.Grab(screen)
		if pixelsDifferent(before.SubImage(statusBox).(*image.RGBA), frame.SubImage(statusBox).(*image.RGBA)) <= 100 {
			return false
		}
		r := barsIn(frame)
		if len(r) != 2 {
			return false
		}
		time.Sleep(300 * time.Millisecond)
		again := d.Grab(screen)
		r = barsIn(again)
		mem := memRatio()
		if !barsFit(r, 0.73, mem) {
			return false
		}
		frame1, regs1, mem1 = again, r, mem
		return true
	})

	// After the battery charge changes to 30%, one bar shrinks to 30%: that one is the battery.
	d.file("battery/BAT0/capacity").set("30")
	d.until("the battery bar shrinks to 30% and the memory bar matches memory", func() bool {
		frame := d.Grab(screen)
		r := barsIn(frame)
		mem := memRatio()
		if !barsFit(r, 0.30, mem) {
			return false
		}
		frame2, regs2, mem2 = frame, r, mem
		return true
	})

	// Identify the battery bar by its big shrink and the memory bar as the other one.
	bat1, bat2, memBar1, memBar2 := -1, -1, -1, -1
	for i := range regs1 {
		for j := range regs2 {
			if absV(regs1[i].Min.X-regs2[j].Min.X) <= 2 && absV(regs1[i].Min.Y-regs2[j].Min.Y) <= 2 {
				if regs1[i].Dx()-regs2[j].Dx() > 30 {
					bat1, bat2 = i, j
				} else {
					memBar1, memBar2 = i, j
				}
			}
		}
	}
	if bat1 < 0 || memBar1 < 0 {
		d.fail("one bar to shrink and one to keep its place", fmt.Sprintf("%v then %v", regs1, regs2))
	}
	checkFill := func(what string, got int, want float64, tol float64) {
		if math.Abs(float64(got)-want) > tol {
			d.fail(fmt.Sprintf("%s fill %.1f px (±%.0f)", what, want, tol), fmt.Sprintf("%d px", got))
		}
	}
	checkFill("battery 73%", regs1[bat1].Dx(), 0.73*cellW, 2.5)
	checkFill("battery 30%", regs2[bat2].Dx(), 0.30*cellW, 2.5)
	checkFill("memory first", regs1[memBar1].Dx(), mem1*cellW, 2.5)
	checkFill("memory second", regs2[memBar2].Dx(), mem2*cellW, 2.5)

	type bar struct {
		frame *image.RGBA
		r     image.Rectangle
	}
	var all []bar
	for _, r := range regs1 {
		all = append(all, bar{frame1, r})
	}
	for _, r := range regs2 {
		all = append(all, bar{frame2, r})
	}
	for _, b := range all {
		if b.r.Dx() <= b.r.Dy() {
			d.fail("a solid horizontal bar wider than tall", fmt.Sprintf("%v", b.r))
		}
		if b.r.Max.Y > statusBox.Max.Y || b.r.Min.Y < statusBox.Max.Y-20 {
			d.fail("the bars at the bottom of the status box", fmt.Sprintf("%v in %v", b.r, statusBox))
		}
		bad := 0
		for y := b.r.Min.Y; y < b.r.Max.Y; y++ {
			for x := b.r.Min.X; x < b.r.Max.X; x++ {
				if !near(b.frame.RGBAAt(x, y), palette["accent"], 16) {
					bad++
				}
			}
		}
		if bad != 0 {
			d.fail(fmt.Sprintf("the whole bar %v solid accent", b.r), fmt.Sprintf("%d pixels differ", bad))
		}
	}
	// Side by side, each over a full-width track.
	for _, pair := range [][2]image.Rectangle{{regs1[0], regs1[1]}, {regs2[0], regs2[1]}} {
		left, right := pair[0], pair[1]
		if right.Min.X < left.Min.X {
			left, right = right, left
		}
		if left.Max.X > right.Min.X || left.Min.Y != right.Min.Y || left.Max.Y != right.Max.Y {
			d.fail("two bars side by side on one row", fmt.Sprintf("%v and %v", left, right))
		}
	}
	for _, br := range []struct {
		frame *image.RGBA
		r     image.Rectangle
	}{{frame1, regs1[0]}, {frame2, regs2[0]}} {
		y := (br.r.Min.Y + br.r.Max.Y) / 2
		changed := 0
		for x := statusBox.Min.X; x < statusBox.Max.X; x++ {
			if !near(br.frame.RGBAAt(x, y), before.RGBAAt(x, y), 2) {
				changed++
			}
		}
		if changed*100 < statusBox.Dx()*95 {
			d.fail("the bottom bars span full cell width tracks", fmt.Sprintf("%d of %d pixels changed", changed, statusBox.Dx()))
		}
	}

	d.step("No widget has a card or a dark spot behind its text.")
	addDesktopWidget(d, "Desktop Clock", clockAt)
	var builtins *image.RGBA
	d.until("the clock draws next to the status", func() bool {
		frame := d.Grab(screen)
		old := before.SubImage(clockBox).(*image.RGBA)
		if pixelsDifferent(old, frame.SubImage(clockBox).(*image.RGBA)) <= 100 {
			return false
		}
		time.Sleep(250 * time.Millisecond)
		again := d.Grab(screen)
		if pixelsDifferent(old, again.SubImage(clockBox).(*image.RGBA)) <= 100 {
			return false
		}
		builtins = again
		return true
	})

	gaps := map[string]map[image.Point]bool{}
	for name, box := range map[string]image.Rectangle{"clock": clockBox, "status": statusBox} {
		same, total := 0, 0
		maxRowChanged := 0.0
		mask := map[image.Point]bool{}
		equalRow := func(y int) int {
			n := 0
			for x := box.Min.X; x < box.Max.X; x++ {
				if near(builtins.RGBAAt(x, y), before.RGBAAt(x, y), 4) {
					n++
				}
			}
			return n
		}
		hasChanged := func(from, to int) bool {
			for y := from; y < to; y++ {
				if equalRow(y) < box.Dx() {
					return true
				}
			}
			return false
		}
		// The bars of the status fill its bottom rows; leave them out of the row test.
		rowLimit := box.Max.Y - 12
		gapRow := false
		for y := box.Min.Y; y < box.Max.Y; y++ {
			sameOnRow := equalRow(y)
			for x := box.Min.X; x < box.Max.X; x++ {
				total++
				if near(builtins.RGBAAt(x, y), before.RGBAAt(x, y), 4) {
					same++
					mask[image.Pt(x, y)] = true
				}
			}
			if y < rowLimit {
				if f := float64(box.Dx()-sameOnRow) / float64(box.Dx()); f > maxRowChanged {
					maxRowChanged = f
				}
			}
			if sameOnRow*100 >= box.Dx()*85 && y > box.Min.Y && y < box.Max.Y-1 &&
				hasChanged(box.Min.Y, y) && hasChanged(y+1, box.Max.Y) {
				gapRow = true
			}
		}
		gaps[name] = mask
		if same*2 < total {
			d.fail(fmt.Sprintf("the %s has no card behind its text (over half its box is plain wallpaper)", name),
				fmt.Sprintf("%d of %d pixels equal wallpaper", same, total))
		}
		if maxRowChanged > 0.9 {
			d.fail(fmt.Sprintf("the %s has no filled plate behind its text", name),
				fmt.Sprintf("%.0f%% of a text row differs from wallpaper", maxRowChanged*100))
		}
		if !gapRow {
			d.fail(fmt.Sprintf("a gap between the lines of the %s shows wallpaper", name),
				fmt.Sprintf("no mostly-unchanged row between drawn rows in %v", box))
		}
		for _, p := range []image.Point{
			box.Min.Add(image.Pt(2, 2)),
			image.Pt(box.Max.X-3, box.Min.Y+2),
		} {
			if !near(builtins.RGBAAt(p.X, p.Y), before.RGBAAt(p.X, p.Y), 4) {
				d.fail(fmt.Sprintf("the %s corner at %v shows wallpaper", name, p),
					fmt.Sprintf("before %v after %v", before.RGBAAt(p.X, p.Y), builtins.RGBAAt(p.X, p.Y)))
			}
		}
	}

	// Extra: changing the theme font redraws the visible status with the new font, in the same place and size.
	d.stepName, d.limit = "extra: changing the theme font redraws the visible status with the new font", 0
	d.patience(8 * time.Second)
	labelBox := image.Rect(statusBox.Min.X, statusBox.Min.Y, statusBox.Max.X, statusBox.Min.Y+statusBox.Dy()/5)
	beforeFont := d.Grab(labelBox)
	win := deskWidgetWindow(d, image.Rect(statusAt.X+1, statusAt.Y+1, statusAt.X+2, statusAt.Y+2))
	winRect := d.Rect(win)
	d.setConfig("theme", "font", "/usr/share/fonts/truetype/dejavu/DejaVuSansMono.ttf")
	waitFor(d, "the visible status redraws with the new font", func() (bool, string, bool) {
		after := d.Grab(labelBox)
		changed := pixelsDifferent(beforeFont, after)
		stillDrawn := pixelsDifferent(before.SubImage(labelBox).(*image.RGBA), after)
		return true, fmt.Sprintf("%d pixels changed, %d from wallpaper", changed, stillDrawn),
			changed > 50 && stillDrawn > 50
	})
	nowWin := d.Rect(deskWidgetWindow(d, image.Rect(statusAt.X+1, statusAt.Y+1, statusAt.X+2, statusAt.Y+2)))
	if absV(nowWin.Min.X-winRect.Min.X) > 2 || absV(nowWin.Min.Y-winRect.Min.Y) > 2 ||
		absV(nowWin.Max.X-winRect.Max.X) > 2 || absV(nowWin.Max.Y-winRect.Max.Y) > 2 {
		d.fail(fmt.Sprintf("the status widget staying at %v", winRect), nowWin.String())
	}
	d.deskColourIn("accent", statusBox).isThere()
	d.patience(0)

	// With the live sky the gaps in the widgets show the moving sky, not a constant dark spot.
	d.setConfig("session", "wallpaper", "aura-live")
	d.until("the gaps of the widgets show the moving sky", func() bool {
		a := d.Grab(screen)
		time.Sleep(1200 * time.Millisecond)
		b := d.Grab(screen)
		for name := range gaps {
			changed, total := 0, 0
			for p := range gaps[name] {
				total++
				c1, c2 := a.RGBAAt(p.X, p.Y), b.RGBAAt(p.X, p.Y)
				if absV(int(c1.R)-int(c2.R)) > 4 || absV(int(c1.G)-int(c2.G)) > 4 || absV(int(c1.B)-int(c2.B)) > 4 {
					changed++
				}
			}
			if changed*10 < total {
				return false
			}
		}
		return true
	})
}
