package ui

import (
	"errors"
	"image"
	"image/color"
	"io"
	"strings"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/randr"
	"github.com/jezek/xgb/res"
	"github.com/jezek/xgb/xproto"
)

// Open connects to the X server and prepares what windows with transparency need.
func Open() (*X, error) {
	xgb.Logger.SetOutput(io.Discard)
	c, err := Connect()
	if err != nil {
		return nil, err
	}
	s := xproto.Setup(c).DefaultScreen(c)
	x := &X{Conn: c, Root: s.Root, atoms: map[string]xproto.Atom{}}
	x.HasRandr = Extension(c, "RANDR") == nil
	if Extension(c, "X-Resource") == nil {
		v, err := res.QueryVersion(c, 1, 2).Reply()
		x.HasRes = err == nil && (v.ServerMajor > 1 || v.ServerMinor >= 2)
	}
	realGroups(c) // without the extension there is only one layout anyway
	for _, dep := range s.AllowedDepths {
		for _, v := range dep.Visuals {
			if dep.Depth == 32 && v.Class == xproto.VisualClassTrueColor && x.visual == 0 {
				x.visual = v.VisualId
			}
		}
	}
	if x.visual == 0 {
		c.Close()
		return nil, errors.New("the X server has no 32-bit visual")
	}
	x.cmap, err = xproto.NewColormapId(c)
	if err != nil {
		c.Close()
		return nil, err
	}
	xproto.CreateColormap(c, xproto.ColormapAllocNone, x.cmap, s.Root, x.visual)
	return x, nil
}

// Events passes on everything that happens. The channel closes with the connection.
func (x *X) Events() <-chan xgb.Event {
	events := make(chan xgb.Event, 64)
	go func() {
		for {
			ev, xerr := x.WaitForEvent()
			if ev == nil && xerr == nil {
				close(events)
				return
			}
			if ev != nil { // errors are about windows that have just closed
				events <- ev
			}
		}
	}()
	return events
}

// Window creates a window with transparency. The window manager leaves override windows alone.
func (x *X) Window(name string, override bool, mask uint32) (xproto.Window, xproto.Gcontext) {
	w, _ := xproto.NewWindowId(x.Conn)
	o := uint32(0)
	if override {
		o = 1
	}
	xproto.CreateWindow(x.Conn, 32, w, x.Root, 0, 0, 1, 1, 0, xproto.WindowClassInputOutput, x.visual,
		xproto.CwBackPixel|xproto.CwBorderPixel|xproto.CwOverrideRedirect|xproto.CwEventMask|xproto.CwColormap,
		[]uint32{0, 0, o, mask, uint32(x.cmap)})
	gc, _ := xproto.NewGcontextId(x.Conn)
	xproto.CreateGC(x.Conn, gc, xproto.Drawable(w), 0, nil)
	x.SetStr(w, "WM_CLASS", "STRING", name+"\x00"+strings.ToUpper(name[:1])+name[1:]+"\x00")
	x.SetStr(w, "_NET_WM_NAME", "UTF8_STRING", name)
	return w, gc
}

// Solid is for a window without transparent parts. When its size changes, it keeps what is drawn, and the new parts
// have the colour c. Without this the window below is seen until the next picture.
func (x *X) Solid(w xproto.Window, c color.NRGBA) {
	if w != 0 {
		xproto.ChangeWindowAttributes(x.Conn, w, xproto.CwBackPixel|xproto.CwBitGravity,
			[]uint32{0xff<<24 | uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B), xproto.GravityNorthWest})
	}
}

// SetType sets the EWMH type, such as DOCK or NOTIFICATION.
func (x *X) SetType(w xproto.Window, typ string) {
	x.Set32(w, "_NET_WM_WINDOW_TYPE", xproto.AtomAtom, uint32(x.Atom("_NET_WM_WINDOW_TYPE_"+typ)))
}

func (x *X) Move(w xproto.Window, r image.Rectangle) {
	xproto.ConfigureWindow(x.Conn, w,
		xproto.ConfigWindowX|xproto.ConfigWindowY|xproto.ConfigWindowWidth|xproto.ConfigWindowHeight,
		[]uint32{uint32(r.Min.X), uint32(r.Min.Y), uint32(r.Dx()), uint32(r.Dy())})
}

// Raise maps the window above all others.
func (x *X) Raise(w xproto.Window) {
	xproto.ConfigureWindow(x.Conn, w, xproto.ConfigWindowStackMode, []uint32{xproto.StackModeAbove})
	xproto.MapWindow(x.Conn, w)
}

// Screens lists the monitors, the primary one first. There is always at least one.
func (x *X) Screens() (list []image.Rectangle) {
	whole := x.Whole()
	if x.HasRandr {
		primary := randr.Output(0)
		if r, err := randr.GetOutputPrimary(x.Conn, x.Root).Reply(); err == nil {
			primary = r.Output
		}
		if r, err := randr.GetScreenResourcesCurrent(x.Conn, x.Root).Reply(); err == nil {
			for _, out := range r.Outputs {
				o, err := randr.GetOutputInfo(x.Conn, out, 0).Reply()
				if err != nil || o.Crtc == 0 {
					continue
				}
				c, err := randr.GetCrtcInfo(x.Conn, o.Crtc, 0).Reply()
				if err != nil || c.Width == 0 {
					continue
				}
				m := image.Rect(int(c.X), int(c.Y), int(c.X)+int(c.Width), int(c.Y)+int(c.Height)).Intersect(whole) // some servers without a screen name a larger mode
				if m.Empty() {
					continue
				}
				if out == primary {
					list = append([]image.Rectangle{m}, list...)
				} else {
					list = append(list, m)
				}
			}
		}
	}
	if len(list) == 0 {
		list = []image.Rectangle{whole}
	}
	return list
}

// Whole is the area of all monitors together.
func (x *X) Whole() image.Rectangle {
	g, err := xproto.GetGeometry(x.Conn, xproto.Drawable(x.Root)).Reply()
	if err != nil {
		return image.Rect(0, 0, 1024, 768)
	}
	return image.Rect(0, 0, int(g.Width), int(g.Height))
}

// PointerScreen is the monitor with the pointer.
func (x *X) PointerScreen() image.Rectangle {
	list := x.Screens()
	if p, err := xproto.QueryPointer(x.Conn, x.Root).Reply(); err == nil {
		for _, m := range list {
			if (image.Point{X: int(p.RootX), Y: int(p.RootY)}).In(m) {
				return m
			}
		}
	}
	return list[0]
}

// Owner returns the owner of a selection, or 0.
func (x *X) Owner(selection string) xproto.Window {
	r, err := xproto.GetSelectionOwner(x.Conn, x.Atom(selection)).Reply()
	if err != nil {
		return 0
	}
	return r.Owner
}

// Claim takes a selection that marks the one running copy of a program.
func (x *X) Claim(selection string, w xproto.Window) bool {
	if x.Owner(selection) != 0 {
		return false
	}
	xproto.SetSelectionOwner(x.Conn, w, x.Atom(selection), 0)
	return x.Owner(selection) == w
}

// Composited reports whether transparency works.
func (x *X) Composited() bool { return x.Owner("_NET_WM_CM_S0") != 0 }

// WindowManager reports whether one is running: its check window has to point at itself.
func (x *X) WindowManager() bool {
	v := x.Prop32(x.Root, "_NET_SUPPORTING_WM_CHECK")
	if len(v) == 0 || v[0] == 0 {
		return false
	}
	w := x.Prop32(xproto.Window(v[0]), "_NET_SUPPORTING_WM_CHECK")
	return len(w) > 0 && w[0] == v[0]
}

// Poke sends a message to the running copy of a program that has claimed a selection.
func (x *X) Poke(selection string) bool {
	w := x.Owner(selection)
	if w == 0 {
		return false
	}
	ev := xproto.ClientMessageEvent{Format: 32, Window: w, Type: x.Atom(selection),
		Data: xproto.ClientMessageDataUnionData32New(make([]uint32, 5))}
	xproto.SendEvent(x.Conn, false, w, 0, string(ev.Bytes()))
	x.Sync()
	return true
}

// Poked reports whether an event is such a message.
func (x *X) Poked(ev xgb.Event, selection string) bool {
	e, ok := ev.(xproto.ClientMessageEvent)
	return ok && e.Type == x.Atom(selection)
}

// SetIcon gives a window its picture for title bars and docks.
func (x *X) SetIcon(w xproto.Window, img *image.RGBA) {
	if img == nil {
		return
	}
	b := img.Rect
	v := make([]uint32, 2, 2+b.Dx()*b.Dy())
	v[0], v[1] = uint32(b.Dx()), uint32(b.Dy())
	for i := 0; i < len(img.Pix); i += 4 {
		p, a := img.Pix[i:i+4], uint32(img.Pix[i+3])
		plain := func(c uint8) uint32 { // the icon wants colours that are not mixed with the transparency
			if a == 0 {
				return 0
			}
			return min(255, uint32(c)*255/a)
		}
		v = append(v, a<<24|plain(p[0])<<16|plain(p[1])<<8|plain(p[2]))
	}
	x.Set32(w, "_NET_WM_ICON", xproto.AtomCardinal, v...)
}

// InputFree reports whether no program holds the pointer or the keyboard.
func (x *X) InputFree() bool {
	k, err := xproto.GrabKeyboard(x.Conn, true, x.Root, 0, xproto.GrabModeAsync, xproto.GrabModeAsync).Reply()
	if err != nil || k.Status != xproto.GrabStatusSuccess {
		return false
	}
	p, err := xproto.GrabPointer(x.Conn, true, x.Root, 0, xproto.GrabModeAsync, xproto.GrabModeAsync, 0, 0, 0).Reply()
	xproto.UngrabKeyboard(x.Conn, 0)
	xproto.UngrabPointer(x.Conn, 0)
	x.Sync()
	return err == nil && p.Status == xproto.GrabStatusSuccess
}

// TakeInput takes the pointer and the keyboard for a window. The key or button that started
// the program holds them until it is let go, so this waits for a while.
func (x *X) TakeInput(w xproto.Window, cursor xproto.Cursor) bool {
	const mask = xproto.EventMaskButtonPress | xproto.EventMaskButtonRelease | xproto.EventMaskPointerMotion
	for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		g, err := xproto.GrabPointer(x.Conn, false, w, mask, xproto.GrabModeAsync, xproto.GrabModeAsync, 0, cursor, 0).Reply()
		if err != nil {
			return false
		}
		k, err := xproto.GrabKeyboard(x.Conn, false, w, 0, xproto.GrabModeAsync, xproto.GrabModeAsync).Reply()
		if err != nil {
			return false
		}
		if g.Status == xproto.GrabStatusSuccess && k.Status == xproto.GrabStatusSuccess {
			return true
		}
	}
	return false
}

// Normal creates the window of a program, which the window manager places. It is not shown yet.
func (x *X) Normal(name, title string, size, least image.Point, icon *image.RGBA, mask uint32) (xproto.Window, xproto.Gcontext, image.Point) {
	w, gc := x.Window(name, false, mask|xproto.EventMaskExposure|xproto.EventMaskButtonPress|xproto.EventMaskPointerMotion|
		xproto.EventMaskLeaveWindow|xproto.EventMaskKeyPress|xproto.EventMaskStructureNotify)
	x.SetType(w, "NORMAL")
	x.SetIcon(w, icon)
	x.SetStr(w, "_NET_WM_NAME", "UTF8_STRING", title)
	x.Set32(w, "WM_PROTOCOLS", xproto.AtomAtom, uint32(x.Atom("WM_DELETE_WINDOW")))
	s := x.PointerScreen()
	size = image.Pt(min(size.X, s.Dx()-60), min(size.Y, s.Dy()-90))
	x.Move(w, image.Rectangle{Max: size})
	hints := make([]uint32, 18)
	hints[0] = 1<<3 | 1<<4
	hints[3], hints[4], hints[5], hints[6] = uint32(size.X), uint32(size.Y), uint32(least.X), uint32(least.Y)
	x.Set32(w, "WM_NORMAL_HINTS", xproto.AtomWmSizeHints, hints...)
	return w, gc, size
}

// Asked reports whether the user wants to close a window.
func (x *X) Asked(ev xgb.Event) bool {
	e, ok := ev.(xproto.ClientMessageEvent)
	return ok && e.Type == x.Atom("WM_PROTOCOLS") && e.Data.Data32[0] == uint32(x.Atom("WM_DELETE_WINDOW"))
}
