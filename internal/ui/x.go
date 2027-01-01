package ui

import (
	"image"
	"os"
	"strings"
	"syscall"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/res"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/pix"
)

// X wraps the connection with the EWMH helpers the dock needs.
type X struct {
	*xgb.Conn
	Root  xproto.Window
	atoms map[string]xproto.Atom

	visual xproto.Visualid
	cmap   xproto.Colormap

	HasRandr bool
	HasRes   bool // the X-Resource extension can name a window's process

	textCursor xproto.Cursor // 0 before it is needed
	overText   xproto.Window // that shows it now
}

func (x *X) Atom(name string) xproto.Atom {
	if a, ok := x.atoms[name]; ok {
		return a
	}
	r, err := xproto.InternAtom(x.Conn, false, uint16(len(name)), name).Reply()
	if err != nil {
		return 0
	}
	x.atoms[name] = r.Atom
	return r.Atom
}

func (x *X) Prop(w xproto.Window, name string, maxWords uint32) []byte {
	r, err := xproto.GetProperty(x.Conn, false, w, x.Atom(name), xproto.GetPropertyTypeAny, 0, maxWords).Reply()
	if err != nil {
		return nil
	}
	return r.Value
}

func (x *X) Prop32(w xproto.Window, name string) []uint32 {
	b := x.Prop(w, name, 1<<20)
	v := make([]uint32, len(b)/4)
	for i := range v {
		v[i] = xgb.Get32(b[i*4:])
	}
	return v
}

func (x *X) HasAtom(w xproto.Window, prop string, names ...string) bool {
	for _, v := range x.Prop32(w, prop) {
		for _, n := range names {
			if xproto.Atom(v) == x.Atom(n) {
				return true
			}
		}
	}
	return false
}

func (x *X) Set32(w xproto.Window, name string, typ xproto.Atom, vals ...uint32) {
	b := make([]byte, 4*len(vals))
	for i, v := range vals {
		xgb.Put32(b[i*4:], v)
	}
	xproto.ChangeProperty(x.Conn, xproto.PropModeReplace, w, x.Atom(name), typ, 32, uint32(len(vals)), b)
}

func (x *X) SetStr(w xproto.Window, name, typ, val string) {
	xproto.ChangeProperty(x.Conn, xproto.PropModeReplace, w, x.Atom(name), x.Atom(typ), 8, uint32(len(val)), []byte(val))
}

// Ask sends a client message about w to the window manager.
func (x *X) Ask(w xproto.Window, name string, data ...uint32) {
	data = append(data, make([]uint32, 5-len(data))...)
	ev := xproto.ClientMessageEvent{Format: 32, Window: w, Type: x.Atom(name),
		Data: xproto.ClientMessageDataUnionData32New(data)}
	xproto.SendEvent(x.Conn, false, x.Root,
		xproto.EventMaskSubstructureNotify|xproto.EventMaskSubstructureRedirect, string(ev.Bytes()))
}

func (x *X) Class(w xproto.Window) (instance, class string) {
	p := strings.Split(string(x.Prop(w, "WM_CLASS", 256)), "\x00")
	if len(p) > 0 {
		instance = p[0]
	}
	if len(p) > 1 {
		class = p[1]
	}
	return
}

func (x *X) Title(w xproto.Window) string {
	if t := x.Prop(w, "_NET_WM_NAME", 256); len(t) > 0 {
		return string(t)
	}
	return string(x.Prop(w, "WM_NAME", 256))
}

// Skip reports windows that do not belong in a dock.
func (x *X) Skip(w xproto.Window) bool {
	return x.HasAtom(w, "_NET_WM_STATE", "_NET_WM_STATE_SKIP_TASKBAR") ||
		x.HasAtom(w, "_NET_WM_WINDOW_TYPE", "_NET_WM_WINDOW_TYPE_DOCK", "_NET_WM_WINDOW_TYPE_DESKTOP",
			"_NET_WM_WINDOW_TYPE_SPLASH", "_NET_WM_WINDOW_TYPE_TOOLBAR", "_NET_WM_WINDOW_TYPE_MENU")
}

func (x *X) Urgent(w xproto.Window) bool {
	if x.HasAtom(w, "_NET_WM_STATE", "_NET_WM_STATE_DEMANDS_ATTENTION") {
		return true
	}
	h := x.Prop32(w, "WM_HINTS")
	return len(h) > 0 && h[0]&(1<<8) != 0
}

// WindowIcon picks the smallest _NET_WM_ICON image that covers size, or the largest one.
func (x *X) WindowIcon(w xproto.Window, size int) *image.RGBA {
	v := x.Prop32(w, "_NET_WM_ICON")
	var best []uint32
	bw, bh := 0, 0
	for len(v) > 2 {
		iw, ih := int(v[0]), int(v[1])
		if iw <= 0 || ih <= 0 || iw > 4096 || ih > 4096 || len(v)-2 < iw*ih {
			break
		}
		if bw == 0 || (bw < size && iw > bw) || (iw >= size && iw < bw) {
			best, bw, bh = v[2:2+iw*ih], iw, ih
		}
		v = v[2+iw*ih:]
	}
	if best == nil {
		return nil
	}
	img := image.NewNRGBA(image.Rect(0, 0, bw, bh))
	for i, p := range best {
		img.Pix[i*4], img.Pix[i*4+1], img.Pix[i*4+2], img.Pix[i*4+3] = byte(p>>16), byte(p>>8), byte(p), byte(p>>24)
	}
	return Fit(img, size)
}

// Put uploads img to an ARGB window, in strips that fit the X request limit.
func (x *X) Put(w xproto.Window, gc xproto.Gcontext, img *image.RGBA) { x.PutDepth(w, gc, img, 32) }

// PutAt uploads img to a part of the window.
func (x *X) PutAt(w xproto.Window, gc xproto.Gcontext, img *image.RGBA, at image.Point) {
	x.upload(w, gc, img, at, 32)
}

func (x *X) PutDepth(w xproto.Window, gc xproto.Gcontext, img *image.RGBA, depth byte) {
	x.upload(w, gc, img, image.Point{}, depth)
}

func (x *X) upload(w xproto.Window, gc xproto.Gcontext, img *image.RGBA, at image.Point, depth byte) {
	b := img.Rect
	if b.Empty() {
		return
	}
	widthBytes := b.Dx() * 4
	rows := max(1, 200000/widthBytes)
	for y := 0; y < b.Dy(); y += rows {
		n := min(rows, b.Dy()-y)
		buf := make([]byte, n*widthBytes)
		for r := 0; r < n; r++ {
			off := img.PixOffset(b.Min.X, b.Min.Y+y+r)
			row := img.Pix[off : off+widthBytes]
			pix.Swap(buf[r*widthBytes:(r+1)*widthBytes], row)
		}
		xproto.PutImage(x.Conn, xproto.ImageFormatZPixmap, xproto.Drawable(w), gc,
			uint16(b.Dx()), uint16(n), int16(at.X), int16(at.Y+y), 0, depth, buf)
	}
}

// PID asks the X server which local process owns w. Unlike _NET_WM_PID, the
// answer does not come from the client, so it cannot point at another process.
func (x *X) PID(w xproto.Window) int {
	if !x.HasRes {
		return 0
	}
	r, err := res.QueryClientIds(x.Conn, 1,
		[]res.ClientIdSpec{{Client: uint32(w), Mask: res.ClientIdMaskLocalClientPID}}).Reply()
	if err != nil {
		return 0
	}
	for _, id := range r.Ids {
		if id.Spec.Mask == res.ClientIdMaskLocalClientPID && len(id.Value) > 0 {
			return int(int32(id.Value[0]))
		}
	}
	return 0
}

// Kill ends the process behind w, or cuts its X connection if the process is unknown.
func (x *X) Kill(w xproto.Window) {
	if pid := x.PID(w); pid > 1 && pid != os.Getpid() {
		if err := syscall.Kill(pid, syscall.SIGKILL); err == nil || err == syscall.ESRCH {
			return
		}
	}
	xproto.KillClient(x.Conn, uint32(w))
}
