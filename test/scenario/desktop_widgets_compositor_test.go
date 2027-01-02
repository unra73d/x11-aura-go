package scenario

import (
	"fmt"
	"image"
	"image/color"
	"strings"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
)

// compOwned tells whether a compositor owns _NET_WM_CM_S0 on the test X server.
func compOwned(d *desktop) bool {
	r, err := xproto.GetSelectionOwner(d.X.Conn, d.X.Atom("_NET_WM_CM_S0")).Reply()
	return err == nil && r.Owner != 0
}

// compNear tells whether two rectangles are within tol pixels.
func compNear(a, b image.Rectangle, tol int) bool {
	abs := func(x int) int {
		if x < 0 {
			return -x
		}
		return x
	}
	return abs(a.Min.X-b.Min.X) <= tol && abs(a.Min.Y-b.Min.Y) <= tol &&
		abs(a.Max.X-b.Max.X) <= tol && abs(a.Max.Y-b.Max.Y) <= tol
}

// compSmallWindows lists the viewable windows over area other than the full-screen wallpaper window.
func compSmallWindows(d *desktop, area image.Rectangle) []xproto.Window {
	screen := screenRect(d)
	var out []xproto.Window
	var walk func(w xproto.Window, depth int)
	walk = func(w xproto.Window, depth int) {
		r, err := xproto.QueryTree(d.X.Conn, w).Reply()
		if err != nil {
			return
		}
		for _, c := range r.Children {
			a, err := xproto.GetWindowAttributes(d.X.Conn, c).Reply()
			if err != nil || a.MapState != xproto.MapStateViewable {
				continue
			}
			rr := rectOf(d, c)
			if rr.Overlaps(area) && !screen.In(rr) {
				out = append(out, c)
			}
			if depth < 3 {
				walk(c, depth+1)
			}
		}
	}
	walk(d.X.Root, 0)
	return out
}

// compWallpaper checks that every pixel of area has the colour of the plain wallpaper.
func compWallpaper(d *desktop, area image.Rectangle, wall color.RGBA) {
	d.Helper()
	img := d.Grab(area)
	bad, total := 0, 0
	var at image.Point
	var got color.RGBA
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			total++
			c := img.RGBAAt(x, y)
			if !colorNear(color.RGBA{R: c.R, G: c.G, B: c.B, A: 255}, wall, 3) {
				if bad == 0 {
					at, got = image.Pt(x, y), c
				}
				bad++
			}
		}
	}
	if bad > 0 {
		d.fail(fmt.Sprintf("wallpaper colour #%02x%02x%02x over %v", wall.R, wall.G, wall.B, area),
			fmt.Sprintf("%d of %d pixels differ, e.g. %v at %v", bad, total, got, at))
	}
}

// spec: desktop-widgets/wall
func TestDesktopWidgetsCompositor(t *testing.T) {
	const wallHex = "#203040"
	wall := color.RGBA{R: 0x20, G: 0x30, B: 0x40, A: 0xff}
	d := start(t, dock("clock"),
		config("session", "dock = true\npanel = false\nwallpaper_color = "+wallHex+"\n"),
		desktopWidgets("deskred"))
	d.until("the compositor owns _NET_WM_CM_S0", func() bool { return compOwned(d) })
	compWallpaper(d, image.Rect(600, 300, 600+1, 300+1), wall) // the plain wallpaper is drawn

	p := image.Pt(780, 420)
	addDesktopWidget(d, "deskred", p)
	content := d.deskColour("red").wait()
	d.stop()

	// The widget is unmapped and nothing is drawn while no compositor runs.
	drawLog := d.file("deskred")
	drawLog.set("")
	d.setConfig("session", "compositor", "none")

	d.step("When no compositor runs, the desktop shows no widgets.")
	d.start()
	if compOwned(d) {
		d.fail("no compositor", "a compositor owns _NET_WM_CM_S0")
	}
	d.patience(8 * time.Second)
	d.deskColour("red").isGone()
	compWallpaper(d, content.Inset(-20).Intersect(screenRect(d)), wall)
	if bad := compSmallWindows(d, content.Inset(-20)); len(bad) != 0 {
		d.fail(fmt.Sprintf("no viewable widget window over %v", content), fmt.Sprintf("%d viewable windows", len(bad)))
	}
	time.Sleep(1500 * time.Millisecond)
	if got := strings.TrimSpace(drawLog.text()); got != "" {
		d.fail("no widget draw while no compositor runs", fmt.Sprintf("draw log: %q", got))
	}
	if len(d.Windows("aura-dock")) == 0 {
		d.fail("the dock is still there", "no aura-dock window")
	}
	probe := openPlainWindow(d, "compositor probe", image.Pt(100, 150), image.Pt(220, 140), palette["purple"])
	img := d.Grab(probe.Rect().Inset(5))
	if c := img.RGBAAt(img.Rect.Min.X, img.Rect.Min.Y); !colorNear(color.RGBA{R: c.R, G: c.G, B: c.B, A: 255}, palette["purple"], 3) {
		d.fail("the window manager still shows a plain window", fmt.Sprintf("colour %v", c))
	}
	probe.Close()
	if !d.X.WindowManager() {
		d.fail("the window manager still runs", "no window manager")
	}
	reload(d)

	// Extra: compositor dies and returns while the widget is visible.
	d.stepName, d.limit = "extra: compositor dies and returns while a widget is visible", 0
	d.patience(8 * time.Second)
	comp := startCompositor(d)
	d.deskColour("red").isThere()
	got := d.deskColour("red").wait()
	if !compNear(got, content, 2) {
		d.fail(fmt.Sprintf("the widget back at %v", content), got.String())
	}
	d.must(comp.Process.Kill())
	comp.Wait()
	d.deskColour("red").isGone()
	compWallpaper(d, content.Inset(-20).Intersect(screenRect(d)), wall)
	d.until("no compositor after it died", func() bool { return !compOwned(d) })

	comp = startCompositor(d)
	d.deskColour("red").isThere()
	got = d.deskColour("red").wait()
	if !compNear(got, content, 2) {
		d.fail(fmt.Sprintf("the same widget again at %v", content), got.String())
	}

	// Extra: losing the compositor in edit mode removes the widget and cross and turns edit mode off;
	// the compositor returning shows the widget again without edit icons until Edit is picked again.
	d.stepName, d.limit = "extra: losing the compositor in edit mode turns it off and it is not restored", 0
	d.patience(8 * time.Second)
	screen := screenRect(d)
	topRight := image.Rect(screen.Max.X-180, screen.Min.Y, screen.Max.X, screen.Min.Y+120)
	compWallpaper(d, topRight, wall)
	baseTR := d.Grab(topRight)
	redTop := image.Rect(content.Min.X, content.Min.Y, content.Min.X+24, content.Min.Y+24)
	baseRedTop := d.Grab(redTop)
	editEnter(d, content)
	cross := waitFor(d, "the cross shows at the top-right in edit mode", func() (image.Rectangle, string, bool) {
		c := diffBox(baseTR, d.Grab(topRight))
		return c, fmt.Sprint(c), !c.Empty()
	})
	_ = cross
	if n := pixelsDifferent(baseRedTop, d.Grab(redTop)); n <= 10 {
		d.fail("the trash icon shows on the widget in edit mode", fmt.Sprintf("%d pixels changed", n))
	}

	d.must(comp.Process.Kill())
	comp.Wait()
	d.until("no compositor after it died in edit mode", func() bool { return !compOwned(d) })
	d.deskColour("red").isGone()
	compWallpaper(d, topRight, wall)
	compWallpaper(d, content.Inset(-20).Intersect(screen), wall)
	if bad := compSmallWindows(d, topRight); len(bad) != 0 {
		d.fail("no cross window while no compositor", fmt.Sprintf("%d viewable windows", len(bad)))
	}
	if bad := compSmallWindows(d, content.Inset(-20).Intersect(screen)); len(bad) != 0 {
		d.fail("no widget window while no compositor", fmt.Sprintf("%d viewable windows", len(bad)))
	}

	comp = startCompositor(d)
	got = waitFor(d, "the red widget returns after the compositor returns", func() (image.Rectangle, string, bool) {
		r, ok := d.deskContent("red")
		return r, fmt.Sprint(r, ok), ok && compNear(r, content, 2)
	})
	if !compNear(got, content, 2) {
		d.fail(fmt.Sprintf("the widget back at %v", content), got.String())
	}
	waitFor(d, "the cross stays gone after the compositor returns", func() (bool, string, bool) {
		tr := d.Grab(topRight)
		diff := pixelsDifferent(baseTR, tr)
		return true, fmt.Sprintf("%d pixels differ in the top-right", diff), diff == 0
	})
	waitFor(d, "the trash icon stays gone after the compositor returns", func() (bool, string, bool) {
		diff := pixelsDifferent(baseRedTop, d.Grab(redTop))
		return true, fmt.Sprintf("%d pixels differ at the widget top-left", diff), diff == 0
	})
	// The widget menu is the normal one-row Edit menu, and a normal drag does not move it.
	_, mr := openWidgetPopup(d, content)
	if rows := menuRowBandsIn(d, mr); len(rows) != 1 {
		d.fail("a one-row normal widget menu after the compositor returns", fmt.Sprintf("%d rows in %v", len(rows), mr))
	}
	closeWidgetPopup(d, content, mr)
	drag(d, mid(content), mid(content).Add(image.Pt(-140, 160)))
	time.Sleep(400 * time.Millisecond)
	if r, ok := d.deskContent("red"); !ok || !compNear(r, content, 2) {
		d.fail("the widget stays at "+content.String()+" after a normal drag", fmt.Sprint(r, ok))
	}
	d.patience(0)
}
