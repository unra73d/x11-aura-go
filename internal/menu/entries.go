package menu

import (
	"errors"
	"image"
	"os/exec"
	"slices"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/desk"
	"github.com/unra73d/x11-aura-go/internal/screens"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"github.com/unra73d/x11-aura-go/internal/widget"
)

// entry is one line. Without a label it is a separator.
type entry struct {
	label   string
	confirm string // asked with a second click, if not empty
	mark    bool
	check   bool // keeps room for a mark when it is off
	danger  bool
	run     func(t xproto.Timestamp) error
	submenu []entry // a second menu shown by this row instead of running it
}

func start(args ...string) func(xproto.Timestamp) error {
	return func(xproto.Timestamp) error { return apps.Start("", args...) }
}

func desktopEntries(x *ui.X, at image.Point) []entry {
	list := []entry{{label: "Find a program", run: start("aura-run", "-show")}}
	add := func(label string, args ...string) {
		if _, err := exec.LookPath(args[0]); err == nil {
			list = append(list, entry{label: label, run: start(args...)})
		}
	}
	add("Terminal", "x-terminal-emulator")
	add("Files", "aura-files")
	add("Web browser", "x-www-browser")
	list = append(list, entry{})
	add("Take a screenshot", "aura-shot")
	add("Screens", "aura-settings", "-page", "Screens")
	add("Settings", "aura-settings")
	list = append(list, entry{})
	add("Lock", "aura-session", "lock")
	if _, err := exec.LookPath("dm-tool"); err == nil { // it belongs to LightDM
		add("Switch user", "aura-session", "switch-user")
	}
	list = append(list,
		entry{label: "Sleep", run: start("aura-session", "suspend")},
		entry{label: "Log out", confirm: "Log out?", run: start("aura-session", "logout")},
		entry{label: "Restart", confirm: "Restart?", run: start("aura-session", "reboot")},
		entry{label: "Shut down", confirm: "Shut down?", run: start("aura-session", "poweroff")})
	if sub := widgetEntries(x, at); len(sub) > 0 {
		list = append(list, entry{label: "Add widget", submenu: sub})
	}
	return list
}

// widgetEntries lists the desktop widgets to add, placing one at the original click point.
func widgetEntries(x *ui.X, at image.Point) []entry {
	var list []entry
	for _, w := range widget.List(widget.PlaceDesktop) {
		label, id := w.Name, w.ID
		if label == "" {
			label = id
		}
		list = append(list, entry{label: label, run: func(xproto.Timestamp) error {
			return placeWidget(x, id, at)
		}})
	}
	return list
}

// placeWidget adds a desktop widget at the point where the menu was opened.
func placeWidget(x *ui.X, id string, at image.Point) error {
	list, _, err := screens.Read(x)
	if err != nil {
		return err
	}
	var mon *screens.Output
	for _, o := range list {
		if !o.On {
			continue
		}
		if at.In(o.Area()) {
			mon = o
			break
		}
		if mon == nil || (o.Primary && !mon.Primary) {
			mon = o
		}
	}
	if mon == nil {
		return errors.New("no monitor is on")
	}
	_, err = desk.Add(desk.Placement{
		Widget: id, Monitor: mon.Key(),
		X: at.X - mon.Area().Min.X, Y: at.Y - mon.Area().Min.Y,
		Size: desk.Medium,
	})
	if err != nil {
		return err
	}
	conf.Reload("aura-deskwidget")
	return nil
}

func activeWindow(x *ui.X) xproto.Window {
	if v := x.Prop32(x.Root, "_NET_ACTIVE_WINDOW"); len(v) > 0 {
		return xproto.Window(v[0])
	}
	return 0
}

func windowEntries(x *ui.X, win xproto.Window) []entry {
	w := win
	if w == 0 {
		w = activeWindow(x)
	}
	if w == 0 {
		return nil
	}
	allowed := x.Prop32(w, "_NET_WM_ALLOWED_ACTIONS")
	allows := func(names ...string) bool {
		if len(allowed) == 0 {
			return true
		}
		for _, n := range names {
			if !slices.Contains(allowed, uint32(x.Atom(n))) {
				return false
			}
		}
		return true
	}
	const toggle, user = 2, 2 // the second one tells that a person asks
	state := func(label string, names ...string) entry {
		on := true
		data := []uint32{toggle, 0, 0, user}
		for i, n := range names {
			on = on && x.HasAtom(w, "_NET_WM_STATE", n)
			data[i+1] = uint32(x.Atom(n))
		}
		return entry{label: label, mark: on, check: true, run: func(xproto.Timestamp) error { x.Ask(w, "_NET_WM_STATE", data...); return nil }}
	}
	const iconic = 3
	list := []entry{{label: "Minimize", run: func(xproto.Timestamp) error { x.Ask(w, "WM_CHANGE_STATE", iconic); return nil }}}
	for _, o := range []struct {
		actions []string
		label   string
		states  []string
	}{
		{[]string{"_NET_WM_ACTION_MAXIMIZE_HORZ", "_NET_WM_ACTION_MAXIMIZE_VERT"}, "Maximized",
			[]string{"_NET_WM_STATE_MAXIMIZED_VERT", "_NET_WM_STATE_MAXIMIZED_HORZ"}},
		{[]string{"_NET_WM_ACTION_FULLSCREEN"}, "Full screen", []string{"_NET_WM_STATE_FULLSCREEN"}},
		{[]string{"_NET_WM_ACTION_ABOVE"}, "Always on top", []string{"_NET_WM_STATE_ABOVE"}},
	} {
		if allows(o.actions...) {
			list = append(list, state(o.label, o.states...))
		}
	}
	return append(list,
		entry{},
		entry{label: "Close", run: func(t xproto.Timestamp) error { x.Ask(w, "_NET_CLOSE_WINDOW", uint32(t), user); return nil }},
		entry{label: "Force quit", confirm: "Force quit?", danger: true, run: func(xproto.Timestamp) error { x.Kill(w); return nil }})
}

func listEntries(x *ui.X) (list []entry) {
	active := activeWindow(x)
	for _, v := range x.Prop32(x.Root, "_NET_CLIENT_LIST") {
		w := xproto.Window(v)
		if x.Skip(w) || len(list) >= 30 {
			continue
		}
		title := x.Title(w)
		if title == "" {
			_, title = x.Class(w)
		}
		if title == "" {
			title = "?"
		}
		list = append(list, entry{label: title, mark: w == active, check: true, run: func(t xproto.Timestamp) error {
			x.Ask(w, "_NET_ACTIVE_WINDOW", 2, uint32(t), 0)
			return nil
		}})
	}
	return list
}
