// Smoke uses every program of a running Aura session like a person would, and tells what did not work. It types
// and clicks, so it is only for a test screen: see distros.sh.
package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

type tester struct {
	x      *ui.X
	out    string
	failed int
	shots  int
	first  xproto.Keycode
	keys   []xproto.Keysym
	per    int
}

func main() {
	out := flag.String("out", "", "folder for pictures")
	sure := flag.Bool("yes", false, "really type and click on this screen")
	login := flag.String("login", "", "only log in at the window of LightDM, with this password")
	flag.Parse()
	if !*sure {
		fmt.Fprintln(os.Stderr, "smoke types and clicks on the screen of DISPLAY. Use -yes on a test screen.")
		os.Exit(2)
	}
	x, err := ui.Open()
	if err != nil {
		fmt.Println("FAIL the screen:", err)
		os.Exit(1)
	}
	xtest.Init(x.Conn)
	x.Events()
	t := &tester{x: x, out: *out}
	s := xproto.Setup(x.Conn)
	t.first = s.MinKeycode
	m, err := xproto.GetKeyboardMapping(x.Conn, s.MinKeycode, byte(s.MaxKeycode-s.MinKeycode+1)).Reply()
	if err != nil {
		fmt.Println("FAIL the keyboard:", err)
		os.Exit(1)
	}
	t.keys, t.per = m.Keysyms, int(m.KeysymsPerKeycode)
	if *login != "" {
		t.login(*login)
	} else {
		t.all()
	}
	fmt.Printf("RESULT %d failed\n", t.failed)
	if t.failed > 0 {
		os.Exit(1)
	}
}

// login goes through the login window into a session.
func (t *tester) login(password string) {
	t.check("login window", func() error { return t.shows("aura-greeter", "login") })
	t.check("login with a wrong password", func() error {
		t.typeText("no-" + password)
		t.key("Return")
		time.Sleep(4 * time.Second) // PAM lets everybody wait
		if len(t.windows("aura-greeter")) == 0 {
			return errors.New("the login window is gone")
		}
		t.picture("login wrong")
		return nil
	})
	t.check("login", func() error {
		t.typeText(password)
		t.key("Return")
		if err := t.gone("aura-greeter"); err != nil {
			return err
		}
		return t.dock()
	})
}

// dock shows it: it hides at the left edge.
func (t *tester) dock() error {
	g, err := xproto.GetGeometry(t.x.Conn, xproto.Drawable(t.x.Root)).Reply()
	if err != nil {
		return err
	}
	t.fake(xproto.MotionNotify, 0, 200, int(g.Height)/2)
	t.fake(xproto.MotionNotify, 0, 0, int(g.Height)/2)
	defer t.fake(xproto.MotionNotify, 0, int(g.Width)/2, int(g.Height)/2)
	return t.shows("aura-dock", "")
}

func (t *tester) all() {
	home, _ := os.UserHomeDir()
	docs := conf.UserFolder("DOCUMENTS", "Documents")
	os.MkdirAll(docs, 0o755)
	picture := filepath.Join(home, "picture.png")
	drawPicture(picture)

	t.check("dock", t.dock)
	t.check("light with sound", t.light)
	t.check("desktop menu", func() error {
		t.click(300, 300, 3) // away from the dock
		defer t.key("Escape")
		return t.shows("aura-menu", "")
	})
	t.check("search by hotkey", func() error {
		t.key("Alt", "space")
		defer t.key("Escape")
		return t.shows("aura-run", "")
	})
	t.check("search starts a program", func() error {
		if err := run("aura-run", "-show"); err != nil {
			return err
		}
		if err := t.shows("aura-run", ""); err != nil {
			return err
		}
		t.typeText("calculator")
		time.Sleep(300 * time.Millisecond)
		t.key("Return")
		if err := t.shows("aura-calc", ""); err != nil {
			return err
		}
		t.typeText("6*7")
		t.key("Return")
		t.key("Control", "q")
		return t.gone("aura-calc")
	})
	t.check("calculator without a window", func() error {
		b, err := exec.Command("aura-calc", "2(3+4)+10%").CombinedOutput()
		if s := strings.TrimSpace(string(b)); err != nil || !strings.HasSuffix(s, "15.4") {
			return fmt.Errorf("%q %v", s, err)
		}
		return nil
	})
	t.check("notepad saves a file", func() error {
		return t.with("aura-notes", nil, func() error {
			t.typeText("hello server")
			t.key("Control", "s")
			if err := t.shows("aura-files", ""); err != nil {
				return err
			}
			t.typeText("smoke")
			t.key("Return")
			return until("the file was not written", func() bool {
				b, _ := os.ReadFile(filepath.Join(docs, "smoke.txt"))
				return string(b) == "hello server"
			})
		})
	})
	t.check("notepad remembers", func() error {
		return t.with("aura-notes", nil, func() error {
			return until("the tab is lost", func() bool { return strings.Contains(t.title("aura-notes"), "smoke.txt") })
		})
	})
	t.check("files, and a second window", func() error {
		return t.with("aura-files", []string{docs}, func() error {
			t.key("Control", "n")
			defer run("pkill", "-f", "aura-files|aura files")
			return until("no second window", func() bool { return len(t.windows("aura-files")) == 2 })
		})
	})
	t.check("pictures", func() error {
		return t.with("aura-view", []string{picture}, func() error {
			return until("the picture is not shown", func() bool { return strings.Contains(t.title("aura-view"), "picture.png") })
		})
	})
	t.check("settings, only once", func() error {
		return t.with("aura-settings", nil, func() error {
			first := t.windows("aura-settings")[0]
			t.x.Ask(first, "WM_CHANGE_STATE", 3) // minimize
			if err := until("it is not minimized", func() bool { return t.x.HasAtom(first, "_NET_WM_STATE", "_NET_WM_STATE_HIDDEN") }); err != nil {
				return err
			}
			if err := run("aura-settings", "-page", "Dock"); err != nil {
				return err
			}
			if n := len(t.windows("aura-settings")); n != 1 {
				return fmt.Errorf("%d windows", n)
			}
			return until("it is not in front", func() bool {
				v := t.x.Prop32(t.x.Root, "_NET_ACTIVE_WINDOW")
				return len(v) > 0 && v[0] == uint32(first)
			})
		})
	})
	for _, p := range []string{"Look", "Dock", "Panel", "Notifications", "Search and windows", "Screens", "Aura", "Voice", "Hotkeys", "Keyboard", "Power and lock", "Login"} {
		t.check("settings, "+p, func() error {
			return t.with("aura-settings", []string{"-page", p}, func() error { return nil })
		})
	}
	t.check("notification", func() error {
		c, err := dbus.ConnectSessionBus()
		if err != nil {
			return err
		}
		defer c.Close()
		var id uint32
		err = c.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications").Call("org.freedesktop.Notifications.Notify", 0,
			"smoke", uint32(0), "aura-notes", "Smoke test", "This is a notification", []string{}, map[string]dbus.Variant{}, int32(2500)).Store(&id)
		if err != nil {
			return err
		}
		return t.shows("aura-notify", "")
	})
	t.check("ring", func() error {
		if err := run("aura-ring", "-show"); err != nil {
			return err
		}
		defer t.key("Escape")
		return t.shows("aura-ring", "")
	})
	t.check("clipboard history", func() error {
		if err := run("aura-clip", "-show"); err != nil {
			return err
		}
		defer t.key("Escape")
		return t.shows("aura-clip", "")
	})
	t.check("window switcher", func() error {
		return t.with("aura-calc", nil, func() error {
			return t.with("aura-view", []string{picture}, func() error {
				if err := run("aura-switch", "-show"); err != nil {
					return err
				}
				defer t.key("Escape")
				return t.shows("aura-switch", "")
			})
		})
	})
	t.check("screenshot", func() error {
		p := filepath.Join(home, "shot.png")
		cmd := exec.Command("aura-shot", "-screen", "-o", p)
		if err := cmd.Start(); err != nil {
			return err
		}
		defer cmd.Wait()
		defer cmd.Process.Kill() // it stays for a minute, to have the picture in the clipboard
		if err := until("no picture was written", func() bool { i, err := os.Stat(p); return err == nil && i.Size() > 0 }); err != nil {
			return err
		}
		time.Sleep(300 * time.Millisecond)
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		c, err := png.DecodeConfig(f)
		if g, _ := xproto.GetGeometry(t.x.Conn, xproto.Drawable(t.x.Root)).Reply(); err == nil && g != nil && (c.Width != int(g.Width) || c.Height != int(g.Height)) {
			err = fmt.Errorf("it is %dx%d", c.Width, c.Height)
		}
		return err
	})
	t.check("dock is still there", t.dock)
}

// light plays a tone and looks for the glow at the bottom of the screen.
func (t *tester) light() error {
	if exec.Command("pactl", "info").Run() != nil {
		fmt.Println("SKIP no sound server here")
		return nil
	}
	path := filepath.Join(os.TempDir(), "smoke.wav")
	if err := os.WriteFile(path, tone(), 0o600); err != nil {
		return err
	}
	cmd := exec.Command("paplay", path)
	if err := cmd.Start(); err != nil {
		return err
	}
	defer cmd.Wait()
	defer cmd.Process.Kill()
	g, err := xproto.GetGeometry(t.x.Conn, xproto.Drawable(t.x.Root)).Reply()
	if err != nil {
		return err
	}
	err = until("no light at the edge", func() bool {
		img, n := t.grab(image.Rect(0, int(g.Height)-6, int(g.Width), int(g.Height))), 0
		for i := 0; i < len(img.Pix); i += 4 {
			if a, b, c := int(img.Pix[i]), int(img.Pix[i+1]), int(img.Pix[i+2]); max(a, b, c)-min(a, b, c) > 50 {
				n++
			}
		}
		return n > 200
	})
	t.picture("light")
	return err
}

// tone is a WAV file with some notes at once.
func tone() []byte {
	const rate, seconds = 48000, 12
	le := binary.LittleEndian
	b := append([]byte("RIFF"), le.AppendUint32(nil, 36+rate*seconds*2)...)
	b = append(b, "WAVEfmt "...)
	b = le.AppendUint32(b, 16)
	b = le.AppendUint16(le.AppendUint16(b, 1), 1)
	b = le.AppendUint32(le.AppendUint32(b, rate), rate*2)
	b = le.AppendUint16(le.AppendUint16(b, 2), 16)
	b = le.AppendUint32(append(b, "data"...), rate*seconds*2)
	for i := range rate * seconds {
		v, at := 0., float64(i)/rate
		for _, f := range []float64{80, 220, 900, 3500} {
			v += math.Sin(2 * math.Pi * f * at)
		}
		b = le.AppendUint16(b, uint16(int16(v*6000*(1+math.Sin(at*9))/2)))
	}
	return b
}

// check runs one test and takes a picture of how it ended.
func (t *tester) check(name string, do func() error) {
	err := do()
	if err != nil {
		t.failed++
		fmt.Printf("FAIL %s: %v\n", name, err)
		t.picture("FAIL " + name)
	} else {
		fmt.Println("ok   " + name)
	}
	time.Sleep(200 * time.Millisecond)
}

// with starts a program, waits for its window, and ends it afterwards.
func (t *tester) with(name string, args []string, do func() error) error {
	var said bytes.Buffer
	cmd := exec.Command(name, args...)
	cmd.Stderr = &said
	if err := cmd.Start(); err != nil {
		return err
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	err := t.shows(name, strings.Join(append([]string{name}, args...), " "))
	if err == nil {
		err = do()
	}
	select {
	case e := <-ended:
		err = errors.Join(err, fmt.Errorf("it ended by itself: %v: %s", e, tail(said.String())))
	default:
		cmd.Process.Signal(os.Interrupt)
		select {
		case <-ended:
		case <-time.After(2 * time.Second):
			cmd.Process.Kill()
			<-ended
		}
	}
	return errors.Join(err, t.gone(name))
}

// shows waits for a window of a program with something drawn in it.
func (t *tester) shows(class, name string) error {
	if err := until("no window of "+class, func() bool { return len(t.windows(class)) > 0 }); err != nil {
		return err
	}
	err := until("the window of "+class+" is empty", func() bool {
		for _, w := range t.windows(class) {
			if t.drawn(w) {
				return true
			}
		}
		return false
	})
	time.Sleep(400 * time.Millisecond) // for the picture, and until it takes keys
	if name == "" {
		name = class
	}
	t.picture(name)
	return err
}

func (t *tester) gone(class string) error {
	return until("the window of "+class+" stays", func() bool { return len(t.windows(class)) == 0 })
}

func until(problem string, ok func() bool) error {
	for range 80 {
		if ok() {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New(problem)
}

// windows lists the visible ones of a program that are big enough to be used.
func (t *tester) windows(class string) (list []xproto.Window) {
	var walk func(w xproto.Window, depth int)
	walk = func(w xproto.Window, depth int) {
		r, err := xproto.QueryTree(t.x.Conn, w).Reply()
		if err != nil {
			return
		}
		for _, c := range r.Children {
			a, err := xproto.GetWindowAttributes(t.x.Conn, c).Reply()
			if err != nil || a.MapState != xproto.MapStateViewable {
				continue
			}
			g, err := xproto.GetGeometry(t.x.Conn, xproto.Drawable(c)).Reply()
			if err == nil && g.Width > 20 && g.Height > 20 && strings.HasPrefix(string(t.x.Prop(c, "WM_CLASS", 64)), class+"\x00") {
				list = append(list, c)
			} else if depth < 3 {
				walk(c, depth+1)
			}
		}
	}
	walk(t.x.Root, 0)
	return list
}

func (t *tester) title(class string) string {
	for _, w := range t.windows(class) {
		if s := string(t.x.Prop(w, "_NET_WM_NAME", 256)); s != "" {
			return s
		}
	}
	return ""
}

// drawn tells whether a window has more than a few colours.
func (t *tester) drawn(w xproto.Window) bool {
	g, err := xproto.GetGeometry(t.x.Conn, xproto.Drawable(w)).Reply()
	if err != nil {
		return false
	}
	p, err := xproto.TranslateCoordinates(t.x.Conn, w, t.x.Root, 0, 0).Reply()
	if err != nil {
		return false
	}
	img := t.grab(image.Rect(int(p.DstX), int(p.DstY), int(p.DstX)+int(g.Width), int(p.DstY)+int(g.Height)))
	seen := map[color.RGBA]bool{}
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			if seen[img.RGBAAt(x, y)] = true; len(seen) > 12 {
				return true
			}
		}
	}
	return false
}

func (t *tester) grab(r image.Rectangle) *image.RGBA {
	g, err := xproto.GetGeometry(t.x.Conn, xproto.Drawable(t.x.Root)).Reply()
	if err != nil {
		return image.NewRGBA(image.Rectangle{})
	}
	r = r.Intersect(image.Rect(0, 0, int(g.Width), int(g.Height)))
	img := image.NewRGBA(r)
	if r.Empty() {
		return img
	}
	b, err := xproto.GetImage(t.x.Conn, xproto.ImageFormatZPixmap, xproto.Drawable(t.x.Root), int16(r.Min.X), int16(r.Min.Y), uint16(r.Dx()), uint16(r.Dy()), ^uint32(0)).Reply()
	if err != nil || len(b.Data) < len(img.Pix) {
		return img
	}
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = b.Data[i+2], b.Data[i+1], b.Data[i], 255
	}
	return img
}

func (t *tester) picture(name string) {
	if t.out == "" {
		return
	}
	t.shots++
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == ' ' || r == ',' {
			return '-'
		}
		return r
	}, name)
	if f, err := os.Create(filepath.Join(t.out, fmt.Sprintf("%02d-%s.png", t.shots, name))); err == nil {
		png.Encode(f, t.grab(image.Rect(0, 0, 1<<15, 1<<15)))
		f.Close()
	}
}

var names = map[string]xproto.Keysym{"Control": 0xffe3, "Shift": 0xffe1, "Alt": 0xffe9, "Return": 0xff0d, "Escape": 0xff1b, "space": ' '}

func (t *tester) find(s xproto.Keysym) (code byte, shift bool) {
	for level := range 2 {
		for i := 0; i*t.per+level < len(t.keys); i++ {
			if t.keys[i*t.per+level] == s {
				return byte(t.first) + byte(i), level == 1
			}
		}
	}
	return 0, false
}

func (t *tester) fake(kind, code byte, x, y int) {
	xtest.FakeInputChecked(t.x.Conn, kind, code, 0, t.x.Root, int16(x), int16(y), 0).Check()
	time.Sleep(8 * time.Millisecond)
}

// key holds the keys in this order and lets them go in the other one.
func (t *tester) key(keys ...string) {
	var held []byte
	for _, k := range keys {
		s, ok := names[k]
		if !ok {
			s = xproto.Keysym(k[0])
		}
		if c, _ := t.find(s); c != 0 {
			held = append(held, c)
			t.fake(xproto.KeyPress, c, 0, 0)
		}
	}
	for i := len(held) - 1; i >= 0; i-- {
		t.fake(xproto.KeyRelease, held[i], 0, 0)
	}
}

func (t *tester) typeText(s string) {
	for _, r := range s {
		c, shift := t.find(xproto.Keysym(r))
		if shift {
			h, _ := t.find(names["Shift"])
			t.fake(xproto.KeyPress, h, 0, 0)
		}
		t.fake(xproto.KeyPress, c, 0, 0)
		t.fake(xproto.KeyRelease, c, 0, 0)
		if shift {
			h, _ := t.find(names["Shift"])
			t.fake(xproto.KeyRelease, h, 0, 0)
		}
	}
}

func (t *tester) click(x, y int, button byte) {
	t.fake(xproto.MotionNotify, 0, x, y)
	t.fake(xproto.ButtonPress, button, 0, 0)
	t.fake(xproto.ButtonRelease, button, 0, 0)
}

func run(name string, args ...string) error {
	if b, err := exec.Command(name, args...).CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %v: %s", name, err, tail(string(b)))
	}
	return nil
}

func tail(s string) string {
	s = strings.TrimSpace(s)
	return s[max(0, len(s)-300):]
}

func drawPicture(path string) {
	img := image.NewRGBA(image.Rect(0, 0, 320, 200))
	for y := range 200 {
		for x := range 320 {
			img.SetRGBA(x, y, color.RGBA{uint8(x * 255 / 320), uint8(y * 255 / 200), 140, 255})
		}
	}
	if f, err := os.Create(path); err == nil {
		png.Encode(f, img)
		f.Close()
	}
}
