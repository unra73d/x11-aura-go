package settings

import (
	"context"
	"log"
	"math"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/keyboard"
)

// glowArgs are the options of aura-glow. What is not known here stays as it is.
type glowArgs struct {
	mode     string // play, mic or split
	edge     string
	strength float64
	depth    int
	rest     []string
}

func parseGlow(line string) glowArgs {
	g := glowArgs{mode: "play", edge: "bottom", strength: 0.5, depth: 60}
	f := strings.Fields(line)
	for i := 0; i < len(f); i++ {
		name, val, has := strings.Cut(strings.TrimLeft(f[i], "-"), "=")
		next := func() string {
			if !has && i+1 < len(f) {
				i++
				val = f[i]
			}
			return val
		}
		switch name {
		case "split", "mic":
			if val != "false" {
				g.mode = name
			}
		case "edge":
			g.edge = next()
		case "strength":
			if v, err := strconv.ParseFloat(next(), 64); err == nil {
				g.strength = v
			}
		case "depth":
			if v, err := strconv.Atoi(next()); err == nil {
				g.depth = v
			}
		default:
			g.rest = append(g.rest, f[i])
		}
	}
	return g
}

func (g glowArgs) String() string {
	var f []string
	switch g.mode {
	case "split":
		f = append(f, "-split")
	case "mic":
		f = append(f, "-mic")
	}
	if g.edge != "bottom" && g.mode != "split" {
		f = append(f, "-edge", g.edge)
	}
	if g.strength != 0.5 {
		f = append(f, "-strength", strconv.FormatFloat(g.strength, 'f', -1, 64))
	}
	if g.depth != 60 {
		f = append(f, "-depth", strconv.Itoa(g.depth))
	}
	return strings.Join(append(f, g.rest...), " ")
}

func glowOptions() []option {
	line := option{kind: chooser, file: "session", key: "glow_args"}
	g := parseGlow(line.get())
	set := func(change func(*glowArgs, string)) func(string) error {
		return func(v string) error {
			g := parseGlow(line.get())
			change(&g, v)
			return line.set(g.String())
		}
	}
	list := append(auraColours(), []option{
		{kind: heading, label: "At the edge of the screen"},
		{kind: toggle, file: "session", key: "glow", basic: true, label: "Glow with the sound", help: "Needs a compositor and PipeWire", value: "true"},
		{kind: pick, id: "glow.follow", label: "Follow", choices: []string{"play|Music", "mic|Microphone", "split|Both"}, read: func() string { return g.mode },
			write: set(func(g *glowArgs, v string) { g.mode = v })},
	}...)
	if g.mode == "split" {
		list[len(list)-1].help = "Music at the top, the microphone at the bottom"
	} else {
		list = append(list, option{kind: pick, id: "glow.edge", basic: true, label: "Edge", choices: []string{"top|Top", "bottom|Bottom", "both|Both"}, read: func() string { return g.edge },
			write: set(func(g *glowArgs, v string) { g.edge = v })})
	}
	return append(list,
		option{kind: number, id: "glow.brightness", basic: true, label: "Brightness", low: 0, high: 100, step: 5, from: 5, to: 100, show: percent,
			read:  func() string { return strconv.Itoa(int(math.Round(g.strength * 100))) },
			write: set(func(g *glowArgs, v string) { n, _ := strconv.Atoi(v); g.strength = float64(n) / 100 })},
		option{kind: number, id: "glow.height", basic: true, label: "Height", low: 8, high: 300, step: 4, from: 20, to: 300, show: pixels,
			read:  func() string { return strconv.Itoa(g.depth) },
			write: set(func(g *glowArgs, v string) { g.depth, _ = strconv.Atoi(v) })},
		option{kind: heading, label: "Around notifications"},
		option{kind: toggle, file: "notify", key: "aura", basic: true, label: "Light that fades while the time runs out", help: "Critical ones are always red", value: "true"},
		option{kind: button, label: "See how it looks", value: "Show one", open: testNotification})
}

// auraColours are for all lights: the edge, notifications, screenshots and the microphone.
func auraColours() []option {
	look := option{kind: pick, file: "theme", key: "aura_look", basic: true, label: "Colours", help: "Of every light in Aura", value: "rainbow",
		choices: []string{"rainbow|Rainbow", "accent|Accent", "own|Your own"}}
	list := []option{look, {kind: pick, file: "theme", key: "aura_shape", basic: true, label: "Shape", help: "Rays shine from behind the edge", value: "cloud",
		choices: []string{"cloud|Cloud", "rays|Rays"}}}
	if look.get() != "own" {
		return list
	}
	all := option{kind: chooser, file: "theme", key: "aura_colors", value: conf.AuraColors}
	now := keyboard.Split(all.get())
	for i, c := range now {
		if i == 3 {
			break
		}
		list = append(list, option{kind: colour, id: "theme.aura_color_" + strconv.Itoa(i+1), basic: true, label: []string{"First colour", "Second colour", "Third colour"}[i],
			read: func() string { return c },
			write: func(v string) error {
				l := keyboard.Split(all.get())
				if i >= len(l) {
					return nil
				}
				if len(v) > 7 {
					v = v[:7]
				}
				l[i] = v
				return all.set(strings.Join(l, ","))
			}})
	}
	return append(list, option{kind: toggle, id: "theme.aura_third_color", basic: true, label: "A third colour", read: func() string { return strconv.FormatBool(len(now) > 2) },
		write: func(v string) error {
			l := keyboard.Split(all.get())
			if len(l) < 2 {
				l = append(l, "#7a2cff")
			}
			l = l[:2]
			if v == "true" {
				l = append(l, "#ffffff")
			}
			return all.set(strings.Join(l, ","))
		}})
}

// --- the keyboard ---

const systemQueryWait = 2 * time.Second

// systemKeyboard asks the X server what layouts, variants and options are used now.
func systemKeyboard() keyboard.System {
	ctx, cancel := context.WithTimeout(context.Background(), systemQueryWait)
	defer cancel()
	out, err := exec.CommandContext(ctx, "setxkbmap", "-query").Output()
	if err != nil {
		log.Print("keyboard layout: ", err)
	}
	var layouts, variants string
	var sys keyboard.System
	for _, l := range strings.Split(string(out), "\n") {
		k, v, _ := strings.Cut(l, ":")
		switch k {
		case "layout":
			layouts = strings.TrimSpace(v)
		case "variant":
			variants = strings.TrimSpace(v)
		case "options":
			sys.Options = keyboard.Split(strings.TrimSpace(v))
		}
	}
	sys.Main = keyboard.Entries(layouts, variants)
	return sys
}

// keyboardState reads the file and the system setup the settings take into it when it has no layouts.
func keyboardState() (keyboard.Settings, keyboard.System) {
	s := keyboardLoaded()
	if s.HasLayouts() {
		return s, keyboard.System{}
	}
	sys := systemKeyboard()
	return s.WithSystem(sys), sys
}

// keyboardShown is the keyboard settings as the page shows them.
func keyboardShown() keyboard.Settings {
	s, _ := keyboardState()
	return s
}

// keyboardNow is what the config says, or else what the system uses.
func keyboardNow() (main, secondary []string) {
	s := keyboardShown()
	return s.Main(), s.Secondary()
}

func keyboardLoaded() keyboard.Settings {
	return conf.Logged(keyboard.Load())
}

// saveKeyboard adopts the layouts and options the settings show from the system when the file has
// no layouts, saves the keyboard settings through the keyboard package and tells the session.
func saveKeyboard(change func(keyboard.System) error) error {
	_, sys := keyboardState()
	if err := change(sys); err != nil {
		return err
	}
	return reloadSession()
}

func switchChoices() []string {
	keys := []string{keyboard.None + "|Only the icon in the dock"}
	for _, c := range keyboard.Switches() {
		keys = append(keys, c.ID+"|"+c.Label)
	}
	return keys
}

func addLayout(w *window, o *option) {
	main, secondary := keyboardNow()
	if len(main)+len(secondary) >= keyboard.MaxLayouts {
		w.fail("The X server has room for four layouts")
		return
	}
	have := o.all()
	used := map[string]bool{}
	for _, e := range have {
		used[keyboard.Language(e)] = true
	}
	var list []choice
	for _, c := range keyboard.Layouts() {
		if !used[c.ID] {
			list = append(list, choice{id: c.ID, label: c.Label, hint: c.ID})
		}
	}
	w.popup = newMenu("Add a layout", list, func(w *window, c choice) { w.save(o, append(have, c.id)...) })
}

// chooseVariant opens the variants of the language of a layout row and replaces that entry in place.
func chooseVariant(w *window, r row) {
	all := r.all()
	if r.index < 0 || r.index >= len(all) {
		return
	}
	entry := all[r.index]
	lang := keyboard.Language(entry)
	variants := []choice{{id: lang, label: keyboard.Label(lang)}}
	for _, v := range keyboard.Variants(lang) {
		variants = append(variants, choice{id: keyboard.Entry{Language: lang, Variant: v.ID}.String(), label: v.Label})
	}
	w.popup = newMenu(keyboard.Label(entry), variants, func(w *window, c choice) {
		list := slices.Clone(all)
		list[r.index] = c.id
		w.save(r.option, list...)
	}).under(w.control, entry)
}

func keyboardOptions() []option {
	keys := switchChoices()
	shown := sync.OnceValue(keyboardShown)
	return []option{
		{kind: heading, label: "Main layouts", help: "The first one is used after login. Drag to change the order"},
		{kind: hotkey, id: "keyboard.main", label: "Main hotkey", help: "Switches the main layouts", value: keyboard.DefaultHotkey,
			read: func() string { return shown().Hotkey() },
			write: func(v string) error {
				return saveKeyboard(func(sys keyboard.System) error { return keyboard.SaveHotkey(v, sys) })
			}},
		{kind: list, id: "keyboard.layouts", check: keyboard.ValidEntry, noIcon: true,
			lines: func() []string { return shown().Main() },
			store: func(l []string) error {
				_, secondary := keyboardNow()
				return saveKeyboard(func(sys keyboard.System) error { return keyboard.SaveLayouts(l, secondary, sys) })
			},
			name:     keyboard.Label,
			activate: func(w *window, r row) { chooseVariant(w, r) },
			add:      []adder{{"Add a layout", addLayout}}},
		{kind: heading, label: "Secondary layouts", help: "After the main ones. Drag to change the order"},
		{kind: list, id: "keyboard.secondary", check: keyboard.ValidEntry, noIcon: true,
			lines: func() []string { return shown().Secondary() },
			store: func(l []string) error {
				main, _ := keyboardNow()
				return saveKeyboard(func(sys keyboard.System) error { return keyboard.SaveLayouts(main, l, sys) })
			},
			name:     keyboard.Label,
			activate: func(w *window, r row) { chooseVariant(w, r) },
			add:      []adder{{"Add a layout", addLayout}}},
		{kind: pick, id: "keyboard.switch", label: "Full-cycle hotkey", help: "Switches all layouts, main ones first", choices: keys,
			read: func() string { return shown().Switch() },
			write: func(v string) error {
				return saveKeyboard(func(sys keyboard.System) error { return keyboard.SaveSwitch(v, sys) })
			}},
		{kind: toggle, file: "session", key: "layout_note", basic: true, label: "Show the layout when it changes", help: "For a second, in a notification", value: "true"},
	}
}
