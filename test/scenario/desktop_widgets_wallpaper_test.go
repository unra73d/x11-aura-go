package scenario

import (
	"fmt"
	"image"
	"image/color"
	"testing"
	"time"
)

// spec: desktop-widgets/wall
func TestDesktopWidgetsWallpaper(t *testing.T) {
	d := start(t, widgets("deskdots"),
		config("session", "dock = false\npanel = false\nwallpaper = aura\n"))
	d.until("the compositor owns _NET_WM_CM_S0", func() bool { return compOwned(d) })
	screen := screenRect(d)
	// Let the compositor paint the root once (it may wait for a first window) before the baseline.
	wake := openPlainWindow(d, "wake", image.Pt(1200, 750), image.Pt(30, 30), palette["blue"])
	d.until("the wake window shows through the compositor", func() bool {
		r := wake.Rect()
		return !colorBounds(d.Grab(r), palette["blue"], 16).Empty()
	})
	wake.Close()

	// Wait for the static northern-lights wallpaper to be drawn and still.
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

	d.step("The wallpaper stays visible behind and around everything a widget draws; no square appears.")
	at := image.Pt(300, 220)
	addDesktopWidget(d, "Desk Dots", at)

	var first, second image.Rectangle
	d.until("the two red dots appear", func() bool {
		regs := d.deskColourRegions("red", 16)
		if len(regs) != 2 {
			return false
		}
		first, second = regs[0], regs[1]
		if second.Min.X < first.Min.X || second.Min.Y < first.Min.Y {
			first, second = second, first
		}
		return true
	})
	// The fixture draws dots at (6,6) and (w-16,h-16) of its content box.
	box := image.Rect(first.Min.X-6, first.Min.Y-6, second.Max.X+6, second.Max.Y+6)
	if box.Dx() < 40 || box.Dy() < 40 {
		d.fail("a large transparent box around the two dots", fmt.Sprintf("content box %v", box))
	}
	changed := func(a, b *image.RGBA) (bad int, at image.Point) {
		for y := box.Min.Y; y < box.Max.Y; y++ {
			for x := box.Min.X; x < box.Max.X; x++ {
				p := image.Pt(x, y)
				if p.In(first.Inset(-28)) || p.In(second.Inset(-28)) {
					continue
				}
				if !wallpaperPixNear(a.RGBAAt(x, y), b.RGBAAt(x, y), 4) {
					bad++
					if bad == 1 {
						at = p
					}
				}
			}
		}
		return bad, at
	}

	// Let the desktop menu close and the compositor settle before comparing the wallpaper.
	var after *image.RGBA
	d.until("the wallpaper and dots are still", func() bool {
		a := d.Grab(screen)
		time.Sleep(250 * time.Millisecond)
		b := d.Grab(screen)
		if pixelsDifferent(a, b) != 0 {
			return false
		}
		after = b
		return true
	})
	// Stars in the static sky can differ by a few levels between frames of the compositor;
	// a card or square would change almost every pixel of the box.
	if bad, p := changed(before, after); bad > box.Dx()*box.Dy()/50 {
		d.fail("the wallpaper inside the widget's transparent area, not a square/card",
			fmt.Sprintf("%d of %d pixels differ, first at %v: before %v after %v", bad, box.Dx()*box.Dy(), p, before.RGBAAt(p.X, p.Y), after.RGBAAt(p.X, p.Y)))
	}

	// Gaps around the built-in clock and status show wallpaper, not a plate.
	clockAt := image.Pt(500, 220)
	addDesktopWidget(d, "Desktop Clock", clockAt)
	statusAt := image.Pt(500, 430)
	addDesktopWidget(d, "Status", statusAt)
	clockBox := image.Rect(clockAt.X, clockAt.Y, clockAt.X+403, clockAt.Y+144)
	statusBox := image.Rect(statusAt.X, statusAt.Y, statusAt.X+345, statusAt.Y+144)
	var builtins *image.RGBA
	d.until("the built-in clock and status draw and stay", func() bool {
		img := d.Grab(screen)
		for _, b := range []image.Rectangle{clockBox, statusBox} {
			old := before.SubImage(b).(*image.RGBA)
			if pixelsDifferent(old, img.SubImage(b).(*image.RGBA)) <= 100 {
				return false
			}
		}
		time.Sleep(250 * time.Millisecond)
		again := d.Grab(screen)
		for _, b := range []image.Rectangle{clockBox, statusBox} {
			old := before.SubImage(b).(*image.RGBA)
			if pixelsDifferent(old, again.SubImage(b).(*image.RGBA)) <= 100 {
				return false
			}
		}
		builtins = again
		return true
	})
	for name, b := range map[string]image.Rectangle{"clock": clockBox, "status": statusBox} {
		same, total := 0, 0
		for y := b.Min.Y; y < b.Max.Y; y++ {
			for x := b.Min.X; x < b.Max.X; x++ {
				total++
				if wallpaperPixNear(builtins.RGBAAt(x, y), before.RGBAAt(x, y), 4) {
					same++
				}
			}
		}
		if same*10 < total {
			d.fail(fmt.Sprintf("the %s gaps show wallpaper (at least 10%% of its box unchanged)", name),
				fmt.Sprintf("%d of %d pixels equal wallpaper", same, total))
		}
	}

	// With the live sky, the gaps inside the dot widget show the moving sky.
	d.setConfig("session", "wallpaper", "aura-live")
	transparent := func(a, b *image.RGBA) (changed, total int) {
		for y := box.Min.Y; y < box.Max.Y; y++ {
			for x := box.Min.X; x < box.Max.X; x++ {
				p := image.Pt(x, y)
				if p.In(first.Inset(-28)) || p.In(second.Inset(-28)) {
					continue
				}
				total++
				c1, c2 := a.RGBAAt(x, y), b.RGBAAt(x, y)
				if wallpaperAbs(int(c1.R)-int(c2.R)) > 4 || wallpaperAbs(int(c1.G)-int(c2.G)) > 4 || wallpaperAbs(int(c1.B)-int(c2.B)) > 4 {
					changed++
				}
			}
		}
		return changed, total
	}
	var moved, total int
	d.until("the live sky shows through the transparent widget", func() bool {
		a := d.Grab(screen)
		time.Sleep(1200 * time.Millisecond)
		b := d.Grab(screen)
		moved, total = transparent(a, b)
		return moved > total/10
	})
}

func wallpaperPixNear(a, b color.RGBA, tol int) bool {
	return wallpaperAbs(int(a.R)-int(b.R)) <= tol && wallpaperAbs(int(a.G)-int(b.G)) <= tol && wallpaperAbs(int(a.B)-int(b.B)) <= tol
}

func wallpaperAbs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}
