package settings

import (
	"math"
	"os/exec"
	"slices"
	"strconv"
	"strings"

	"github.com/unra73d/x11-aura-go/internal/conf"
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
	now := splitList(all.get())
	for i, c := range now {
		if i == 3 {
			break
		}
		list = append(list, option{kind: colour, id: "theme.aura_color_" + strconv.Itoa(i+1), basic: true, label: []string{"First colour", "Second colour", "Third colour"}[i],
			read: func() string { return c },
			write: func(v string) error {
				l := splitList(all.get())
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
			l := splitList(all.get())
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

// xkbNames reads a section of the list of keyboard layouts and options.
func xkbNames(section string) (list []choice) {
	for _, f := range []string{"/usr/share/X11/xkb/rules/evdev.lst", "/usr/share/X11/xkb/rules/base.lst"} {
		if list = parseXkb(readFile(f), section); len(list) > 0 {
			return list
		}
	}
	return nil
}

func parseXkb(data, section string) (list []choice) {
	in := false
	for _, l := range strings.Split(data, "\n") {
		if name, ok := strings.CutPrefix(l, "! "); ok {
			in = strings.TrimSpace(name) == section
			continue
		}
		if id, name, ok := strings.Cut(strings.TrimSpace(l), " "); in && ok {
			list = append(list, choice{id: id, label: strings.TrimSpace(name)})
		}
	}
	return list
}

// systemKeyboard asks the X server what is used now.
func systemKeyboard() (layouts, options string) {
	out, _ := exec.Command("setxkbmap", "-query").Output()
	for _, l := range strings.Split(string(out), "\n") {
		k, v, _ := strings.Cut(l, ":")
		switch k {
		case "layout":
			layouts = strings.TrimSpace(v)
		case "options":
			options = strings.TrimSpace(v)
		}
	}
	return layouts, options
}

func splitList(s string) []string {
	return strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' })
}

// keyboardNow is what the config says, or else what the system uses.
func keyboardNow() (layouts, options []string) {
	f, err := conf.Open(conf.Path("session"))
	if err == nil {
		layouts, options = splitList(f.Get("keyboard", "")), splitList(f.Get("keyboard_options", ""))
	}
	if len(layouts) == 0 {
		l, o := systemKeyboard()
		layouts, options = splitList(l), splitList(o)
	}
	return layouts, options
}

// setKeyboard writes both: the options count only together with the layouts.
func setKeyboard(layouts, options []string) error {
	return save("session", func(f *conf.File) {
		f.Set("keyboard", strings.Join(layouts, ","))
		f.Set("keyboard_options", strings.Join(options, ","))
	}, false)
}

const noSwitch = "none"

func keyboardOptions() []option {
	names := xkbNames("layout")
	layouts, options := keyboardNow()
	keys := []string{noSwitch + "|Only the icon in the dock"}
	common := []string{"grp:win_space_toggle", "grp:alt_shift_toggle", "grp:ctrl_shift_toggle", "grp:caps_toggle", "grp:shifts_toggle", "grp:toggle", "grp:rctrl_toggle"}
	all := xkbNames("option")
	for _, id := range common {
		for _, c := range all {
			if c.id == id {
				keys = append(keys, id+"|"+strings.Replace(c.label, "Win+", "Super+", 1))
			}
		}
	}
	for _, c := range all {
		if strings.HasPrefix(c.id, "grp:") && !slices.Contains(common, c.id) {
			keys = append(keys, c.id+"|"+c.label)
		}
	}
	isSwitch := func(o string) bool { return strings.HasPrefix(o, "grp:") }
	return []option{
		{kind: heading, label: "Layouts", help: "The first one is used after login. Drag to change the order"},
		{kind: list, id: "keyboard.layouts", key: "layout", lines: func() []string { l, _ := keyboardNow(); return l },
			store: func(l []string) error {
				if len(l) == 0 {
					return errText("one layout has to stay")
				}
				return setKeyboard(l, options)
			},
			name: func(id string) string {
				for _, c := range names {
					if c.id == id {
						return c.label
					}
				}
				return id
			},
			add: []adder{{"Add a layout", func(w *window, o *option) {
				have := o.all()
				var l []choice
				for _, c := range names {
					if !slices.Contains(have, c.id) {
						c.hint = c.id
						l = append(l, c)
					}
				}
				if len(have) >= 4 {
					w.fail("The X server has room for four layouts")
					return
				}
				w.popup = newMenu("Add a layout", l, func(w *window, c choice) { w.save(o, append(have, c.id)...) })
			}}}},
		{kind: toggle, file: "session", key: "layout_note", basic: true, label: "Show the layout when it changes", help: "For a second, in a notification", value: "true"},
		{kind: pick, id: "keyboard.switch", label: "Keys that switch the layout", choices: keys,
			read: func() string {
				if i := slices.IndexFunc(options, isSwitch); i >= 0 {
					return options[i]
				}
				return noSwitch
			},
			write: func(v string) error {
				o := slices.DeleteFunc(slices.Clone(options), isSwitch)
				if v != noSwitch {
					o = append(o, v)
				}
				return setKeyboard(layouts, o)
			}},
	}
}
