// Aura-wm is the window manager: it draws the frames, and places, moves, stacks and focuses the windows.
//
// It is a process of its own. When it falls, the X server gives the windows back to the screen, and the next copy
// takes them over with their states.
package wm

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/randr"
	"github.com/jezek/xgb/shape"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/part"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

type Config struct {
	conf.Theme
	Desktops int
	Mouse    uint16 // the modifier for moving windows with the mouse, or 0
	Snap     bool   // the edges of windows pull each other
	Tile     bool   // windows fill a half of the screen when they are moved to its edge
	Keys     map[string]string
}

// The keys that work without a config.
var defaultKeys = map[string]string{
	"alt+f4":           ":close",
	"alt+escape":       ":lower",
	"super+d":          ":show-desktop",
	"super+left":       ":left",
	"super+right":      ":right",
	"super+up":         ":maximize",
	"super+down":       ":restore",
	"super+f":          ":fullscreen",
	"super+shift+left": ":focus-left", "super+shift+right": ":focus-right",
	"super+shift+up": ":focus-up", "super+shift+down": ":focus-down",
	"ctrl+alt+left": ":previous-desktop", "ctrl+alt+right": ":next-desktop",
	"shift+alt+left": ":send-previous", "shift+alt+right": ":send-next",
	"super+f1": ":desktop-1", "super+f2": ":desktop-2", "super+f3": ":desktop-3", "super+f4": ":desktop-4",
	"ctrl+alt+t": "x-terminal-emulator",
}

func newConfig(t conf.Theme) *Config {
	c := &Config{Theme: t, Desktops: 1, Mouse: xproto.ModMask1, Snap: true, Tile: true, Keys: map[string]string{}}
	for k, v := range defaultKeys {
		c.Keys[k] = v
	}
	return c
}

func loadConfig() (*Config, error) {
	c := newConfig(conf.Theme{})
	return c, conf.LoadThemed(conf.Path("wm"), &c.Theme, c.set)
}

func (c *Config) set(k, v string) (err error) {
	if name, ok := strings.CutPrefix(k, "key."); ok {
		name = strings.ToLower(name)
		if _, _, err = ui.ParseHotkey(name); err != nil {
			return err
		}
		if strings.HasPrefix(v, ":") && !known(v) {
			return fmt.Errorf("unknown action %q", v)
		}
		c.Keys[name] = v
		return nil
	}
	switch k {
	case "desktops":
		err = conf.SetInt(&c.Desktops, k, v, 1, 16)
	case "mouse":
		m, ok := map[string]uint16{"alt": xproto.ModMask1, "super": xproto.ModMask4, "none": 0}[v]
		if !ok {
			return fmt.Errorf("mouse must be alt, super or none, not %q", v)
		}
		c.Mouse = m
	case "snap":
		err = conf.SetBool(&c.Snap, v)
	case "tile":
		err = conf.SetBool(&c.Tile, v)
	default:
		err = c.Theme.Key(k, v)
	}
	return err
}

func Main() {
	replace := flag.Bool("replace", false, "take the place of the window manager that runs now")
	flag.Parse()
	log.SetFlags(0)
	log.SetPrefix("aura-wm: ")
	if err := ui.Prepare(); err != nil {
		log.Fatal(err)
	}
	part.Main(func(p *part.Part) error { return Run(p, *replace) })
}

// Run returns without an error when another window manager takes over.
func Run(p *part.Part, replace bool) error {
	x, err := p.Open()
	if err != nil {
		return err
	}
	if x.HasRandr {
		randr.SelectInput(x.Conn, x.Root, randr.NotifyMaskScreenChange)
	}
	w := &wm{x: x, wins: map[xproto.Window]*client{}, frames: map[xproto.Window]*client{}, cursors: map[string]xproto.Cursor{}, calm: time.NewTimer(time.Hour)}
	w.hasShape = ui.Extension(x.Conn, "SHAPE") == nil
	if err := w.claim(replace); err != nil {
		return err
	}
	events := p.Events(x) // before the grab of the screen, whose requests come as events
	if err := w.start(); err != nil {
		return err
	}
	w.audio = startAudio()
	defer w.audio.stop()
	w.programLookup = startPrograms()
	defer w.programLookup.stop()
	tick := time.NewTimer(time.Hour)
	for {
		var ev xgb.Event
		var ok bool
		var sendMute chan<- muteRequest
		var nextMute muteRequest
		if len(w.mutes) > 0 {
			sendMute, nextMute = w.audio.mutes, w.mutes[0]
		}
		var sendLookup chan<- programRequest
		var nextLookup programRequest
		if len(w.lookups) > 0 {
			sendLookup, nextLookup = w.programLookup.asks, w.lookups[0]
		}
		select {
		case <-p.Done():
			return p.Err()
		case <-p.Reload:
			w.reload()
			continue
		case <-tick.C:
			tick.Reset(w.checkHung())
			continue
		case <-w.calm.C:
			w.uncover(w.backed)
			continue
		case streams := <-w.audio.snapshots:
			w.streams = streams
			w.mapStreams()
			continue
		case sendMute <- nextMute:
			w.mutes = w.mutes[1:]
			continue
		case sendLookup <- nextLookup:
			w.lookups = w.lookups[1:]
			continue
		case res := <-w.programLookup.results:
			w.applyProgram(res)
			continue
		case ev, ok = <-events:
		}
		for ok {
			var next xgb.Event
			more := true
			select {
			case next, ok = <-events:
			default:
				more = false
			}
			// Only the newest place of the pointer matters.
			_, a := ev.(xproto.MotionNotifyEvent)
			_, b := next.(xproto.MotionNotifyEvent)
			if !a || !b || !more {
				if w.handle(ev) {
					return nil
				}
			}
			if !more {
				break
			}
			ev = next
		}
		if !ok {
			return errors.New("lost the X connection")
		}
		w.flush()
		if len(w.closing) > 0 {
			tick.Reset(w.checkHung())
		}
	}
}

// claim becomes the one window manager of the screen.
func (w *wm) claim(replace bool) error {
	x, c := w.x, w.x.Conn
	const name = "WM_S0"
	old := x.Owner(name)
	if (old != 0 || x.WindowManager()) && !replace {
		return errors.New("another window manager is running; -replace takes its place")
	}
	w.own, _ = xproto.NewWindowId(c)
	xproto.CreateWindow(c, 0, w.own, x.Root, -20, -20, 1, 1, 0, xproto.WindowClassInputOnly, 0,
		xproto.CwOverrideRedirect|xproto.CwEventMask, []uint32{1, xproto.EventMaskPropertyChange})
	xproto.SetSelectionOwner(c, w.own, x.Atom(name), 0)
	if x.Owner(name) != w.own {
		return errors.New("cannot become the window manager")
	}
	var err error
	for end := time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		err = xproto.ChangeWindowAttributesChecked(c, x.Root, xproto.CwEventMask, []uint32{
			xproto.EventMaskSubstructureRedirect | xproto.EventMaskSubstructureNotify | xproto.EventMaskStructureNotify |
				xproto.EventMaskPropertyChange | xproto.EventMaskButtonPress | xproto.EventMaskFocusChange}).Check()
		if err == nil || !replace || time.Now().After(end) {
			break
		}
	}
	if err != nil {
		return errors.New("another window manager is running")
	}
	ev := xproto.ClientMessageEvent{Format: 32, Window: x.Root, Type: x.Atom("MANAGER"),
		Data: xproto.ClientMessageDataUnionData32New([]uint32{0, uint32(x.Atom(name)), uint32(w.own), 0, 0})}
	xproto.SendEvent(c, false, x.Root, xproto.EventMaskStructureNotify, string(ev.Bytes()))
	return nil
}

func (w *wm) reload() {
	w.apply(conf.Logged(loadConfig()))
	w.flush()
}

// handle reports whether another window manager has taken over.
func (w *wm) handle(ev xgb.Event) bool {
	x := w.x
	switch e := ev.(type) {
	case xproto.SelectionClearEvent:
		return e.Owner == w.own
	case xproto.MapRequestEvent:
		if c := w.wins[e.Window]; c != nil {
			w.activate(c)
		} else {
			w.manage(e.Window, false)
		}
	case xproto.UnmapNotifyEvent:
		if c := w.wins[e.Window]; c != nil && c.withdrawn(e.Event, x.Root, e.Sequence) {
			w.unmanage(c, false)
		}
	case xproto.DestroyNotifyEvent:
		if c := w.wins[e.Window]; c != nil {
			w.unmanage(c, true)
		}
	case xproto.ReparentNotifyEvent:
		if c := w.wins[e.Window]; c != nil && e.Parent != c.frame {
			w.unmanage(c, true)
		}
	case xproto.ConfigureRequestEvent:
		w.configureRequest(e)
	case xproto.ConfigureNotifyEvent:
		if e.Window == x.Root {
			w.screensChanged()
		}
	case randr.ScreenChangeNotifyEvent:
		w.screensChanged()
	case xproto.ClientMessageEvent:
		w.message(e)
	case xproto.PropertyNotifyEvent:
		if e.Window == w.own && w.taking != nil {
			w.tell(w.taking, "WM_TAKE_FOCUS", e.Time)
			w.taking = nil
		}
		if c := w.wins[e.Window]; c != nil {
			w.property(c, e.Atom)
		}
	case xproto.FocusInEvent:
		w.focusMoved()
	case xproto.ExposeEvent:
		if c := w.frames[e.Window]; c != nil && e.Count == 0 {
			w.draw(c)
		} else if e.Window == w.hint {
			w.drawHint()
		}
	case shape.NotifyEvent:
		if c := w.wins[e.AffectedWindow]; c != nil && e.ShapeKind == shape.SkBounding {
			c.shaped = e.Shaped
			w.reshape(c)
		}
	case xproto.ButtonPressEvent:
		w.time = e.Time
		w.press(e)
	case xproto.ButtonReleaseEvent:
		w.time = e.Time
		w.release(e)
	case xproto.MotionNotifyEvent:
		w.time = e.Time
		w.motion(e)
	case xproto.LeaveNotifyEvent:
		if c := w.frames[e.Event]; c != nil && w.drag == nil {
			w.hover(c, noButton)
		}
	case xproto.KeyPressEvent:
		w.time = e.Time
		w.key(e)
	case xproto.MappingNotifyEvent:
		if e.Request != xproto.MappingPointer {
			w.grabKeys()
		}
	}
	return false
}
