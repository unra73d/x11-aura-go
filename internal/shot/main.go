// Aura-shot takes a picture of the screen, a part of it or a window. It saves a PNG file and copies it.
package shot

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/notice"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

func Main() {
	screen := flag.Bool("screen", false, "take the whole screen")
	window := flag.Bool("window", false, "take the active window")
	delay := flag.Int("delay", 0, "seconds to wait first")
	out := flag.String("o", "", "the file to write, or - for none; by default a new one in Pictures/Screenshots")
	notify := flag.Uint("notify", 0, "the window to tell when the picture is taken")
	flag.Parse()
	log.SetFlags(0)
	log.SetPrefix("aura-shot: ")
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP) // early, as the default is to end
	time.Sleep(time.Duration(*delay) * time.Second)
	if err := run(*screen, *window, *out, xproto.Window(*notify), hup); err != nil {
		log.Fatal(err)
	}
}

var errStopped = errors.New("stopped")

func run(screen, window bool, out string, notify xproto.Window, hup <-chan os.Signal) error {
	if err := ui.Prepare(); err != nil {
		return err
	}
	x, err := ui.Open()
	if err != nil {
		return err
	}
	events := x.Events()
	shot, err := capture(x, x.Whole())
	if err != nil {
		return err
	}
	if notify != 0 { // the picture is taken, so the bar that asked may close
		x.Set32(notify, "_AURA_SHOT", xproto.AtomCardinal, 1)
		x.Sync()
	}
	area := shot.Rect
	switch {
	case screen:
	case window:
		if v := x.Prop32(x.Root, "_NET_ACTIVE_WINDOW"); len(v) > 0 && v[0] != 0 {
			area = windowArea(x, xproto.Window(v[0])).Intersect(shot.Rect)
		}
	default:
		area, err = choose(x, events, shot, hup)
		if errors.Is(err, errStopped) {
			return nil
		}
		if err != nil {
			return err
		}
	}
	if area.Empty() {
		return errors.New("there is nothing to take")
	}
	if out != "" {
		return save(x, events, out, shot.SubImage(area))
	}
	pic := image.NewRGBA(image.Rectangle{Max: area.Size()})
	draw.Draw(pic, pic.Rect, shot, area.Min, draw.Src)
	marked, err := edit(x, events, pic)
	if err != nil || marked == nil {
		return err
	}
	return save(x, events, "", marked)
}

// save writes the picture and offers it in the clipboard. An empty out names a new file.
func save(x *ui.X, events <-chan xgb.Event, out string, img image.Image) error {
	var b bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestSpeed}
	if err := enc.Encode(&b, img); err != nil {
		return err
	}
	if out == "" {
		out = newPath(time.Now())
	}
	if out != "-" {
		if err := errors.Join(os.MkdirAll(filepath.Dir(out), 0o755), os.WriteFile(out, b.Bytes(), 0o644)); err != nil {
			return err
		}
	}
	return offer(x, events, tell(out), b.Bytes())
}

// newPath names the file after the time, and never one that exists.
func newPath(now time.Time) string {
	base := filepath.Join(conf.UserFolder("PICTURES", "Pictures"), "Screenshots", now.Format("2006-01-02 15-04-05"))
	p := base + ".png"
	for i := 2; ; i++ {
		if _, err := os.Lstat(p); err != nil {
			return p
		}
		p = fmt.Sprintf("%s (%d).png", base, i)
	}
}

// capture reads a part of the screen, in strips that are not too large for the X server.
func capture(x *ui.X, r image.Rectangle) (*image.RGBA, error) {
	img := image.NewRGBA(r)
	rows := max(1, 4<<20/(r.Dx()*4))
	for y := r.Min.Y; y < r.Max.Y; y += rows {
		n := min(rows, r.Max.Y-y)
		p, err := xproto.GetImage(x.Conn, xproto.ImageFormatZPixmap, xproto.Drawable(x.Root), int16(r.Min.X), int16(y),
			uint16(r.Dx()), uint16(n), 0xffffffff).Reply()
		if err != nil {
			return nil, err
		}
		if p.Depth != 24 && p.Depth != 32 || len(p.Data) < n*r.Dx()*4 {
			return nil, fmt.Errorf("the screen has %d bits per pixel, and only 24 are supported", p.Depth)
		}
		to := img.Pix[img.PixOffset(r.Min.X, y):]
		for i := 0; i < n*r.Dx()*4; i += 4 {
			to[i], to[i+1], to[i+2], to[i+3] = p.Data[i+2], p.Data[i+1], p.Data[i], 255
		}
	}
	return img, nil
}

// Picture takes the screen, or one window of it, without asking and without the clipboard.
func Picture(x *ui.X, window xproto.Window) (*image.RGBA, error) {
	r := x.Whole()
	if window != 0 {
		if r = WindowArea(x, window).Intersect(r); r.Empty() {
			return nil, errors.New("there is nothing to take")
		}
	}
	return capture(x, r)
}

// WindowArea is the area of a window with its title bar.
func WindowArea(x *ui.X, w xproto.Window) image.Rectangle { return windowArea(x, w) }

// windowArea is the area of a window with its title bar.
func windowArea(x *ui.X, w xproto.Window) image.Rectangle {
	g, err := xproto.GetGeometry(x.Conn, xproto.Drawable(w)).Reply()
	if err != nil {
		return image.Rectangle{}
	}
	at, err := xproto.TranslateCoordinates(x.Conn, w, x.Root, 0, 0).Reply()
	if err != nil {
		return image.Rectangle{}
	}
	r := image.Rect(int(at.DstX), int(at.DstY), int(at.DstX)+int(g.Width), int(at.DstY)+int(g.Height))
	if e := x.Prop32(w, "_NET_FRAME_EXTENTS"); len(e) == 4 {
		r.Min.X, r.Max.X, r.Min.Y, r.Max.Y = r.Min.X-int(e[0]), r.Max.X+int(e[1]), r.Min.Y-int(e[2]), r.Max.Y+int(e[3])
	}
	return r
}

// tell shows a notification with the picture. A click on it opens the file. The channel ends with the
// notification.
func tell(path string) <-chan struct{} {
	gone := make(chan struct{})
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		close(gone)
		return gone
	}
	n := notice.Note{App: "Screenshot", Title: "Screenshot", Body: "Copied", Hints: map[string]dbus.Variant{"urgency": dbus.MakeVariant(byte(0))}, Timeout: notice.Default}
	if path != "-" {
		path, _ = filepath.Abs(path)
		n.Hints["image-path"] = dbus.MakeVariant(path)
		n.Body = "Copied, and saved as " + conf.Tilde(path)
		n.Actions = []string{"default", "Open"}
	}
	signals := notice.Watch(bus)
	id, err := notice.Send(bus, n)
	if err != nil || path == "-" {
		bus.Close()
		close(gone)
		return gone
	}
	go func() {
		defer close(gone)
		defer bus.Close()
		for notice.Answer(signals, id) != "" {
			open(path)
		}
	}()
	return gone
}

// open shows the file in the program for pictures.
func open(path string) {
	if l := apps.Handlers("image/png"); len(l) > 0 {
		if err := l[0].Open([]string{path}, ""); err == nil {
			return
		}
	}
	apps.Start("", "aura-view", path)
}

// patience is how long the program waits for a choice, and how long it then keeps the picture in the clipboard.
const patience = time.Minute

// offer keeps the picture in the clipboard for a minute, or until something else is copied. Then it is gone
// from there. It also waits for the end of the notification, which may still be clicked.
func offer(x *ui.X, events <-chan xgb.Event, gone <-chan struct{}, b []byte) error {
	w, _ := x.Window("aura-shot", true, xproto.EventMaskPropertyChange)
	c := ui.NewClipboard(x, w)
	lost := false
	c.Lost = func() { lost = true }
	if !c.Own(map[string][]byte{"image/png": b, ui.Brief: []byte("1")}, 0) {
		return errors.New("the clipboard is not free")
	}
	late := time.After(patience)
	for !lost || c.Busy() || gone != nil {
		select {
		case <-gone:
			gone = nil
		case ev, ok := <-events:
			if !ok {
				return nil
			}
			c.Handle(ev)
		case <-late:
			return nil
		}
	}
	return nil
}
