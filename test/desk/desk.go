// Package desk uses programs on a test screen like a person would: it types, clicks and looks at the windows.
package desk

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// Screen is the one of DISPLAY.
type Screen struct {
	X     *ui.X
	Out   string // folder for pictures; without it there are none
	shots int
	first xproto.Keycode
	keys  []xproto.Keysym
	per   int
}

func Open(out string) (*Screen, error) {
	if err := ui.Prepare(); err != nil {
		return nil, err
	}
	x, err := ui.Open()
	if err != nil {
		return nil, err
	}
	if err := xtest.Init(x.Conn); err != nil {
		return nil, err
	}
	x.Events()
	s := &Screen{X: x, Out: out}
	setup := xproto.Setup(x.Conn)
	s.first = setup.MinKeycode
	m, err := xproto.GetKeyboardMapping(x.Conn, s.first, byte(setup.MaxKeycode-s.first+1)).Reply()
	if err != nil {
		return nil, err
	}
	s.keys, s.per = m.Keysyms, int(m.KeysymsPerKeycode)
	return s, nil
}

// Move moves the pointer.
func (s *Screen) Move(x, y int) { s.fake(xproto.MotionNotify, 0, x, y) }

// With starts a program, waits for its window, and ends it afterwards.
func (s *Screen) With(name string, args []string, do func() error) error {
	var said bytes.Buffer
	cmd := exec.Command(name, args...)
	cmd.Stderr = &said
	if err := cmd.Start(); err != nil {
		return err
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	err := s.Shows(name, strings.Join(append([]string{name}, args...), " "))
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
	return errors.Join(err, s.Gone(name))
}

// Shows waits for a window of a program with something drawn in it.
func (s *Screen) Shows(class, name string) error {
	if err := Until("no window of "+class, func() bool { return len(s.Windows(class)) > 0 }); err != nil {
		return err
	}
	err := Until("the window of "+class+" is empty", func() bool {
		for _, w := range s.Windows(class) {
			if s.drawn(w) {
				return true
			}
		}
		return false
	})
	time.Sleep(400 * time.Millisecond) // for the picture, and until it takes keys
	if name == "" {
		name = class
	}
	s.Picture(name)
	return err
}

// Gone waits until a program has no window.
func (s *Screen) Gone(class string) error {
	return Until("the window of "+class+" stays", func() bool { return len(s.Windows(class)) == 0 })
}

// Until waits for up to eight seconds until it is ok.
func Until(problem string, ok func() bool) error {
	for range 80 {
		if ok() {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New(problem)
}

// Windows lists the visible ones of a program that are big enough to be used.
func (s *Screen) Windows(class string) (list []xproto.Window) {
	var walk func(w xproto.Window, depth int)
	walk = func(w xproto.Window, depth int) {
		r, err := xproto.QueryTree(s.X.Conn, w).Reply()
		if err != nil {
			return
		}
		for _, c := range r.Children {
			a, err := xproto.GetWindowAttributes(s.X.Conn, c).Reply()
			if err != nil || a.MapState != xproto.MapStateViewable {
				continue
			}
			g, err := xproto.GetGeometry(s.X.Conn, xproto.Drawable(c)).Reply()
			if err == nil && g.Width > 20 && g.Height > 20 && strings.HasPrefix(string(s.X.Prop(c, "WM_CLASS", 64)), class+"\x00") {
				list = append(list, c)
			} else if depth < 3 {
				walk(c, depth+1)
			}
		}
	}
	walk(s.X.Root, 0)
	return list
}

func (s *Screen) Title(class string) string {
	for _, w := range s.Windows(class) {
		if name := string(s.X.Prop(w, "_NET_WM_NAME", 256)); name != "" {
			return name
		}
	}
	return ""
}

// Rect is where a window is on the screen.
func (s *Screen) Rect(w xproto.Window) image.Rectangle {
	g, err := xproto.GetGeometry(s.X.Conn, xproto.Drawable(w)).Reply()
	if err != nil {
		return image.Rectangle{}
	}
	p, err := xproto.TranslateCoordinates(s.X.Conn, w, s.X.Root, 0, 0).Reply()
	if err != nil {
		return image.Rectangle{}
	}
	at := image.Pt(int(p.DstX), int(p.DstY))
	return image.Rectangle{Min: at, Max: at.Add(image.Pt(int(g.Width), int(g.Height)))}
}

// drawn tells whether a window has anything besides its background.
func (s *Screen) drawn(w xproto.Window) bool {
	img := s.Grab(s.Rect(w))
	if img.Rect.Empty() {
		return false
	}
	seen := map[color.RGBA]bool{}
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			if seen[img.RGBAAt(x, y)] = true; len(seen) > 1 {
				return true
			}
		}
	}
	return false
}

func (s *Screen) Grab(r image.Rectangle) *image.RGBA {
	g, err := xproto.GetGeometry(s.X.Conn, xproto.Drawable(s.X.Root)).Reply()
	if err != nil {
		return image.NewRGBA(image.Rectangle{})
	}
	r = r.Intersect(image.Rect(0, 0, int(g.Width), int(g.Height)))
	img := image.NewRGBA(r)
	if r.Empty() {
		return img
	}
	b, err := xproto.GetImage(s.X.Conn, xproto.ImageFormatZPixmap, xproto.Drawable(s.X.Root), int16(r.Min.X), int16(r.Min.Y), uint16(r.Dx()), uint16(r.Dy()), ^uint32(0)).Reply()
	if err != nil || len(b.Data) < len(img.Pix) {
		return img
	}
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = b.Data[i+2], b.Data[i+1], b.Data[i], 255
	}
	return img
}

func (s *Screen) Picture(name string) {
	if s.Out == "" {
		return
	}
	s.shots++
	name = strings.Map(func(r rune) rune {
		if r == '/' || r == ' ' || r == ',' {
			return '-'
		}
		return r
	}, name)
	if f, err := os.Create(filepath.Join(s.Out, fmt.Sprintf("%02d-%s.png", s.shots, name))); err == nil {
		png.Encode(f, s.Grab(image.Rect(0, 0, 1<<15, 1<<15)))
		f.Close()
	}
}

var names = map[string]xproto.Keysym{"Control": 0xffe3, "Shift": 0xffe1, "Alt": 0xffe9, "Super": 0xffeb, "Return": 0xff0d, "Escape": 0xff1b, "space": ' ', "Tab": 0xff09, "Down": 0xff54, "Up": 0xff52, "Left": 0xff51, "Right": 0xff53, "Delete": 0xffff, "Print": 0xff61}

func (s *Screen) find(sym xproto.Keysym) (code byte, shift bool) {
	for level := range 2 {
		for i := 0; i*s.per+level < len(s.keys); i++ {
			if s.keys[i*s.per+level] == sym {
				return byte(s.first) + byte(i), level == 1
			}
		}
	}
	return 0, false
}

func (s *Screen) fake(kind, code byte, x, y int) {
	xtest.FakeInputChecked(s.X.Conn, kind, code, 0, s.X.Root, int16(x), int16(y), 0).Check()
	time.Sleep(8 * time.Millisecond)
}

// Key holds the keys in this order and lets them go in the other one.
func (s *Screen) Key(keys ...string) {
	var held []byte
	for _, k := range keys {
		sym, ok := names[k]
		if !ok {
			sym = xproto.Keysym(k[0])
		}
		if c, _ := s.find(sym); c != 0 {
			held = append(held, c)
			s.fake(xproto.KeyPress, c, 0, 0)
		}
	}
	for i := len(held) - 1; i >= 0; i-- {
		s.fake(xproto.KeyRelease, held[i], 0, 0)
	}
}

func (s *Screen) Type(text string) {
	for _, r := range text {
		c, shift := s.find(xproto.Keysym(r))
		if shift {
			h, _ := s.find(names["Shift"])
			s.fake(xproto.KeyPress, h, 0, 0)
		}
		s.fake(xproto.KeyPress, c, 0, 0)
		s.fake(xproto.KeyRelease, c, 0, 0)
		if shift {
			h, _ := s.find(names["Shift"])
			s.fake(xproto.KeyRelease, h, 0, 0)
		}
	}
}

func (s *Screen) Click(x, y int, button byte) {
	s.fake(xproto.MotionNotify, 0, x, y)
	s.fake(xproto.ButtonPress, button, 0, 0)
	s.fake(xproto.ButtonRelease, button, 0, 0)
}

// Run runs a command to its end, and tells what it said if it failed.
func Run(name string, args ...string) error {
	if b, err := exec.Command(name, args...).CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %v: %s", name, err, tail(string(b)))
	}
	return nil
}

func tail(s string) string {
	s = strings.TrimSpace(s)
	return s[max(0, len(s)-300):]
}
