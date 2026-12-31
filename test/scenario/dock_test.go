package scenario

import (
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// spec: dock/wheel
func TestDockWheel(t *testing.T) {
	d := start(t, dock("wheel"), panel("right", "wheel"), widgets("wheel"))
	dockWheel := d.bar("dock").colour("red")
	panelWheel := d.bar("panel").colour("red")

	d.step("When the hand goes up, the widget gets up, whether the device has natural scrolling or not.")
	wheelFollowsHand(d, dockWheel)

	d.step("When another device is set up differently, only the one that scrolls counts.")
	onlyScrollingCounts(d, dockWheel)

	d.step("When the setting of the device has just changed, the next step follows the new one.")
	changeCounts(d, dockWheel)

	d.step("When the bar is the panel, all this is the same as in the dock.")
	wheelFollowsHand(d, panelWheel)
	onlyScrollingCounts(d, panelWheel)
	changeCounts(d, panelWheel)
}

// turn scrolls w as the hand goes, and expects the widget to have got that direction.
func turn(d *desktop, w *thing, up bool) {
	d.Helper()
	got := d.file("wheel")
	got.remove()
	w.scroll(up, 1)
	want := "down"
	if up {
		want = "up"
	}
	got.is(want)
}

// wheelFollowsHand turns the wheel both ways, with the natural scrolling of the pointer off and on.
func wheelFollowsHand(d *desktop, w *thing) {
	pointer := d.pointer()
	for _, natural := range []bool{false, true} {
		pointer.setNatural(natural)
		turn(d, w, up)
		turn(d, w, down)
	}
}

// onlyScrollingCounts sets the other device the opposite way, before each turn of the pointer's wheel.
func onlyScrollingCounts(d *desktop, w *thing) {
	pointer, mouse := d.pointer(), d.mouse()
	pointer.setNatural(false)
	mouse.setNatural(true)
	turn(d, w, up)
	turn(d, w, down)
	pointer.setNatural(true)
	mouse.setNatural(false)
	turn(d, w, up)
	turn(d, w, down)
}

// changeCounts changes the pointer's setting and turns the wheel at once: the new setting must count.
func changeCounts(d *desktop, w *thing) {
	pointer := d.pointer()
	pointer.setNatural(false)
	turn(d, w, up)
	pointer.setNatural(true)
	turn(d, w, up)
	pointer.setNatural(false)
	turn(d, w, up)
}

// spec: dock/screenshot
func TestDockScreenshot(t *testing.T) {
	d := start(t, dock("probe"), widgets("probe"))
	bar := d.bar("dock")
	top := bar.wait().Min.Y // the menus and popups of the dock open above it, where the dock gives no words

	d.step("When a menu of a bar is open, Print takes a screenshot that shows it.")
	bar.colour("red").click(right)
	d.text("Run it").isThere()
	pic := askedShot(d, bar)
	d.inPicture(above(pic, top), "Run it")

	d.step("When a popup of a widget is open, Print does the same.")
	bar.colour("blue").click()
	d.colour("purple").isThere()
	pic = askedShot(d, bar)
	if colorBounds(above(pic, top), palette["purple"], 16).Empty() {
		d.fail("the purple popup above the dock in the picture", "no purple")
	}

	d.step("When it is Shift+Print, the picture is of the active window, as always.")
	d.colour("purple").isGone()
	s := &screen{T: t, x: d.X}
	win := s.open("shot", image.Pt(400, 300), nil)
	s.until("the window is active", s.isActive(win))
	s.until("the window has its frame", func() bool { return len(d.X.Prop32(win, "_NET_FRAME_EXTENTS")) == 4 })
	e := d.X.Prop32(win, "_NET_FRAME_EXTENTS") // left, right, top, bottom: the frame is part of the window the user sees
	want := s.rect(win).Size().Add(image.Pt(int(e[0]+e[1]), int(e[2]+e[3])))
	bar.colour("red").click(right)
	d.text("Run it").isThere()
	pic = shot(d, func() { d.Key("Shift", "Print") })
	if got := pic.Rect.Size(); got != want {
		d.fail(fmt.Sprintf("a picture of the window with its frame, %v", want), fmt.Sprint(got))
	}
}

// askedShot presses Print, which darkens the screen and asks, waits until the screen has come to rest, and takes the whole screen with Return.
func askedShot(d *desktop, bar *thing) *image.RGBA {
	return shot(d, func() {
		bar.changes(func() { d.Key("Print") })
		full := image.Rect(0, 0, 1<<15, 1<<15)
		d.patience(10 * time.Second)
		prev := d.Grab(full)
		waitFor(d, "the screen comes to rest", func() (bool, string, bool) {
			time.Sleep(time.Second)
			now := d.Grab(full)
			same := pixelsDifferent(prev, now) == 0
			prev = now
			return true, "still changing", same
		})
		d.Key("Return")
	})
}

// shot forgets the old pictures, does what opens the editor, clicks OK, and waits for the picture it saved.
func shot(d *desktop, do func()) *image.RGBA {
	d.Helper()
	dir := filepath.Join(d.home, "Pictures", "Screenshots")
	d.must(os.RemoveAll(dir))
	do()
	shotLabel(d, waitEditor(d), "OK").click()
	return waitFor(d, "a screenshot is saved", func() (*image.RGBA, string, bool) {
		files, _ := filepath.Glob(filepath.Join(dir, "*.png"))
		if len(files) == 0 {
			return nil, "none", false
		}
		f, err := os.Open(files[0])
		d.must(err)
		defer f.Close()
		src, err := png.Decode(f)
		if err != nil {
			return nil, "an unfinished file", false
		}
		img := image.NewRGBA(src.Bounds())
		draw.Draw(img, img.Rect, src, src.Bounds().Min, draw.Src)
		return img, "", true
	})
}

// above is the part of the picture over the top of the bar.
func above(pic *image.RGBA, top int) *image.RGBA {
	return pic.SubImage(image.Rect(pic.Rect.Min.X, pic.Rect.Min.Y, pic.Rect.Max.X, top)).(*image.RGBA)
}

// inPicture fails unless OCR reads the words s somewhere in the picture.
func (d *desktop) inPicture(pic *image.RGBA, s string) {
	d.Helper()
	q := strings.ReplaceAll(norm(s), " ", "")
	var read []string
	for _, psm := range []string{"6", "11"} {
		lines, err := ocrLines(pic, psm)
		d.must(err)
		for _, line := range lines {
			if strings.Contains(strings.ReplaceAll(norm(line.Text), " ", ""), q) {
				return
			}
			read = append(read, line.Text)
		}
	}
	d.fail(fmt.Sprintf("the words %q in the picture", s), fmt.Sprintf("%q", read))
}
