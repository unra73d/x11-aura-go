package settings

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/keyboard"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// actions are the commands that have a name of their own.
var actions = []choice{
	{id: "aura-shot", label: "Take a screenshot", icon: "aura-shot"},
	{id: "aura-shot -window", label: "Screenshot of the window", icon: "aura-shot"},
	{id: "aura-shot -screen", label: "Screenshot of the whole screen", icon: "aura-shot"},
	{id: "aura-session lock", label: "Lock the screen", icon: "system-lock-screen"},
	{id: "aura-session switch-user", label: "Switch user", icon: "system-users"},
	{id: "aura-session suspend", label: "Sleep", icon: "system-suspend"},
	{id: "aura-session logout", label: "Log out", icon: "system-log-out"},
	{id: "aura-files", label: "Files", icon: "aura-files"},
	{id: "aura-settings", label: "Settings", icon: "aura-settings"},
	{id: "x-terminal-emulator", label: "Terminal", icon: "utilities-terminal"},
}

// sessionKeys are the hotkeys of the session: the usual ones, and those of the file.
func sessionKeys() map[string]string {
	keys := maps.Clone(conf.SessionKeys)
	if f, err := conf.Open(conf.Path("session")); err == nil {
		for _, k := range f.Keys("key.") {
			keys[strings.ToLower(strings.TrimPrefix(k, "key."))] = f.Get(k, "")
		}
	}
	maps.DeleteFunc(keys, func(_, cmd string) bool { return cmd == "none" || cmd == "" })
	return keys
}

func setKeys(change func(set func(keys, cmd string))) error {
	return save("session", func(f *conf.File) {
		change(func(keys, cmd string) {
			for _, k := range f.Keys("key.") {
				if strings.EqualFold(k, "key."+keys) {
					keys = strings.TrimPrefix(k, "key.") // as it is written there
				}
			}
			f.Set("key."+keys, cmd)
		})
	}, false)
}

func hotkeyList() option {
	o := option{kind: list, key: "hotkeys", add: []adder{{"Add a hotkey", addHotkey}}}
	o.lines = func() []string {
		keys := sessionKeys()
		list := slices.Collect(maps.Keys(keys))
		slices.SortFunc(list, func(a, b string) int {
			return cmp.Or(strings.Compare(commandName(keys[a]), commandName(keys[b])), strings.Compare(a, b))
		})
		return list
	}
	o.store = func(left []string) error { // only for removing
		return setKeys(func(set func(string, string)) {
			for k := range sessionKeys() {
				if !slices.Contains(left, k) {
					set(k, "none") // without a line the usual one would come back
				}
			}
		})
	}
	return o
}

// commandName finds a name for a command: of an action, or of a program.
func commandName(cmd string) string {
	name, _ := describe(cmd)
	return name
}

var described = map[string][2]string{}

func describe(cmd string) (name, icon string) {
	if d, ok := described[cmd]; ok {
		return d[0], d[1]
	}
	name, icon = cmd, "utilities-terminal"
	for _, a := range actions {
		if a.id == cmd {
			name, icon = a.label, a.icon
		}
	}
	if name == cmd {
		for _, a := range apps.All() {
			if appCommand(a) == cmd {
				name, icon = a.Local, a.Icon
				break
			}
		}
	}
	described[cmd] = [2]string{name, icon}
	return name, icon
}

// appCommand is the command line that starts a program.
func appCommand(a *apps.App) string {
	var words []string
	args := a.Exec
	if a.Terminal {
		args = append([]string{"x-terminal-emulator", "-e"}, args...)
	}
	for _, w := range args {
		if w == "" || strings.ContainsAny(w, " \t\"'\\$`&|;<>()*?[]#~!{}") {
			w = "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
		}
		words = append(words, w)
	}
	return strings.Join(words, " ")
}

func addHotkey(w *window, _ *option) {
	list := slices.Clone(actions)
	list = append(list, commandChoice)
	list = append(list, programChoices(appCommand, nil)...)
	next := func(w *window, cmd string) {
		w.record(commandName(cmd), "", func(w *window, keys string) { w.setKey("", keys, cmd) })
	}
	w.popup = newMenu("What should the keys do?", list, func(w *window, c choice) {
		if c.id == commandChoice.id {
			w.popup = newPrompt("Command", "", "Next", next)
			return
		}
		next(w, c.id)
	})
}

// layoutKey tells which keyboard layout hotkey uses keys, or "".
func layoutKey(keys string) string {
	s := conf.Logged(keyboard.Load())
	if s.MainCount() == 0 {
		return ""
	}
	if keyboard.SameKeys(s.Hotkey(), keys) {
		return "the main hotkey"
	}
	for _, k := range keyboard.SwitchKeys(s.Switch()) {
		if keyboard.SameKeys(k, keys) {
			return "the full-cycle hotkey"
		}
	}
	return ""
}

// usedBy tells what a hotkey does already, or "".
func usedBy(keys string) string {
	if cmd := sessionKeys()[keys]; cmd != "" {
		return commandName(cmd)
	}
	for _, p := range []struct{ file, usual, name string }{{"run", "alt+space", "Search for programs"},
		{"switch", "alt+tab", "Switch between windows"}, {"ring", "super+a", "Programs and windows in a circle"}, {"clip", "super+v", "Clipboard history"}} {
		f, err := conf.Open(conf.Path(p.file))
		if err == nil && strings.EqualFold(f.Get("key", p.usual), keys) {
			return p.name
		}
	}
	if by := layoutKey(keys); by != "" {
		return by
	}
	return ""
}

// setKey gives a command new keys. was is the old hotkey, or "".
func (w *window) setKey(was, keys, cmd string) {
	if keys == was {
		return
	}
	if by := usedBy(keys); by != "" && keys != "none" {
		w.fail(keyboard.KeysText(keys) + " is already used: " + by)
		return
	}
	w.report(setKeys(func(set func(string, string)) {
		if was != "" {
			set(was, "none")
		}
		if keys != "none" {
			set(keys, cmd)
		}
	}))
}

// recorder waits for a hotkey. It holds the keyboard, so keys that are in use come here too.
type recorder struct {
	title string
	was   string // the keys it has now
	done  func(*window, string)
	bad   string
}

func (r *recorder) start(w *window) {
	xproto.GrabKeyboard(w.x.Conn, false, w.win, 0, xproto.GrabModeAsync, xproto.GrabModeAsync).Reply()
}

func (r *recorder) close(w *window) {
	xproto.UngrabKeyboard(w.x.Conn, 0)
	w.x.Sync()
}

func (r *recorder) key(w *window, k ui.Key, e xproto.KeyPressEvent) {
	const mods = xproto.ModMaskShift | xproto.ModMaskControl | xproto.ModMask1 | xproto.ModMask4
	sym := w.x.PlainSym(e.Detail)
	if sym == 0 || ui.IsModifier(sym) {
		return // Shift and the like: the key itself comes next
	}
	if sym == ui.KeyEscape && e.State&mods == 0 {
		w.closePopup()
		return
	}
	name := ui.HotkeyName(e.State&mods, sym)
	if name == "" {
		r.bad = "This key cannot be used"
		return
	}
	if _, _, err := ui.ParseHotkey(name); err != nil {
		r.bad = "Hold Super, Ctrl or Alt too"
		return
	}
	if by := usedBy(name); by != "" && !keyboard.SameKeys(name, r.was) {
		r.bad = keyboard.KeysText(name) + " is already used: " + by
		return
	}
	w.closePopup()
	r.done(w, name)
}
