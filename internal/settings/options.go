package settings

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/dock"
	"github.com/unra73d/x11-aura-go/internal/keyboard"
	"github.com/unra73d/x11-aura-go/internal/power"
	"github.com/unra73d/x11-aura-go/internal/sky"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"github.com/unra73d/x11-aura-go/internal/widget"
)

type kind int

const (
	toggle   kind = iota
	number        // a slider
	pick          // buttons side by side, or a list that opens
	chooser       // opens something of its own to choose from
	colour        // opens a palette
	hotkey        // opens a window that waits for the keys
	button        // does something
	list          // lines of a key that repeats, in an order
	heading       // starts a new card
	presets       // whole themes
	monitors      // a map of the screens
)

// option is one setting: a key in one of the files.
type option struct {
	kind            kind
	file, key       string
	id              string // its name for programs, if file.key is not enough
	basic           bool   // a program with basic access may see and change it; keep it false if unsure
	label, help     string
	value           string   // when the file does not have it
	choices         []string // for pick; the text to show may follow after a |
	low, high, step int
	from, to        int              // the ends of the slider, if it is shorter than what is allowed
	stops           []int            // the only places of the slider, if there are any
	show            func(int) string // the number as a text
	check           func(string) error
	name            func(string) string // the value as a text, for a chooser or a list row
	open            func(*window)       // what a button or a chooser does
	add             []adder             // the buttons below a list
	activate        func(*window, row)  // what a click or Return on a list row does
	noIcon          bool                // a list row shows no icon

	// These replace the file, for what is not in one or not in this form.
	read  func() string
	write func(string) error
	lines func() []string
	store func([]string) error
}

// adder is a button that adds to a list.
type adder struct {
	label string
	do    func(*window, *option)
}

type page struct {
	name    string
	options []option
	fresh   func() []option // makes the options again every time
	listed  bool            // the search and Each see these fresh options too
}

func percent(n int) string { return strconv.Itoa(n) + "%" }

func pointerSpeed(n int) string {
	if n == 0 {
		return "Normal"
	}
	return fmt.Sprintf("%+d%%", n)
}
func pixels(n int) string  { return strconv.Itoa(n) + " px" }
func seconds(n int) string { return strconv.Itoa(n) + " s" }

func millis(n int) string {
	if n < 1000 {
		return strconv.Itoa(n) + " ms"
	}
	return strconv.FormatFloat(float64(n)/1000, 'f', -1, 64) + " s"
}

func minutes(n int) string {
	switch {
	case n == 0:
		return "Never"
	case n%60 == 0:
		return strconv.Itoa(n/60) + " h"
	case n > 60:
		return fmt.Sprintf("%d h %d min", n/60, n%60)
	}
	return strconv.Itoa(n) + " min"
}

var (
	minuteStops = []int{0, 1, 2, 3, 5, 10, 15, 20, 30, 45, 60, 90, 120, 180, 240, 480}
	delayStops  = []int{0, 50, 100, 150, 200, 300, 400, 500, 600, 800, 1000, 1500, 2000, 3000, 5000}
)

func powerValue(key string) func() string {
	return func() string { return power.Value(key) }
}

func timerOption(key, label string) option {
	return option{kind: number, file: "session", key: key, label: label, help: "Without input",
		value: power.Settings{}.Value(key), high: power.MaxMinutes, stops: minuteStops, show: minutes, read: powerValue(key)}
}

func profileOption(key, label string) option {
	return option{kind: pick, file: "session", key: key, basic: true, label: label,
		value: power.DefaultProfile(), choices: profileChoices(), read: powerValue(key)}
}

func profileChoices() (list []string) {
	names := map[string]string{
		power.ProfileLowPower:    "Low power",
		power.ProfileBalanced:    "Balanced",
		power.ProfilePerformance: "Performance",
	}
	for _, name := range power.Profiles() {
		list = append(list, name+"|"+names[name])
	}
	return list
}

func pages(t *trial) []page {
	return []page{
		{name: "Look", options: []option{
			{kind: presets, label: "Theme"},
			{kind: heading, label: "Colours"},
			{kind: colour, file: "theme", key: "background", basic: true, label: "Background", help: "Of the dock, the menus and the windows of Aura", value: "#181a20b0"},
			{kind: colour, file: "theme", key: "text", basic: true, label: "Text", value: "#eeeeee"},
			{kind: colour, file: "theme", key: "accent", basic: true, label: "Accent", help: "Marks and switches", value: "#8fc7ff"},
			{kind: colour, file: "theme", key: "highlight", basic: true, label: "Highlight", help: "Behind what is chosen", value: "#ffffff30"},
			{kind: heading, label: "Wallpaper"},
			{kind: chooser, file: "session", key: "wallpaper", basic: true, label: "Picture", check: wallpaper, name: wallpaperName, open: chooseWallpaper},
			{kind: colour, file: "session", key: "wallpaper_color", basic: true, label: "Colour", help: "Without a picture", value: "#20242c"},
			{kind: heading, label: "Font and icons"},
			{kind: chooser, file: "theme", key: "font", basic: true, label: "Font", check: fileOrNothing, name: fontName, open: chooseFont},
			{kind: pick, file: "theme", key: "icon_theme", basic: true, label: "Icons", value: "hicolor", choices: iconThemes()},
			{kind: heading, label: "Windows"},
			{kind: pick, file: "session", key: "frames", basic: true, label: "Frames of Openbox", help: "If it is the window manager", value: "auto", choices: frameThemes()},
			{kind: heading, label: "Other programs"},
			{kind: toggle, file: "session", key: "dark", basic: true, label: "Dark programs", help: "GTK programs and web pages", value: "true"},
			{kind: pick, file: "session", key: "gtk_theme", basic: true, label: "Theme of GTK programs", choices: gtkThemes()},
			{kind: chooser, file: "session", key: "gtk_font", basic: true, label: "Font of GTK programs", check: plainText, name: gtkFontName, open: chooseGTKFont},
			{kind: number, id: "session.gtk_font_size", basic: true, label: "Size of their font", low: 6, high: 32, step: 1, from: 8, to: 20, value: "11", read: gtkFontSize, write: setGTKFontSize,
				show: func(n int) string { return strconv.Itoa(n) + " pt" }},
			{kind: number, file: "session", key: "dpi", basic: true, label: "Size of everything in them", value: "96", low: 48, high: 480, step: 1,
				stops: []int{72, 84, 96, 108, 120, 132, 144, 168, 192, 240, 288}, show: func(n int) string { return percent((n*100 + 48) / 96) }},
		}},
		{name: "Dock", options: []option{
			{kind: toggle, file: "session", key: "dock", basic: true, label: "Show the dock", value: "true"},
			{kind: pick, file: "dock", key: "position", basic: true, label: "Edge", value: "left", choices: []string{"left|Left", "right|Right", "top|Top", "bottom|Bottom"}},
			{kind: number, file: "dock", key: "icon_size", basic: true, label: "Icon size", value: "48", low: 16, high: 256, step: 4, from: 24, to: 128, show: pixels},
			{kind: toggle, file: "dock", key: "fill", basic: true, label: "Fill the whole edge", value: "true"},
			{kind: toggle, file: "dock", key: "tray", basic: true, label: "Small icons at the end", help: "Widgets and programs in the background", value: "true"},
			{kind: toggle, file: "dock", key: "tooltips", basic: true, label: "Names beside the icons", help: "When the pointer is on them", value: "true"},
			{kind: toggle, file: "dock", key: "previews", basic: true, label: "Pictures of the windows", help: "When the pointer is on an icon", value: "true"},
			{kind: heading, label: "Hiding"},
			{kind: toggle, file: "dock", key: "autohide", basic: true, label: "Hide when not in use", value: "true"},
			{kind: number, file: "dock", key: "show_delay", basic: true, label: "Wait before showing", value: "50", high: 5000, stops: delayStops, show: millis},
			{kind: number, file: "dock", key: "hide_delay", basic: true, label: "Wait before hiding", value: "600", high: 5000, stops: delayStops, show: millis},
			{kind: heading, label: "In the dock", help: "Drag to change the order"},
			{kind: list, file: "dock", key: "item", check: dockItem, add: []adder{{"Add a program", addDockProgram}, {"Add a widget", addWidget}}},
		}},
		{name: "Panel", options: []option{
			{kind: toggle, file: "session", key: "panel", basic: true, label: "Show the panel", help: "A bar with the clock, the widgets and the tray", value: "false"},
			{kind: pick, file: "panel", key: "position", basic: true, label: "Edge", value: "top", choices: []string{"top|Top", "bottom|Bottom"}},
			{kind: number, file: "panel", key: "height", basic: true, label: "Height", value: "28", low: 20, high: 80, step: 2, from: 20, to: 60, show: pixels},
			{kind: toggle, file: "panel", key: "menu", basic: true, label: "Menu button", help: "Programs, settings and ways to leave", value: "true"},
			{kind: toggle, file: "panel", key: "title", basic: true, label: "Title of the active window", value: "true"},
			{kind: toggle, file: "panel", key: "autohide", basic: true, label: "Hide when not in use", value: "false"},
			{kind: heading, label: "On the left", help: "Drag to change the order, here or in the panel"},
			{kind: list, file: "panel", key: "left", basic: true, label: "Left widgets", check: panelItem, lines: panelZoneLines("left"), store: panelStore("left"), add: []adder{{"Add a widget", addWidget}}},
			{kind: heading, label: "In the middle"},
			{kind: list, file: "panel", key: "center", basic: true, label: "Middle widgets", check: panelItem, lines: panelZoneLines("center"), store: panelStore("center"), add: []adder{{"Add a widget", addWidget}}},
			{kind: heading, label: "On the right"},
			{kind: list, file: "panel", key: "right", basic: true, label: "Right widgets", check: panelItem, lines: panelZoneLines("right"), store: panelStore("right"), add: []adder{{"Add a widget", addWidget}}},
		}},
		{name: "Notifications", options: []option{
			{kind: toggle, file: "session", key: "notify", label: "Show notifications", value: "true"},
			{kind: toggle, file: "notify", key: "quiet", basic: true, label: "Do not disturb", help: "Only critical ones are shown", value: "false"},
			{kind: pick, file: "notify", key: "corner", basic: true, label: "Corner", value: "top-right", choices: []string{"top-left|Top left", "top-right|Top right", "bottom-left|Bottom left", "bottom-right|Bottom right"}},
			{kind: number, file: "notify", key: "timeout", basic: true, label: "Time on the screen", value: "7", low: 1, high: 600, stops: []int{1, 2, 3, 4, 5, 6, 7, 8, 10, 12, 15, 20, 30, 60}, show: seconds},
			{kind: number, file: "notify", key: "max", basic: true, label: "How many at once", value: "5", low: 1, high: 20, step: 1, from: 1, to: 10},
			{kind: button, label: "See how it looks", value: "Show one", open: testNotification},
		}},
		{name: "Search and windows", options: []option{
			{kind: heading, label: "Find programs"},
			{kind: toggle, file: "session", key: "run", basic: true, label: "Search for programs", value: "true"},
			{kind: hotkey, file: "run", key: "key", label: "Hotkey", value: "alt+space"},
			{kind: heading, label: "Switch between windows"},
			{kind: toggle, file: "session", key: "switch", basic: true, label: "Show the windows while the keys are held", value: "true"},
			{kind: hotkey, file: "switch", key: "key", label: "Hotkey", help: "With Shift it goes back", value: "alt+tab"},
			{kind: heading, label: "Programs in a circle"},
			{kind: toggle, file: "session", key: "ring", basic: true, label: "Show it around the pointer while the keys are held", help: "The programs of the dock, then the windows", value: "true"},
			{kind: hotkey, file: "ring", key: "key", label: "Hotkey", value: "super+a"},
			{kind: heading, label: "Move windows", help: "In the window manager of Aura"},
			{kind: toggle, file: "wm", key: "tile", basic: true, label: "Fill a half of the screen", help: "When a window is moved to its edge", value: "true"},
			{kind: toggle, file: "wm", key: "snap", basic: true, label: "Edges pull each other", value: "true"},
			{kind: pick, file: "wm", key: "mouse", basic: true, label: "Drag windows anywhere with", help: "The left button moves, the right one changes the size", value: "alt",
				choices: []string{"alt|Alt", "super|Super", "none|Nothing"}},
			{kind: number, file: "wm", key: "desktops", basic: true, label: "Desktops", help: "Ctrl+Alt+arrows go between them", value: "1", low: 1, high: 16, step: 1, from: 1, to: 8},
			{kind: heading, label: "Clipboard history"},
			{kind: toggle, file: "session", key: "clip", label: "Remember what was copied", help: "Until you log out. Passwords from password managers are left out", value: "true"},
			{kind: hotkey, file: "clip", key: "key", label: "Hotkey", value: "super+v"},
			{kind: number, file: "clip", key: "max", basic: true, label: "How many things", value: "50", low: 1, high: 500, stops: []int{10, 20, 30, 50, 75, 100, 150, 200, 300, 500}},
			{kind: number, file: "clip", key: "rows", basic: true, label: "Lines in the list", value: "8", low: 1, high: 20, step: 1, from: 3, to: 15},
		}},
		{name: "Screens", fresh: t.options},
		{name: "Aura", fresh: glowOptions},
		{name: "Voice", fresh: voiceOptions},
		{name: "Hotkeys", options: []option{
			{kind: toggle, file: "session", key: "media_keys", label: "Volume, brightness and player keys", value: "true"},
			{kind: heading, label: "Your hotkeys", help: "Click the keys to change them"},
			hotkeyList(),
		}},
		{name: "Keyboard", fresh: keyboardOptions},
		{name: "Mouse and touchpad", listed: true, fresh: func() []option { return pointerOptions(t) }},
		{name: "Power and lock", options: []option{
			{kind: heading, label: "Lock"},
			timerOption(power.LockAfterBattery, "Lock after (battery)"),
			timerOption(power.LockAfterPlugged, "Lock after (mains)"),
			{kind: toggle, file: "session", key: "lock_on_sleep", label: "Lock when the computer sleeps", value: "true"},
			{kind: pick, file: "session", key: "locker", label: "Lock with", value: "auto",
				choices: append(append(installed(), greeter()...), append(installed("xsecurelock", "i3lock", "slock", "xlock")[1:], "none|Nothing")...)},
			{kind: heading, label: "Power"},
			timerOption(power.ScreenOffBattery, "Turn the screen off after (battery)"),
			timerOption(power.ScreenOffPlugged, "Turn the screen off after (mains)"),
			profileOption(power.ProfileBattery, "Performance profile (battery)"),
			profileOption(power.ProfilePlugged, "Performance profile (mains)"),
			{kind: toggle, file: "session", key: "battery_warning", label: "Warn when the battery is low", value: "true"},
		}},
		{name: "AI agents", fresh: mcpOptions},
		{name: "Login", options: []option{
			{kind: heading, label: "Start at login"},
			{kind: list, file: "session", key: "autostart", add: []adder{{"Add a program", addStartProgram}, {"Add a command", addStartCommand}}},
			{kind: toggle, file: "session", key: "xdg_autostart", label: "Programs that ask for it", help: "From ~/.config/autostart and /etc/xdg/autostart", value: "true"},
			{kind: heading, label: "Parts of the desktop"},
			{kind: pick, file: "session", key: "wm", label: "Window manager", help: "Changes at the next login", value: "auto",
				choices: withOurs(installed("openbox", "xfwm4", "icewm", "marco", "kwin_x11", "metacity", "jwm", "fluxbox", "i3"))},
			{kind: pick, file: "session", key: "compositor", label: "Compositor", help: "Draws transparency", value: "auto",
				choices: append(installed("picom", "xcompmgr"), "none|None")},
			{kind: toggle, file: "session", key: "auth", label: "Ask for the administrator password", help: "When a program needs it", value: "true"},
			{kind: toggle, file: "session", key: "key", label: "Passkeys with the fingerprint reader", help: "For websites. Run once before: sudo aura-key setup", value: "false"},
		}},
	}
}

// Each tells what the page of a file takes for granted, so that the tests of the programs can compare.
func Each(file string, check func(key, value string, low, high int)) {
	for _, p := range pages(&trial{}) {
		options := p.options
		if p.listed {
			options = p.fresh()
		}
		for _, o := range options {
			if o.file == file && o.value != "" {
				check(o.key, o.value, o.low, o.high)
			}
		}
	}
}

// greeter offers the login screen, if LightDM can show it.
func greeter() []string {
	if _, err := exec.LookPath("dm-tool"); err != nil {
		return nil
	}
	return []string{"greeter|Login screen"}
}

func withOurs(list []string) []string { return slices.Insert(list, 1, "aura-wm|Aura") }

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
			// Themes for the pointer have no list of folders.
			if b, _ := os.ReadFile(f); strings.Contains(string(b), "\nDirectories=") {
				list = append(list, filepath.Base(filepath.Dir(f)))
			}
		}
	}
	slices.Sort(list)
	list = slices.Compact(append(list, "hicolor"))
	list = slices.DeleteFunc(list, func(s string) bool { return s == "hicolor" })
	return append([]string{"hicolor|Of the programs"}, list...)
}

func gtkThemes() []string {
	return append([]string{"|Default"}, themesWith("gtk-3.0", "gtk*.css")...)
}

// frameThemes are the looks of the frames that Openbox can draw.
func frameThemes() []string {
	return append([]string{"auto|Automatic", "aura|Aura"}, themesWith("openbox-3", "themerc")...)
}

// themesWith lists the installed themes that have such a file.
func themesWith(folder, file string) []string {
	var list []string
	for _, d := range []string{filepath.Join(conf.Home(), ".themes"), filepath.Join(conf.Home(), ".local/share/themes"), "/usr/share/themes"} {
		found, _ := filepath.Glob(filepath.Join(d, "*", folder, file))
		for _, f := range found {
			list = append(list, filepath.Base(filepath.Dir(filepath.Dir(f))))
		}
	}
	slices.Sort(list)
	return slices.Compact(list)
}

// plainText is a short line without control characters.
func plainText(s string) error {
	if len(s) > 200 || strings.ContainsFunc(s, unicode.IsControl) {
		return errors.New("this is not a name")
	}
	return nil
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

// wallpaper takes a file, nothing, or the sky.
func wallpaper(s string) error {
	if sky.Is(s) {
		return nil
	}
	return fileOrNothing(s)
}

func wallpaperName(s string) string {
	if l := sky.Label(s); l != "" {
		return l
	}
	return fileName(s)
}

func fileName(s string) string {
	if s == "" {
		return "None"
	}
	return filepath.Base(s)
}

func panelItem(s string) error {
	if !widget.Exists(s, widget.PlaceBar) {
		return errors.New("no such widget")
	}
	return nil
}

// panelZoneLines reads one zone of the panel, also before it has run for the first time,
// and turns an old panel into the three zones while reading.
func panelZoneLines(zone string) func() []string {
	return func() []string {
		p := conf.Path("panel")
		if _, err := os.Stat(p); err != nil {
			return dock.PanelDefaults(zone)
		}
		f, err := conf.Open(p)
		if err != nil {
			return nil
		}
		dock.MigratePanel(f)
		return slices.DeleteFunc(f.All(zone), func(s string) bool { return s == "" })
	}
}

func panelStore(zone string) func([]string) error {
	return func(vals []string) error {
		return save("panel", func(f *conf.File) { f.Set(zone, vals...) }, false)
	}
}

func dockItem(s string) error {
	if !widget.Exists(s, widget.PlaceBar) && apps.Find(s) == nil {
		return errors.New("no such program or widget")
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
	return cmp.Or(f.Get(o.key, o.value), o.value)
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
	return save(o.file, func(f *conf.File) { f.Set(o.key, vals...) }, o.key == "wm" || o.key == "autostart")
}

// save changes a file and makes the programs that use it read it again. quiet is for what matters only at the next login.
func save(file string, change func(*conf.File), quiet bool) error {
	f, err := conf.Open(conf.Path(file))
	if err != nil {
		return err
	}
	if file == "panel" {
		dock.MigratePanel(f)
	}
	change(f)
	if err := f.Save(); err != nil || quiet {
		return err
	}
	switch file {
	case "session", "theme", "mcp": // the session starts the server for agents
		if file == "theme" {
			conf.Reload(conf.ThemeUsers()...)
		}
		return reloadSession()
	case "panel":
		conf.Reload("aura-dock")
	case "listen":
		conf.Reload("aura-listen")
	default:
		conf.Reload("aura-" + file)
	}
	return nil
}

// reloadSession asks the session to apply its config and the theme.
func reloadSession() error {
	const wait = 5 * time.Second
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	out, err := exec.CommandContext(ctx, "aura-session", "reload").CombinedOutput()
	if err != nil && !strings.Contains(string(out), "not running") {
		return errors.New(cmp.Or(strings.TrimSpace(string(out)), err.Error()))
	}
	return nil
}

// current is the place of the value among the choices. A value of the user's own becomes one of them.
func (o *option) current() int {
	v := o.get()
	i := slices.IndexFunc(o.choices, func(c string) bool { id, _, _ := strings.Cut(c, "|"); return id == v })
	if i < 0 {
		o.choices = append(o.choices, v)
		i = len(o.choices) - 1
	}
	return i
}

func choiceName(c string) (id, name string) {
	id, name, ok := strings.Cut(c, "|")
	if !ok {
		name = id
	}
	return id, name
}

// text is the value as the user sees it.
func (o *option) text() string {
	v := o.get()
	switch {
	case o.kind == pick:
		_, name := choiceName(o.choices[o.current()])
		return name
	case o.kind == hotkey:
		return keyboard.KeysText(v)
	case o.name != nil:
		return o.name(v)
	}
	return v
}

// changed reports whether there is a default to go back to.
func (o *option) changed() bool {
	switch o.kind {
	case toggle, number, pick, colour, hotkey, chooser:
		return o.write == nil && !strings.EqualFold(o.get(), o.value)
	}
	return false
}

// --- the numbers of a slider ---

func (o *option) ends() (from, to int) {
	if n := len(o.stops); n > 0 {
		return 0, n - 1
	}
	if o.to > o.from {
		return o.from, o.to
	}
	return o.low, o.high
}

// share is where a number is on the slider, from 0 to 1.
func (o *option) share(n int) float64 {
	from, to := o.ends()
	if len(o.stops) > 0 {
		n = o.nearest(n)
	}
	return max(0, min(1, float64(n-from)/float64(to-from)))
}

// nearest is the index of the stop that is closest to n.
func (o *option) nearest(n int) (best int) {
	for i, s := range o.stops {
		if abs(s-n) < abs(o.stops[best]-n) {
			best = i
		}
	}
	return best
}

func abs(n int) int { return max(n, -n) }

// at is the number for a place on the slider.
func (o *option) at(share float64) int {
	from, to := o.ends()
	n := int(max(0, min(1, share))*float64(to-from) + .5)
	if len(o.stops) > 0 {
		return o.stops[n]
	}
	return min(to, from+(n+o.step/2)/o.step*o.step)
}

// after is the next number up or down.
func (o *option) after(n, by int) int {
	if len(o.stops) == 0 {
		return max(o.low, min(o.high, n+by*o.step))
	}
	i := o.nearest(n)
	if s := o.stops[i]; by > 0 && s <= n || by < 0 && s >= n {
		i += by
	}
	return o.stops[max(0, min(len(o.stops)-1, i))]
}

func (o *option) number(n int) string {
	if o.show != nil {
		return o.show(n)
	}
	return strconv.Itoa(n)
}
