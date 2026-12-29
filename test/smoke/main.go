// Smoke uses every program of a running Aura session like a person would, and tells what did not work. It types
// and clicks, so it is only for a test screen: see distros.sh.
package main

import (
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
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/notice"
	"github.com/unra73d/x11-aura-go/test/desk"
)

type tester struct {
	*desk.Screen
	failed int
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
	d, err := desk.Open(*out)
	if err != nil {
		fmt.Println("FAIL the screen:", err)
		os.Exit(1)
	}
	t := &tester{Screen: d}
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
	t.check("login window", func() error { return t.Shows("aura-greeter", "login") })
	t.check("login with a wrong password", func() error {
		t.Type("no-" + password)
		t.Key("Return")
		time.Sleep(4 * time.Second) // PAM lets everybody wait
		if len(t.Windows("aura-greeter")) == 0 {
			return errors.New("the login window is gone")
		}
		t.Picture("login wrong")
		return nil
	})
	t.check("login", func() error {
		t.Type(password)
		t.Key("Return")
		if err := t.Gone("aura-greeter"); err != nil {
			return err
		}
		return t.dock()
	})
}

// dock shows it: it hides at the left edge.
func (t *tester) dock() error {
	g, err := xproto.GetGeometry(t.X.Conn, xproto.Drawable(t.X.Root)).Reply()
	if err != nil {
		return err
	}
	t.Move(200, int(g.Height)/2)
	t.Move(0, int(g.Height)/2)
	defer t.Move(int(g.Width)/2, int(g.Height)/2)
	return t.Shows("aura-dock", "")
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
		t.Click(300, 300, 3) // away from the dock
		defer t.Key("Escape")
		return t.Shows("aura-menu", "")
	})
	t.check("search by hotkey", func() error {
		t.Key("Alt", "space")
		defer t.Key("Escape")
		return t.Shows("aura-run", "")
	})
	t.check("search starts a program", func() error {
		if err := desk.Run("aura-run", "-show"); err != nil {
			return err
		}
		if err := t.Shows("aura-run", ""); err != nil {
			return err
		}
		t.Type("calculator")
		time.Sleep(300 * time.Millisecond)
		t.Key("Return")
		if err := t.Shows("aura-calc", ""); err != nil {
			return err
		}
		t.Type("6*7")
		t.Key("Return")
		t.Key("Control", "q")
		return t.Gone("aura-calc")
	})
	t.check("calculator without a window", func() error {
		b, err := exec.Command("aura-calc", "2(3+4)+10%").CombinedOutput()
		if s := strings.TrimSpace(string(b)); err != nil || !strings.HasSuffix(s, "15.4") {
			return fmt.Errorf("%q %v", s, err)
		}
		return nil
	})
	t.check("notepad saves a file", func() error {
		return t.With("aura-notes", nil, func() error {
			t.Type("hello server")
			t.Key("Control", "s")
			if err := t.Shows("aura-files", ""); err != nil {
				return err
			}
			t.Type("smoke")
			t.Key("Return")
			return desk.Until("the file was not written", func() bool {
				b, _ := os.ReadFile(filepath.Join(docs, "smoke.txt"))
				return string(b) == "hello server"
			})
		})
	})
	t.check("notepad remembers", func() error {
		return t.With("aura-notes", nil, func() error {
			return desk.Until("the tab is lost", func() bool { return strings.Contains(t.Title("aura-notes"), "smoke.txt") })
		})
	})
	t.check("files, and a second window", func() error {
		return t.With("aura-files", []string{docs}, func() error {
			t.Key("Control", "n")
			defer desk.Run("pkill", "-f", "aura-files|aura files")
			return desk.Until("no second window", func() bool { return len(t.Windows("aura-files")) == 2 })
		})
	})
	t.check("pictures", func() error {
		return t.With("aura-view", []string{picture}, func() error {
			return desk.Until("the picture is not shown", func() bool { return strings.Contains(t.Title("aura-view"), "picture.png") })
		})
	})
	t.check("settings, only once", func() error {
		return t.With("aura-settings", nil, func() error {
			first := t.Windows("aura-settings")[0]
			t.X.Ask(first, "WM_CHANGE_STATE", 3) // minimize
			if err := desk.Until("it is not minimized", func() bool { return t.X.HasAtom(first, "_NET_WM_STATE", "_NET_WM_STATE_HIDDEN") }); err != nil {
				return err
			}
			if err := desk.Run("aura-settings", "-page", "Dock"); err != nil {
				return err
			}
			if n := len(t.Windows("aura-settings")); n != 1 {
				return fmt.Errorf("%d windows", n)
			}
			return desk.Until("it is not in front", func() bool {
				v := t.X.Prop32(t.X.Root, "_NET_ACTIVE_WINDOW")
				return len(v) > 0 && v[0] == uint32(first)
			})
		})
	})
	for _, p := range []string{"Look", "Dock", "Panel", "Notifications", "Search and windows", "Screens", "Aura", "Voice", "Hotkeys", "Keyboard", "Mouse and touchpad", "Power and lock", "Login"} {
		t.check("settings, "+p, func() error {
			return t.With("aura-settings", []string{"-page", p}, func() error { return nil })
		})
	}
	t.check("notification", func() error {
		c, err := dbus.ConnectSessionBus()
		if err != nil {
			return err
		}
		defer c.Close()
		_, err = notice.Send(c, notice.Note{App: "smoke", Icon: "aura-notes", Title: "Smoke test", Body: "This is a notification",
			Timeout: 2500 * time.Millisecond})
		if err != nil {
			return err
		}
		return t.Shows("aura-notify", "")
	})
	t.check("ring", func() error {
		if err := desk.Run("aura-ring", "-show"); err != nil {
			return err
		}
		defer t.Key("Escape")
		return t.Shows("aura-ring", "")
	})
	t.check("clipboard history", func() error {
		if err := desk.Run("aura-clip", "-show"); err != nil {
			return err
		}
		defer t.Key("Escape")
		return t.Shows("aura-clip", "")
	})
	t.check("window switcher", func() error {
		return t.With("aura-calc", nil, func() error {
			return t.With("aura-view", []string{picture}, func() error {
				if err := desk.Run("aura-switch", "-show"); err != nil {
					return err
				}
				defer t.Key("Escape")
				return t.Shows("aura-switch", "")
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
		if err := desk.Until("no picture was written", func() bool { i, err := os.Stat(p); return err == nil && i.Size() > 0 }); err != nil {
			return err
		}
		time.Sleep(300 * time.Millisecond)
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		c, err := png.DecodeConfig(f)
		if g, _ := xproto.GetGeometry(t.X.Conn, xproto.Drawable(t.X.Root)).Reply(); err == nil && g != nil && (c.Width != int(g.Width) || c.Height != int(g.Height)) {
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
	g, err := xproto.GetGeometry(t.X.Conn, xproto.Drawable(t.X.Root)).Reply()
	if err != nil {
		return err
	}
	err = desk.Until("no light at the edge", func() bool {
		img, n := t.Grab(image.Rect(0, int(g.Height)-6, int(g.Width), int(g.Height))), 0
		for i := 0; i < len(img.Pix); i += 4 {
			if a, b, c := int(img.Pix[i]), int(img.Pix[i+1]), int(img.Pix[i+2]); max(a, b, c)-min(a, b, c) > 50 {
				n++
			}
		}
		return n > 200
	})
	t.Picture("light")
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
		t.Picture("FAIL " + name)
	} else {
		fmt.Println("ok   " + name)
	}
	time.Sleep(200 * time.Millisecond)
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
