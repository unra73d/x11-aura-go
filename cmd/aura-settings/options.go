package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

type kind int

const (
	toggle kind = iota
	number
	pick
	text
	colour
	hotkey
	list    // lines of a key that repeats, in an order
	heading // no value
)

// option is one setting: a key in one of the files.
type option struct {
	kind            kind
	file, key       string
	label, help     string
	value           string   // when the file does not have it
	choices         []string // for pick; the text to show may follow after a |
	low, high, step int
	check           func(string) error

	// These replace the file, for what is not in one or not in this form.
	read  func() string
	write func(string) error
	lines func() []string
	store func([]string) error
}

type page struct {
	name    string
	options []option
	fresh   func() []option // makes the options again every time
}

func pages(t *trial) []page {
	return []page{
		{name: "Look", options: []option{
			{kind: colour, file: "theme", key: "background", label: "Background", help: "#rrggbb, and two more digits for opacity", value: "#181a20b0"},
			{kind: colour, file: "theme", key: "text", label: "Text", value: "#eeeeee"},
			{kind: colour, file: "theme", key: "accent", label: "Accent", value: "#8fc7ff"},
			{kind: colour, file: "theme", key: "highlight", label: "Highlight", value: "#ffffff30"},
			{kind: pick, file: "theme", key: "icon_theme", label: "Icons", value: "hicolor", choices: iconThemes()},
			{kind: text, file: "theme", key: "font", label: "Font file", help: "A .ttf file. Empty: one is chosen", check: fileOrNothing},
			{kind: toggle, file: "session", key: "dark", label: "Dark programs", help: "GTK programs and web pages", value: "true"},
			{kind: pick, file: "session", key: "gtk_theme", label: "Theme of GTK programs", choices: gtkThemes()},
			{kind: text, file: "session", key: "gtk_font", label: "Font of GTK programs", help: "For example Noto Sans 11"},
			{kind: number, file: "session", key: "dpi", label: "Size of their text", help: "In dpi. 96 is normal", value: "96", low: 48, high: 480, step: 12},
			{kind: text, file: "session", key: "wallpaper", label: "Wallpaper", help: "A PNG or JPEG file", check: fileOrNothing},
			{kind: colour, file: "session", key: "wallpaper_color", label: "Colour without a wallpaper", value: "#20242c"},
		}},
		{name: "Dock", options: []option{
			{kind: toggle, file: "session", key: "dock", label: "Show the dock", value: "true"},
			{kind: pick, file: "dock", key: "position", label: "Edge", value: "left", choices: []string{"left|Left", "right|Right", "top|Top", "bottom|Bottom"}},
			{kind: number, file: "dock", key: "icon_size", label: "Icon size", value: "48", low: 16, high: 256, step: 4},
			{kind: toggle, file: "dock", key: "autohide", label: "Hide when not in use", value: "true"},
			{kind: toggle, file: "dock", key: "fill", label: "Fill the whole edge", value: "true"},
			{kind: toggle, file: "dock", key: "tray", label: "Small icons at the end (tray)", value: "true"},
			{kind: toggle, file: "dock", key: "tooltips", label: "Tooltips", value: "true"},
			{kind: number, file: "dock", key: "show_delay", label: "Wait before showing, ms", value: "50", high: 5000, step: 50},
			{kind: number, file: "dock", key: "hide_delay", label: "Wait before hiding, ms", value: "600", high: 5000, step: 50},
			{kind: heading, label: "Icons in the dock"},
			{kind: list, file: "dock", key: "item", label: "Add a program or a widget", check: dockItem},
		}},
		{name: "Notifications", options: []option{
			{kind: toggle, file: "session", key: "notify", label: "Show notifications", value: "true"},
			{kind: toggle, file: "notify", key: "quiet", label: "Do not disturb", help: "Only critical ones are shown", value: "false"},
			{kind: pick, file: "notify", key: "corner", label: "Corner", value: "top-right", choices: []string{"top-right|Top right", "top-left|Top left", "bottom-right|Bottom right", "bottom-left|Bottom left"}},
			{kind: number, file: "notify", key: "timeout", label: "Seconds on the screen", value: "7", low: 1, high: 600, step: 1},
			{kind: number, file: "notify", key: "max", label: "How many at once", value: "5", low: 1, high: 20, step: 1},
		}},
		{name: "Launcher", options: []option{
			{kind: toggle, file: "session", key: "run", label: "Use the launcher", value: "true"},
			{kind: hotkey, file: "run", key: "key", label: "Hotkey", help: "Click, then press the keys", value: "super+space"},
			{kind: number, file: "run", key: "rows", label: "Lines in the list", value: "8", low: 1, high: 20, step: 1},
		}},
		{name: "Clipboard", options: []option{
			{kind: toggle, file: "session", key: "clip", label: "Remember what was copied", help: "Only until you log out, and never from password managers that say so", value: "true"},
			{kind: hotkey, file: "clip", key: "key", label: "Hotkey", help: "Click, then press the keys", value: "super+v"},
			{kind: number, file: "clip", key: "max", label: "How many things", value: "50", low: 1, high: 500, step: 5},
			{kind: number, file: "clip", key: "rows", label: "Lines in the list", value: "8", low: 1, high: 20, step: 1},
		}},
		{name: "Screens", fresh: t.options},
		{name: "Glow", options: []option{
			{kind: toggle, file: "session", key: "glow", label: "Glow with the sound", help: "Needs a compositor and PipeWire", value: "true"},
			{kind: text, file: "session", key: "glow_args", label: "Options", help: "For example -split, or -edge top -strength 0.3"},
		}},
		{name: "Keys", options: []option{
			{kind: toggle, file: "session", key: "media_keys", label: "Volume, brightness and player keys", value: "true"},
			{kind: heading, label: "Hotkeys"},
			hotkeyOption(),
		}},
		{name: "Desktop", options: []option{
			{kind: pick, file: "session", key: "wm", label: "Window manager", help: "Changes at the next login", value: "auto",
				choices: installed("openbox", "xfwm4", "icewm", "marco", "kwin_x11", "metacity", "jwm", "fluxbox", "i3")},
			{kind: pick, file: "session", key: "compositor", label: "Compositor", help: "Draws transparency", value: "auto",
				choices: append(installed("picom", "xcompmgr"), "none|None")},
			{kind: pick, file: "session", key: "locker", label: "Screen locker", value: "auto",
				choices: append(installed("xsecurelock", "i3lock", "slock", "xlock"), "none|None")},
			{kind: toggle, file: "session", key: "lock_on_sleep", label: "Lock when the computer sleeps", value: "true"},
			{kind: number, file: "session", key: "lock_after", label: "Lock after, minutes", help: "Without input. 0 is never", value: "15", high: 480, step: 5},
			{kind: number, file: "session", key: "screen_off", label: "Screen off after, minutes", value: "10", high: 480, step: 5},
			{kind: toggle, file: "session", key: "battery_warning", label: "Warn when the battery is low", value: "true"},
			{kind: toggle, file: "session", key: "auth", label: "Ask for the password for administrators", value: "true"},
			{kind: text, file: "session", key: "keyboard", label: "Keyboard layouts", help: "For example us,ua. Empty: leave them as they are"},
			{kind: text, file: "session", key: "keyboard_options", label: "Keyboard options", help: "For example grp:alt_shift_toggle"},
			{kind: toggle, file: "session", key: "xdg_autostart", label: "Start programs that ask for it at login", value: "true"},
			{kind: heading, label: "Commands to run at login"},
			{kind: list, file: "session", key: "autostart", label: "Add a command"},
		}},
	}
}

func installed(names ...string) []string {
	list := []string{"auto|Automatic"}
	for _, n := range names {
		if _, err := exec.LookPath(n); err == nil {
			list = append(list, n)
		}
	}
	return list
}

func iconThemes() (list []string) {
	for _, d := range []string{filepath.Join(conf.Home(), ".icons"), filepath.Join(conf.Home(), ".local/share/icons"), "/usr/share/icons"} {
		found, _ := filepath.Glob(filepath.Join(d, "*", "index.theme"))
		for _, f := range found {
			// Themes for the pointer have no folders with sizes.
			if m, _ := filepath.Glob(filepath.Join(filepath.Dir(f), "*x*")); len(m) > 0 {
				list = append(list, filepath.Base(filepath.Dir(f)))
			}
		}
	}
	slices.Sort(list)
	return slices.Compact(append(list, "hicolor"))
}

func fileOrNothing(s string) error {
	if s == "" {
		return nil
	}
	st, err := os.Stat(conf.Expand(s))
	if err != nil {
		return errors.New("there is no such file")
	}
	if !st.Mode().IsRegular() {
		return errors.New("this is not a file")
	}
	return nil
}

var widgets = []string{"clock", "battery", "keyboard", "wifi", "volume"}

func dockItem(s string) error {
	if !slices.Contains(widgets, s) && apps.Find(s) == nil {
		return errors.New("no such program")
	}
	return nil
}

func (o *option) valid(v string) error {
	switch o.kind {
	case colour:
		_, err := conf.ParseColor(v)
		return err
	case hotkey:
		if v == "none" {
			return nil
		}
		_, _, err := ui.ParseHotkey(v)
		return err
	case number:
		n, err := strconv.Atoi(v)
		if err != nil || n < o.low || n > o.high {
			return errors.New("not a good number")
		}
	}
	if o.check != nil {
		return o.check(v)
	}
	return nil
}

func (o *option) get() string {
	if o.read != nil {
		return o.read()
	}
	f, err := conf.Open(conf.Path(o.file))
	if err != nil {
		return o.value
	}
	v := f.Get(o.key, o.value)
	if v == "" && o.kind != text {
		return o.value
	}
	return v
}

func (o *option) all() []string {
	if o.lines != nil {
		return o.lines()
	}
	f, err := conf.Open(conf.Path(o.file))
	if err != nil {
		return nil
	}
	return slices.DeleteFunc(f.All(o.key), func(s string) bool { return s == "" })
}

// set saves the values and tells the programs that use them.
func (o *option) set(vals ...string) error {
	if o.write != nil {
		return o.write(vals[0])
	}
	if o.store != nil {
		return o.store(vals)
	}
	f, err := conf.Open(conf.Path(o.file))
	if err != nil {
		return err
	}
	f.Set(o.key, vals...)
	if err := f.Save(); err != nil {
		return err
	}
	return o.tell()
}

// tell makes the programs that use the option read it again.
func (o *option) tell() error {
	switch o.file {
	case "session", "theme":
		if o.key == "wm" || o.key == "autostart" {
			return nil // for the next login
		}
		if o.file == "theme" {
			conf.Reload("aura-dock", "aura-notify", "aura-run", "aura-clip", "aura-auth", "aura-files")
		}
		out, err := exec.Command("aura-session", "reload").CombinedOutput()
		if err != nil && !strings.Contains(string(out), "not running") {
			return errors.New(strings.TrimSpace(string(out)))
		}
	default:
		conf.Reload("aura-" + o.file)
	}
	return nil
}

func gtkThemes() []string {
	list := []string{"|Adwaita"}
	for _, d := range []string{filepath.Join(conf.Home(), ".themes"), filepath.Join(conf.Home(), ".local/share/themes"), "/usr/share/themes"} {
		found, _ := filepath.Glob(filepath.Join(d, "*", "gtk-3.0"))
		for _, f := range found {
			list = append(list, filepath.Base(filepath.Dir(f)))
		}
	}
	slices.Sort(list[1:])
	return slices.Compact(list)
}
