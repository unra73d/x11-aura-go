package frame

import (
	"errors"
	"image"
	"log"
	"time"

	"github.com/jezek/xgb/shape"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/part"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// place is what the picture depends on.
type place struct {
	client, frame xproto.Window
	at, size      image.Point
}

type accent struct {
	x     *ui.X
	theme conf.Theme
	fonts *ui.Fonts
	now   place
	w     xproto.Window
}

const pause = 15 * time.Millisecond

// Run follows the active window.
func Run(p *part.Part) error {
	x, err := p.Open()
	if err != nil {
		return err
	}
	if err := ui.Extension(x.Conn, "SHAPE"); err != nil {
		return err // it would catch the clicks
	}
	l := &accent{x: x}
	l.load()
	xproto.ChangeWindowAttributes(x.Conn, x.Root, xproto.CwEventMask, []uint32{xproto.EventMaskPropertyChange})
	active := x.Atom("_NET_ACTIVE_WINDOW")
	watched := map[xproto.Atom]bool{active: true, xproto.AtomWmName: true}
	icon := x.Atom("_NET_WM_ICON")
	for _, n := range []string{"_NET_FRAME_EXTENTS", "_NET_WM_STATE", "_NET_WM_NAME"} {
		watched[x.Atom(n)] = true
	}
	events := p.Events(x)
	l.update(true)
	// A window that is moved or resized sends many events, and one update does for all of them.
	var soon <-chan time.Time
	again := false
	for {
		select {
		case <-p.Done():
			return p.Err()
		case <-p.Reload:
			l.load()
			l.update(true)
		case <-soon:
			l.update(again)
			soon, again = nil, false
		case ev, ok := <-events:
			if !ok {
				return errors.New("lost the X connection")
			}
			switch e := ev.(type) {
			case xproto.PropertyNotifyEvent:
				again = again || e.Atom == icon
				if soon == nil && (watched[e.Atom] || e.Atom == icon) {
					soon = time.After(pause)
				}
			case xproto.ConfigureNotifyEvent, xproto.ReparentNotifyEvent:
				if soon == nil {
					soon = time.After(pause)
				}
			case xproto.DestroyNotifyEvent:
				if e.Window == l.now.client || e.Window == l.now.frame {
					l.now, l.w = place{}, 0 // our window has gone with the frame
				}
			}
		}
	}
}

func (l *accent) load() {
	t, err := conf.LoadTheme()
	if err != nil {
		log.Print(err)
	}
	l.theme, l.fonts = t, ui.OpenFonts(t.Font, true)
}

// find tells where the accent belongs. The size is empty if there is no room for it.
func (l *accent) find() (p place) {
	v := l.x.Prop32(l.x.Root, "_NET_ACTIVE_WINDOW")
	if len(v) == 0 || v[0] == 0 {
		return p
	}
	p.client = xproto.Window(v[0])
	for w := p.client; ; {
		q, err := xproto.QueryTree(l.x.Conn, w).Reply()
		if err != nil || q.Parent == 0 {
			return place{}
		}
		if q.Parent == l.x.Root {
			p.frame = w
			break
		}
		w = q.Parent
	}
	e := l.x.Prop32(p.client, "_NET_FRAME_EXTENTS") // left, right, top, bottom
	g, err := xproto.GetGeometry(l.x.Conn, xproto.Drawable(p.frame)).Reply()
	if p.frame == p.client || err != nil || len(e) < 4 {
		return p
	}
	p.at, p.size = room(int(g.Width), [4]int{int(e[0]), int(e[1]), int(e[2]), int(e[3])}, l.fonts.Width(l.x.Title(p.client), titlePx))
	return p
}

const titlePx = 14 // about the size of the title

// room is the left tenth of the title, or less if the name of the window comes so far. Our theme has a line of one
// pixel above the title and one below.
func room(width int, extents [4]int, text int) (at, size image.Point) {
	at = image.Pt(extents[0], 1)
	inner, high := width-extents[0]-extents[1], extents[2]-2
	wide := min(max(inner/10, 72), (inner-text*11/10)/2-8)
	if high < 12 || wide < 32 {
		return at, image.Point{}
	}
	return at, image.Pt(wide, high)
}

func (l *accent) update(again bool) {
	p := l.find()
	if p == l.now && !again {
		return
	}
	c := l.x.Conn
	if p.client != l.now.client || p.frame != l.now.frame {
		for _, w := range []xproto.Window{l.now.client, l.now.frame} {
			if w != 0 {
				xproto.ChangeWindowAttributes(c, w, xproto.CwEventMask, []uint32{0})
			}
		}
		if p.client != 0 {
			xproto.ChangeWindowAttributes(c, p.client, xproto.CwEventMask, []uint32{xproto.EventMaskPropertyChange | xproto.EventMaskStructureNotify})
		}
		if p.frame != 0 && p.frame != p.client {
			xproto.ChangeWindowAttributes(c, p.frame, xproto.CwEventMask, []uint32{xproto.EventMaskStructureNotify})
		}
	}
	old := l.w
	l.now, l.w = p, 0
	if p.size != (image.Point{}) {
		l.show(p)
	}
	if old != 0 { // after the new one is there, so that nothing flickers
		xproto.DestroyWindow(c, old)
	}
	l.x.Sync()
}

func (l *accent) show(p place) {
	c := l.x.Conn
	g, err := xproto.GetGeometry(c, xproto.Drawable(p.frame)).Reply()
	if err != nil || g.Depth != 24 && g.Depth != 32 {
		return
	}
	side := iconSize(p.size.Y)
	icon := l.x.WindowIcon(p.client, side)
	if icon == nil {
		_, class := l.x.Class(p.client)
		icon = ui.LetterIcon(l.fonts, class, side)
	}
	img := picture(p.size, l.theme, icon)
	w, _ := xproto.NewWindowId(c)
	// The depth and the visual are those of the frame.
	xproto.CreateWindow(c, 0, w, p.frame, int16(p.at.X), int16(p.at.Y), uint16(p.size.X), uint16(p.size.Y), 0,
		xproto.WindowClassInputOutput, 0, xproto.CwOverrideRedirect, []uint32{1})
	shape.Rectangles(c, shape.SoSet, shape.SkInput, xproto.ClipOrderingUnsorted, w, 0, 0, nil)
	// As a background, the X server draws it by itself whenever it has to.
	pix, _ := xproto.NewPixmapId(c)
	xproto.CreatePixmap(c, g.Depth, pix, xproto.Drawable(w), uint16(p.size.X), uint16(p.size.Y))
	gc, _ := xproto.NewGcontextId(c)
	xproto.CreateGC(c, gc, xproto.Drawable(pix), 0, nil)
	l.x.PutDepth(xproto.Window(pix), gc, img, g.Depth)
	xproto.ChangeWindowAttributes(c, w, xproto.CwBackPixmap, []uint32{uint32(pix)})
	xproto.FreeGC(c, gc)
	xproto.FreePixmap(c, pix)
	xproto.MapWindow(c, w)
	l.w = w
}
