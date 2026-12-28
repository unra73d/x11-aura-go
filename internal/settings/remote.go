package settings

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/unra73d/x11-aura-go/internal/ui"
)

// Setting is one option of the settings window, for a program that changes it without the window.
type Setting struct {
	ID      string   `json:"id"`
	Label   string   `json:"label,omitempty"`
	Type    string   `json:"type"`
	Help    string   `json:"help,omitempty"`
	Value   any      `json:"value,omitempty"` // left out if this access may not see it
	Choices []string `json:"choices,omitempty"`
	Range   []int    `json:"range,omitempty"`
	Full    bool     `json:"needs_full_access,omitempty"`
}

var typeNames = map[kind]string{toggle: "bool", number: "number", pick: "choice", chooser: "text", colour: "color",
	hotkey: "hotkey", list: "list"}

// mcpFile says what access a program has. No program may see or change it here.
const mcpFile = "mcp"

type found struct {
	id, label string
	o         *option
}

// remoteOptions are all that have a value, so a new option of the window is here by itself. It needs full
// access until it says basic. The monitors are left out: they need somebody to confirm them.
func remoteOptions() (all []found) {
	for _, p := range pages(&trial{}) {
		if p.name == "Screens" {
			continue
		}
		options := p.options
		if p.fresh != nil {
			options = p.fresh()
		}
		for i := range options {
			o := &options[i]
			id := o.id
			if id == "" && o.file != "" && o.key != "" {
				id = o.file + "." + o.key
			}
			if _, ok := typeNames[o.kind]; !ok || id == "" || o.file == mcpFile {
				continue
			}
			label := p.name
			if o.label != "" {
				label += " / " + o.label
			}
			all = append(all, found{id, label, o})
		}
	}
	return all
}

// Remote lists the settings. Without full access the values of those that need it are not told: commands of
// hotkeys and of the autostart can hold secrets.
func Remote(full bool) (out []Setting) {
	for _, f := range remoteOptions() {
		o := f.o
		s := Setting{ID: f.id, Label: f.label, Type: typeNames[o.kind], Help: o.help, Full: !o.basic}
		switch {
		case o.kind == pick:
			for _, c := range o.choices {
				id, _ := choiceName(c)
				s.Choices = append(s.Choices, id)
			}
		case o.kind == number:
			s.Range = []int{o.low, o.high}
		}
		if full || o.basic {
			if o.kind == list {
				s.Value = o.all()
			} else {
				s.Value = o.get()
			}
		}
		out = append(out, s)
	}
	if full {
		keys := sessionKeys()
		for _, k := range slices.Sorted(maps.Keys(keys)) {
			out = append(out, Setting{ID: "hotkey/" + k, Type: "command of a hotkey", Value: keys[k], Full: true})
		}
	}
	return out
}

var errFull = errors.New("this needs full access, which only the user can give")

// SetRemote changes one setting, with the same checks as the window. A list takes all of its lines.
func SetRemote(id string, values []string, full bool) error {
	for _, v := range values {
		if strings.ContainsAny(v, "\n\r\x00") {
			return errors.New("a value is one line")
		}
	}
	if keys, ok := strings.CutPrefix(id, "hotkey/"); ok {
		if !full {
			return errFull
		}
		return setHotkey(keys, values)
	}
	all := remoteOptions()
	i := slices.IndexFunc(all, func(f found) bool { return f.id == id })
	if i < 0 {
		return fmt.Errorf("there is no setting %q", id)
	}
	o := all[i].o
	if !o.basic && !full {
		return errFull
	}
	if o.kind != list && len(values) != 1 {
		return errors.New("give one value")
	}
	var now []string
	if o.kind == list {
		now = o.all()
	}
	for _, v := range values {
		if slices.Contains(now, v) {
			continue // what is there may stay, also if it is not installed any more
		}
		if err := o.allows(v); err != nil {
			return fmt.Errorf("%s: %q: %w", id, v, err)
		}
	}
	if o.key == "layout" && o.kind == list && (len(values) == 0 || len(values) > 4) {
		return errors.New("there can be one to four layouts")
	}
	return o.set(values...)
}

// setHotkey gives a command to a combination of keys, or takes it away with no command.
func setHotkey(keys string, values []string) error {
	if len(values) != 1 {
		return errors.New("give one command, or an empty one to remove the hotkey")
	}
	if strings.ContainsAny(keys, "=\n\r") {
		return errors.New("such a key cannot be written to the file")
	}
	mods, sym, err := ui.ParseHotkey(keys)
	if err != nil {
		return err
	}
	for _, f := range remoteOptions() {
		if f.o.kind != hotkey {
			continue
		}
		if m, s, err := ui.ParseHotkey(f.o.get()); err == nil && m == mods && s == sym {
			return fmt.Errorf("these keys belong to the setting %s", f.id)
		}
	}
	return setKeys(func(set func(string, string)) { set(keys, cmp.Or(values[0], "none")) })
}

// allows is valid, and also holds a value to what the window would offer.
func (o *option) allows(v string) error {
	switch o.kind {
	case toggle:
		if v != "true" && v != "false" {
			return errors.New("true or false")
		}
	case pick:
		if !slices.ContainsFunc(o.choices, func(c string) bool { id, _ := choiceName(c); return id == v }) {
			return errors.New("not one of the choices")
		}
	case list:
		if o.key == "layout" && !slices.ContainsFunc(xkbNames("layout"), func(c choice) bool { return c.id == v }) {
			return errors.New("no such layout")
		}
	}
	return o.valid(v)
}
