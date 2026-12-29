package scenario

import (
	"fmt"
	"image"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
	"github.com/unra73d/x11-aura-go/test/desk"
)

// spec: dock/wheel
func TestDockWheel(t *testing.T) {
	d := newDesktop(t)

	// The container has no sound: a fake wpctl keeps the volume in a file.
	bin := filepath.Join(d.home, "bin")
	volumeFile := filepath.Join(d.home, "volume")
	d.must(os.MkdirAll(bin, 0o755))
	d.must(os.WriteFile(volumeFile, []byte("0.50\n"), 0o644))
	wpctl := "#!/bin/sh\n" +
		"case \"$1\" in\n" +
		"get-volume) echo \"Volume: $(cat '" + volumeFile + "')\" ;;\n" +
		"set-volume) printf '%s\\n' \"$3\" > '" + volumeFile + "' ;;\n" +
		"*) exit 1 ;;\n" +
		"esac\n"
	d.must(os.WriteFile(filepath.Join(bin, "wpctl"), []byte(wpctl), 0o755))
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	xp := namedDevice(d, "Virtual core XTEST pointer")
	m := d.mouse()
	m.give("libinput Natural Scrolling Enabled", true) // the other device has the opposite setting

	d.setConfig("session", "dock", "true")
	d.setConfig("session", "panel", "false")
	d.setConfig("dock", "item", "volume")
	d.setConfig("dock", "autohide", "false")
	d.setConfig("dock", "fill", "false")
	d.setConfig("dock", "tray", "false")
	d.setConfig("dock", "icon_size", "64")
	d.setConfig("panel", "item", "volume")
	d.setConfig("panel", "height", "40")
	d.start()
	d.must(d.Shows("aura-dock", "dock"))

	volume := func() float64 {
		b, err := os.ReadFile(volumeFile)
		if err != nil {
			return math.NaN()
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
		if err != nil {
			return math.NaN()
		}
		return v
	}
	writeVolume := func(v string) {
		d.must(os.WriteFile(volumeFile, []byte(v+"\n"), 0o644))
	}
	waitVolume := func(want float64) {
		d.Helper()
		d.until(fmt.Sprintf("the volume is %.2f", want), func() bool {
			return math.Abs(volume()-want) < 0.001
		})
	}
	waitGroup := func(want byte) {
		d.Helper()
		d.until(fmt.Sprintf("the layout is %d", want), func() bool {
			g, err := xkbGroup(d)
			return err == nil && g == want
		})
	}
	group := func() byte {
		d.Helper()
		g, err := xkbGroup(d)
		d.must(err)
		return g
	}
	scroll := func(button byte, at image.Point, gap time.Duration) {
		d.Helper()
		for _, ev := range []struct {
			kind   byte
			detail byte
		}{{xproto.MotionNotify, 0}, {xproto.ButtonPress, button}, {xproto.ButtonRelease, button}} {
			d.must(xtest.FakeInputChecked(d.X.Conn, ev.kind, ev.detail, 0, d.X.Root, int16(at.X), int16(at.Y), 0).Check())
		}
		if gap > 0 {
			time.Sleep(gap)
		}
	}
	pause := func() { time.Sleep(600 * time.Millisecond) }
	step := func(name string, f func(t *testing.T)) {
		t.Run(name, func(t *testing.T) {
			d.T = t
			f(t)
		})
	}

	step("the volume follows the hand", func(t *testing.T) {
		at := dockPoint(d)
		scroll(4, at, 0) // absent natural scrolling means off: button 4 is up
		waitVolume(0.55)
		scroll(5, at, 0)
		waitVolume(0.50)

		xp.give("libinput Natural Scrolling Enabled", false)
		scroll(4, at, 0)
		waitVolume(0.55)
		scroll(5, at, 0)
		waitVolume(0.50)

		xp.give("libinput Natural Scrolling Enabled", true)
		scroll(5, at, 0)
		waitVolume(0.55)
		scroll(4, at, 0)
		waitVolume(0.50)
	})

	step("only the device that scrolls counts", func(t *testing.T) {
		at := dockPoint(d)
		xp.give("libinput Natural Scrolling Enabled", false)
		m.give("libinput Natural Scrolling Enabled", true) // set differently
		scroll(4, at, 0)
		waitVolume(0.55)

		m.give("libinput Natural Scrolling Enabled", false)
		scroll(4, at, 0)
		waitVolume(0.60)
		m.give("libinput Natural Scrolling Enabled", true) // the other device changes just before the step
		scroll(4, at, 0)
		waitVolume(0.65)

		m.give("libinput Natural Scrolling Enabled", false)
		xp.give("libinput Natural Scrolling Enabled", true) // the scrolling device changes just before the step
		scroll(5, at, 0)
		waitVolume(0.70)
	})

	step("the volume stays between 0 and 100%", func(t *testing.T) {
		at := dockPoint(d)
		xp.give("libinput Natural Scrolling Enabled", false) // up is button 4, down is button 5
		for range 20 {
			scroll(4, at, 10*time.Millisecond)
		}
		waitVolume(1.00)
		pause()
		scroll(5, at, 0)
		waitVolume(0.95)

		pause()
		for range 25 {
			scroll(5, at, 10*time.Millisecond)
		}
		waitVolume(0.00)
		pause()
		scroll(4, at, 0)
		waitVolume(0.05)
	})

	step("the keyboard layout follows the hand around the list", func(t *testing.T) {
		d.stop()
		d.until("the dock is gone", func() bool { return len(d.Windows("aura-dock")) == 0 })
		d.setConfig("dock", "item", "keyboard")
		d.start()
		d.must(d.Shows("aura-dock", "dock"))
		d.must(desk.Run("setxkbmap", "-layout", "us,ua,de"))
		start := group()
		at := dockPoint(d)
		xp.give("libinput Natural Scrolling Enabled", false)
		m.give("libinput Natural Scrolling Enabled", true)

		scroll(5, at, 0) // down is the next layout
		waitGroup((start + 1) % 3)
		pause()
		scroll(5, at, 0)
		waitGroup((start + 2) % 3)
		pause()
		scroll(5, at, 0)
		waitGroup(start)
		pause()
		scroll(4, at, 0) // up is the previous one
		waitGroup((start + 2) % 3)
		pause()
		scroll(4, at, 0)
		waitGroup((start + 1) % 3)
		pause()
		scroll(4, at, 0)
		waitGroup(start)

		xp.give("libinput Natural Scrolling Enabled", true)
		m.give("libinput Natural Scrolling Enabled", false)
		pause()
		scroll(4, at, 0) // with natural on, hand down is button 4
		waitGroup((start + 1) % 3)
		pause()
		scroll(5, at, 0) // and hand up is button 5
		waitGroup(start)
	})

	step("a quick swipe switches the layout only once", func(t *testing.T) {
		at := dockPoint(d)
		xp.give("libinput Natural Scrolling Enabled", false)
		m.give("libinput Natural Scrolling Enabled", true)
		pause()
		before := group()
		next := (before + 1) % 3
		for range 5 {
			scroll(5, at, 25*time.Millisecond)
		}
		waitGroup(next)
		pause()
		if g := group(); g != next {
			t.Fatalf("the swipe switched again to %d, not %d", g, next)
		}
		scroll(5, at, 0)
		waitGroup((next + 1) % 3)
	})

	step("the panel does the same as the dock", func(t *testing.T) {
		d.stop()
		d.until("the dock is gone", func() bool { return len(d.Windows("aura-dock")) == 0 })
		d.setConfig("session", "dock", "false")
		d.setConfig("session", "panel", "true")
		d.setConfig("panel", "item", "volume")
		writeVolume("0.50")
		d.start()
		d.must(d.Shows("aura-dock", "panel"))
		xp.give("libinput Natural Scrolling Enabled", false)
		m.give("libinput Natural Scrolling Enabled", true)

		at := panelPoint(d)
		scroll(4, at, 0)
		waitVolume(0.55)
		scroll(5, at, 0)
		waitVolume(0.50)
		xp.give("libinput Natural Scrolling Enabled", true)
		scroll(5, at, 0)
		waitVolume(0.55)
		scroll(4, at, 0)
		waitVolume(0.50)

		d.stop()
		d.until("the panel is gone", func() bool { return len(d.Windows("aura-dock")) == 0 })
		d.setConfig("panel", "item", "keyboard")
		d.start()
		d.must(d.Shows("aura-dock", "panel"))
		d.must(desk.Run("setxkbmap", "-layout", "us,ua,de"))
		at = panelPoint(d)
		xp.give("libinput Natural Scrolling Enabled", false)
		pause()
		before := group()
		scroll(5, at, 0)
		waitGroup((before + 1) % 3)
		pause()
		scroll(4, at, 0)
		waitGroup(before)

		pause()
		before = group()
		next := (before + 1) % 3
		for range 5 {
			scroll(5, at, 25*time.Millisecond)
		}
		waitGroup(next)
		pause()
		if g := group(); g != next {
			t.Fatalf("the swipe switched again to %d, not %d", g, next)
		}
	})
}

// namedDevice is a device of the X server called name.
func namedDevice(d *desktop, name string) device {
	d.Helper()
	r, err := xproto.QueryExtension(d.X.Conn, 15, "XInputExtension").Reply()
	d.must(err)
	out, err := exec.Command("xinput", "list", "--id-only", name).Output()
	d.must(err)
	id, err := strconv.Atoi(strings.TrimSpace(string(out)))
	d.must(err)
	return device{d, r.MajorOpcode, byte(id)}
}

// xkbGroup reads the locked group of the core keyboard.
func xkbGroup(d *desktop) (byte, error) {
	ext, err := xproto.QueryExtension(d.X.Conn, 9, "XKEYBOARD").Reply()
	if err != nil {
		return 0, err
	}
	if !ext.Present {
		return 0, fmt.Errorf("the X server has no XKB")
	}
	buf := make([]byte, 8)
	buf[0] = ext.MajorOpcode
	buf[1] = 4 // XkbGetState
	xgb.Put16(buf[2:], 2)
	xgb.Put16(buf[4:], 0x0100) // XkbUseCoreKbd
	ck := d.X.Conn.NewCookie(true, true)
	d.X.Conn.NewRequest(buf, ck)
	r, err := ck.Reply()
	if err != nil {
		return 0, err
	}
	if len(r) < 32 {
		return 0, fmt.Errorf("the XKB reply is too short")
	}
	return r[13], nil
}

// rectOf is where w is on the screen.
func rectOf(d *desktop, w xproto.Window) image.Rectangle {
	d.Helper()
	g, err := xproto.GetGeometry(d.X.Conn, xproto.Drawable(w)).Reply()
	d.must(err)
	t, err := xproto.TranslateCoordinates(d.X.Conn, w, d.X.Root, 0, 0).Reply()
	d.must(err)
	at := image.Pt(int(t.DstX), int(t.DstY))
	return image.Rectangle{Min: at, Max: at.Add(image.Pt(int(g.Width), int(g.Height)))}
}

// dockPoint is the middle of the dock with one item.
// auraWindow is the largest window of the dock or the panel, not its tooltip.
func auraWindow(d *desktop) xproto.Window {
	d.Helper()
	var best xproto.Window
	var area int
	for _, w := range d.Windows("aura-dock") {
		r := rectOf(d, w)
		if r.Dx()*r.Dy() > area {
			best, area = w, r.Dx()*r.Dy()
		}
	}
	if best == 0 {
		d.Fatal("there is no aura-dock window")
	}
	return best
}

// dockPoint is the middle of the dock with one item.
func dockPoint(d *desktop) image.Point {
	d.Helper()
	r := rectOf(d, auraWindow(d))
	return r.Min.Add(r.Max).Div(2)
}

// panelPoint is the middle of the only item of the panel.
func panelPoint(d *desktop) image.Point {
	d.Helper()
	r := rectOf(d, auraWindow(d))
	if r.Dy() != 40 {
		d.Errorf("the panel is %d pixels high, not 40", r.Dy())
	}
	side := r.Dy()
	return image.Pt(r.Max.X-6-side/2, r.Min.Y+side/2)
}
