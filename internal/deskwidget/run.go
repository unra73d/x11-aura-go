// Package deskwidget shows the widgets that lie on the desktop under the windows.
package deskwidget

import (
	"errors"
	"log"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/randr"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/part"
	"github.com/unra73d/x11-aura-go/internal/screens"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"github.com/unra73d/x11-aura-go/internal/widget"
)

// Run is the desktop widgets as a part of the desktop.
func Run(p *part.Part, locked func() bool) error {
	x, err := p.Open()
	if err != nil {
		return err
	}
	if err := ui.Extension(x.Conn, "SHAPE"); err != nil {
		return err
	}
	v := &view{x: x, p: p, locked: locked, posts: make(chan func(), 256), store: newStore()}
	p.Defer(func() {
		for _, it := range v.items {
			if it.win != nil {
				it.win.destroy()
			}
			if it.copy != nil {
				widget.Shared().RemoveCopy(it.copy)
			}
		}
		v.close()
	})
	xproto.ChangeWindowAttributes(x.Conn, x.Root, xproto.CwEventMask,
		[]uint32{xproto.EventMaskSubstructureNotify | xproto.EventMaskPropertyChange})
	if x.HasRandr {
		randr.SelectInput(x.Conn, x.Root, randr.NotifyMaskScreenChange)
	}
	events := p.Events(x)

	check := time.NewTimer(time.Hour)
	check.Stop()
	defer check.Stop()
	var checkC <-chan time.Time
	armCheck := func() {
		if len(v.places) == 0 {
			if checkC != nil {
				check.Stop()
				checkC = nil
			}
			return
		}
		if checkC == nil {
			check.Reset(2 * time.Second)
			checkC = check.C
		}
	}
	soon := time.NewTimer(time.Hour)
	soon.Stop()
	defer soon.Stop()
	var soonC <-chan time.Time
	armSoon := func() {
		if soonC == nil {
			soon.Reset(200 * time.Millisecond)
			soonC = soon.C
		}
	}

	v.p.Go(v.serveStore)
	defer v.stopStore()
	v.queueReload()
	for {
		select {
		case <-p.Done():
			return p.Err()
		case <-p.Reload:
			v.cancelInput()
			v.stopEditing()
			v.queueReload()
		case <-checkC:
			checkC = nil
			v.check()
			armCheck()
		case <-soonC:
			soonC = nil
			v.syncVisible()
			restack(v.x, v.wins())
		case ev, ok := <-events:
			if !ok {
				return errors.New("lost the X connection")
			}
			if v.handle(ev) {
				armSoon()
			}
		case f := <-v.posts:
			f()
			armCheck()
		}
	}
}

// readMonitors reads the monitors again and reports whether they changed.
func (v *view) readMonitors(logErr bool) bool {
	list, _, err := screens.Read(v.x)
	if err != nil {
		if logErr {
			log.Print("desktop widgets: ", err)
		}
		return false
	}
	if screens.Encode(list) == screens.Encode(v.monitors) {
		v.monitors = list
		return false
	}
	v.monitors = list
	return true
}

// ours reports whether w is one of the windows that the part itself moves or shows.
func (v *view) ours(w xproto.Window) bool {
	if w == 0 {
		return false
	}
	if w == v.menuWin {
		return true
	}
	for _, c := range v.closes {
		if c != nil && c.win != nil && c.win.id == w {
			return true
		}
	}
	for _, it := range v.items {
		if it.win != nil && it.win.id == w {
			return true
		}
	}
	return false
}

// watched reports whether a property can change what is visible or the stacking.
func (v *view) watched(atom xproto.Atom) bool {
	for _, n := range []string{"_NET_CLIENT_LIST_STACKING", "_NET_ACTIVE_WINDOW", "_NET_CURRENT_DESKTOP", "_NET_SHOWING_DESKTOP"} {
		if atom == v.x.Atom(n) {
			return true
		}
	}
	return false
}

// handle handles an X event. It reports whether root events may have changed what is seen.
func (v *view) handle(ev xgb.Event) bool {
	if v.menu != nil && v.menuEvent(ev) {
		return false
	}
	switch e := ev.(type) {
	case xproto.ButtonPressEvent:
		v.press(e)
	case xproto.MotionNotifyEvent:
		v.motion(e)
	case xproto.ButtonReleaseEvent:
		v.release(e)
	case randr.ScreenChangeNotifyEvent:
		if v.readMonitors(true) {
			v.cancelInput()
			v.stopEditing()
			v.apply(false)
		}
	case xproto.ExposeEvent:
		if c := v.closeAtWin(e.Window); c != nil {
			v.drawClose(c)
		}
	case xproto.PropertyNotifyEvent:
		return v.watched(e.Atom)
	case xproto.ConfigureNotifyEvent:
		return !v.ours(e.Event) && !v.ours(e.Window)
	case xproto.MapNotifyEvent:
		return !v.ours(e.Event) && !v.ours(e.Window)
	case xproto.UnmapNotifyEvent:
		return !v.ours(e.Event) && !v.ours(e.Window)
	case xproto.DestroyNotifyEvent:
		return !v.ours(e.Event) && !v.ours(e.Window)
	case xproto.ReparentNotifyEvent:
		return !v.ours(e.Event) && !v.ours(e.Window)
	}
	return false
}

// check runs while there are placements: it notices a compositor, screen, lock or monitor change.
func (v *view) check() {
	v.composited = v.x.Composited()
	if v.editing && !v.composited {
		v.stopEditing()
	}
	if v.readMonitors(false) {
		v.stopEditing()
		v.apply(false)
	}
	v.syncVisible()
	v.syncCloseButtons()
	restack(v.x, v.wins())
}

func (v *view) close() {
	v.cancelInput()
	v.editing = false
	v.dropCloses()
	if v.menuWin != 0 {
		xproto.DestroyWindow(v.x.Conn, v.menuWin)
		xproto.FreeGC(v.x.Conn, v.menuGC)
		v.menuWin, v.menuGC = 0, 0
	}
}
