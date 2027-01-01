package keyboard

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// The keys of the keyboard settings in the session file.
const (
	MainKey      = "keyboard"
	SecondaryKey = "keyboard_secondary"
	OptionsKey   = "keyboard_options"
	SwitchKey    = "keyboard_switch"
	HotkeyKey    = "keyboard_key"
)

const (
	MaxLayouts    = 4 // XKB has four groups
	DefaultHotkey = "super+space"
	DefaultSwitch = "grp:ctrl_space_toggle"
	None          = "none"
	sessionFile   = "session"
)

// switchHotkeys are the Aura hotkeys that a group switch option listens for. The other group
// options are one modifier or two modifiers alone, which no Aura hotkey can be.
var switchHotkeys = map[string][]string{
	"grp:alt_space_toggle":  {"alt+space"},
	"grp:win_space_toggle":  {"super+space"},
	"grp:ctrl_space_toggle": {"ctrl+space"},
	"grp:menu_toggle":       {"menu"},
	"grp:menu_switch":       {"menu"},
}

// SwitchKeys returns the Aura hotkeys that an XKB group switch option listens for.
func SwitchKeys(option string) []string { return slices.Clone(switchHotkeys[option]) }

// SameKeys reports whether two hotkeys, such as super+space and win+space, are the same keys.
func SameKeys(a, b string) bool {
	if a == "" || b == "" || a == None || b == None {
		return false
	}
	am, as, err := ui.ParseHotkey(a)
	if err != nil {
		return false
	}
	bm, bs, err := ui.ParseHotkey(b)
	return err == nil && am == bm && as == bs
}

// Collides reports whether an XKB group switch option listens for the main hotkey's keys.
func Collides(option, hotkey string) bool {
	if hotkey == "" || hotkey == None {
		return false
	}
	return slices.ContainsFunc(SwitchKeys(option), func(k string) bool { return SameKeys(k, hotkey) })
}

// KeysText is how a hotkey is written for people: Super + Shift + F1.
func KeysText(v string) string {
	if v == None || v == "" {
		return "None"
	}
	parts := strings.Split(v, "+")
	for i, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, " + ")
}

// Split reads a layout or option list: entries separated by commas or spaces.
func Split(text string) []string {
	return strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ' ' })
}

// Settings are the keyboard settings read from the session file. The zero value has every key absent.
type Settings struct {
	main, secondary, options []string
	hotkey, switchOpt        string // as written, or "" when the file does not name them
}

// System is the keyboard setup of the X server, taken into the file when it has no layouts.
type System struct {
	Main    []string // the layouts the X server has now
	Options []string // the XKB options it has now, as keyboard_options
}

// HasLayouts reports whether the file names any layout.
func (s Settings) HasLayouts() bool { return len(s.Main()) > 0 || len(s.Secondary()) > 0 }

// WithSystem returns the settings with the layouts and options of sys when the file has no layouts.
func (s Settings) WithSystem(sys System) Settings {
	if s.HasLayouts() {
		return s
	}
	s.main = slices.Clone(sys.Main)
	s.options = slices.Clone(sys.Options)
	return s
}

// Set reads one line of the session file into the settings. known is false for a key that is not
// a keyboard setting. A bad entry is left out and returned as an error, so the good ones count.
func (s *Settings) Set(key, value string) (known bool, err error) {
	switch key {
	case MainKey:
		s.main, err = s.entries(value)
		return true, err
	case SecondaryKey:
		s.secondary, err = s.entries(value)
		return true, err
	case OptionsKey:
		s.options = Split(value)
		return true, nil
	case HotkeyKey:
		v, err := hotkeyValue(value)
		if err != nil {
			return true, err
		}
		if v != "" {
			s.hotkey = v
		}
		return true, nil
	case SwitchKey:
		v := strings.TrimSpace(value)
		if v == "" {
			return true, nil
		}
		if v != None {
			if err := validSwitch(v); err != nil {
				return true, err
			}
		}
		s.switchOpt = v
		return true, nil
	}
	return false, nil
}

func hotkeyValue(text string) (string, error) {
	text = strings.ToLower(strings.TrimSpace(text))
	if text == "" || text == None {
		return text, nil
	}
	if _, _, err := ui.ParseHotkey(text); err != nil {
		return "", err
	}
	return text, nil
}

func validSwitch(option string) error {
	if !strings.HasPrefix(option, "grp:") || !slices.ContainsFunc(rules().options, func(c Choice) bool { return c.ID == option }) {
		return fmt.Errorf("no such layout switch %q", option)
	}
	return nil
}

func (s *Settings) entries(text string) (list []string, err error) {
	var bad []error
	for _, e := range Split(text) {
		if err := ValidEntry(e); err != nil {
			bad = append(bad, err)
			continue
		}
		list = append(list, e)
	}
	return list, errors.Join(bad...)
}

// Load reads the keyboard settings from the session file. Bad entries and entries past the fourth
// are left out and returned as errors; the good ones count.
func Load() (Settings, error) {
	var s Settings
	err := conf.Load(conf.Path(sessionFile), func(k, v string) error {
		_, err := s.Set(k, v)
		return err
	})
	return s, errors.Join(err, s.LeftOut())
}

// lists returns the layouts that fit in XKB's four groups, in main then secondary order, and the
// entries past the fourth.
func (s Settings) lists() (main, secondary, left []string) {
	room := MaxLayouts
	main = s.main[:min(len(s.main), room)]
	room -= len(main)
	secondary = s.secondary[:min(len(s.secondary), room)]
	left = append(left, s.main[len(main):]...)
	left = append(left, s.secondary[len(secondary):]...)
	return
}

// Main returns the main layouts, in order, limited to four together with the secondary ones.
func (s Settings) Main() []string {
	main, _, _ := s.lists()
	return slices.Clone(main)
}

// Secondary returns the secondary layouts, in order, limited to four together with the main ones.
func (s Settings) Secondary() []string {
	_, secondary, _ := s.lists()
	return slices.Clone(secondary)
}

// Layouts returns the XKB layout list in group order: main entries first, then secondary entries.
func (s Settings) Layouts() []string {
	main, secondary, _ := s.lists()
	return append(slices.Clone(main), secondary...)
}

// Options returns the XKB options to pass: the other options, every old group switch that does not
// collide with the main hotkey, and the effective switch when it is not already among them.
func (s Settings) Options() []string {
	options := s.otherOptions()
	if s.switchOpt == None {
		return options // none turns the full-cycle switch off
	}
	for _, old := range s.oldSwitches() {
		if !Collides(old, s.Hotkey()) {
			options = append(options, old)
		}
	}
	if sw := s.Switch(); sw != None && sw != "" && !slices.Contains(options, sw) {
		options = append(options, sw)
	}
	return options
}

// Hotkey is the keys that switch the main layouts: keyboard_key, or Super+Space when missing.
func (s Settings) Hotkey() string {
	if s.hotkey != "" {
		return s.hotkey
	}
	return DefaultHotkey
}

// MainCount is how many layouts are in the main list.
func (s Settings) MainCount() int { return len(s.Main()) }

// NextMain returns the group the main hotkey goes to from group: the next main layout, or the
// first main layout from a secondary one.
func (s Settings) NextMain(group int) int {
	main := s.MainCount()
	if main == 0 {
		return group
	}
	if group < 0 || group >= main {
		return 0
	}
	return (group + 1) % main
}

// Switch is the effective XKB group switch: an explicit keyboard_switch, or the first old grp:
// option of keyboard_options that does not collide, or the default when that does not collide with
// the main hotkey.
func (s Settings) Switch() string {
	main := s.Hotkey()
	if s.switchOpt != "" {
		if s.switchOpt == None || Collides(s.switchOpt, main) {
			return None
		}
		return s.switchOpt
	}
	for _, old := range s.oldSwitches() {
		if !Collides(old, main) {
			return old
		}
	}
	if !Collides(DefaultSwitch, main) {
		return DefaultSwitch
	}
	return None
}

// oldSwitches are the old group switches kept in keyboard_options.
func (s Settings) oldSwitches() []string {
	var list []string
	for _, o := range s.options {
		if strings.HasPrefix(o, "grp:") {
			list = append(list, o)
		}
	}
	return list
}

// otherOptions are the options of keyboard_options that are not group switches.
func (s Settings) otherOptions() []string {
	return slices.DeleteFunc(slices.Clone(s.options), func(o string) bool { return strings.HasPrefix(o, "grp:") })
}

// LeftOut reports the entries past the fourth, which XKB cannot take.
func (s Settings) LeftOut() error {
	_, _, left := s.lists()
	var errs []error
	for _, e := range left {
		errs = append(errs, fmt.Errorf("keyboard layout %q left out: the X server has room for four", e))
	}
	return errors.Join(errs...)
}

// Validate checks the main and secondary layouts together: every entry is a layout of the XKB
// list with a variant of that language, there is a main layout, and there are at most four together.
func Validate(main, secondary []string) error {
	var bad []error
	if len(main) == 0 {
		bad = append(bad, errors.New("one main layout has to stay"))
	}
	if len(main)+len(secondary) > MaxLayouts {
		bad = append(bad, fmt.Errorf("the X server has room for %d layouts", MaxLayouts))
	}
	for _, e := range append(slices.Clone(main), secondary...) {
		if err := ValidEntry(e); err != nil {
			bad = append(bad, err)
		}
	}
	return errors.Join(bad...)
}

// SaveLayouts checks the main and secondary layouts together and writes both with the effective
// full-cycle switch and the other options. When the file has no layouts, sys is taken into it
// first. Comments and other lines stay.
func SaveLayouts(main, secondary []string, sys System) error {
	if err := Validate(main, secondary); err != nil {
		return err
	}
	return change(sys, func(s *Settings) error {
		s.main, s.secondary = slices.Clone(main), slices.Clone(secondary)
		return nil
	})
}

// SaveHotkey checks the main hotkey and writes it with the effective full-cycle switch and the
// other options. When the file has no layouts, sys is taken into it first. Comments and other
// lines stay.
func SaveHotkey(hotkey string, sys System) error {
	return change(sys, func(s *Settings) error {
		h, err := hotkeyValue(hotkey)
		if err != nil {
			return err
		}
		if h == "" {
			return errors.New("no hotkey given")
		}
		if s.MainCount() > 0 && Collides(s.Switch(), h) {
			return fmt.Errorf("%s is already used: the full-cycle hotkey", KeysText(h))
		}
		s.hotkey = h
		return nil
	})
}

// SaveSwitch checks the full-cycle switch and writes it with the effective switch and the other
// options. When the file has no layouts, sys is taken into it first. Comments and other lines stay.
func SaveSwitch(option string, sys System) error {
	return change(sys, func(s *Settings) error {
		v := strings.TrimSpace(option)
		if v != None {
			if err := validSwitch(v); err != nil {
				return err
			}
			if s.MainCount() > 0 && Collides(v, s.Hotkey()) {
				return fmt.Errorf("%s is already used: the main hotkey", KeysText(s.Hotkey()))
			}
		}
		s.switchOpt = v
		return nil
	})
}

// change applies a change to the keyboard settings of the file and saves them. A file without
// layouts first takes the layouts and options of the X server.
func change(sys System, apply func(*Settings) error) error {
	s := conf.Logged(Load())
	s = s.WithSystem(sys)
	if err := apply(&s); err != nil {
		return err
	}
	return s.save()
}

// save writes the keyboard settings to the session file: the layouts, the main hotkey if the file
// names it, the effective full-cycle switch and the other XKB options. Comments and other lines stay.
func (s Settings) save() error {
	f, err := conf.Open(conf.Path(sessionFile))
	if err != nil {
		return err
	}
	f.Set(MainKey, strings.Join(s.Main(), ","))
	f.Set(SecondaryKey, strings.Join(s.Secondary(), ","))
	if s.hotkey != "" {
		f.Set(HotkeyKey, s.Hotkey())
	}
	f.Set(SwitchKey, s.Switch())
	f.Set(OptionsKey, strings.Join(s.otherOptions(), ","))
	return f.Save()
}
