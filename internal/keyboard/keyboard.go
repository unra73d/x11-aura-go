// Package keyboard owns the XKB layout entries, their names and variants, the XKB rule lists and
// the keyboard settings of the session file.
package keyboard

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
)

// ruleFiles are the XKB rule lists, in the order they are tried.
var ruleFiles = []string{"/usr/share/X11/xkb/rules/evdev.lst", "/usr/share/X11/xkb/rules/base.lst"}

// layoutNames are the languages as their speakers write them. Others show the code of the layout.
var layoutNames = map[string]string{
	"us": "English", "gb": "English (UK)", "ua": "Українська", "pl": "Polski", "de": "Deutsch", "fr": "Français",
	"es": "Español", "it": "Italiano", "pt": "Português", "br": "Português (Brasil)", "cz": "Čeština", "sk": "Slovenčina",
	"nl": "Nederlands", "se": "Svenska", "no": "Norsk", "dk": "Dansk", "fi": "Suomi", "ee": "Eesti", "lv": "Latviešu",
	"lt": "Lietuvių", "ro": "Română", "hu": "Magyar", "bg": "Български", "gr": "Ελληνικά", "tr": "Türkçe", "ge": "ქართული",
	"il": "עברית", "rs": "Српски", "hr": "Hrvatski", "si": "Slovenščina",
}

// commonSwitches are the group switches the settings offers first.
var commonSwitches = []string{"grp:win_space_toggle", "grp:alt_shift_toggle", "grp:ctrl_shift_toggle",
	"grp:caps_toggle", "grp:shifts_toggle", "grp:toggle", "grp:rctrl_toggle"}

// Choice is one line of an XKB rule list: an id and the label the system gives it.
type Choice struct {
	ID, Label string
}

// Entry is a layout as XKB writes it: a language code and optionally a variant in brackets.
type Entry struct {
	Language, Variant string
}

// String writes the entry as XKB takes it.
func (e Entry) String() string {
	if e.Variant == "" {
		return e.Language
	}
	return e.Language + "(" + e.Variant + ")"
}

// Entries combines a comma-separated layout list and its matching variant list, position by
// position, as XKB entries. Empty and malformed entries are left out.
func Entries(layouts, variants string) []string {
	vs := strings.Split(variants, ",")
	var list []string
	for i, l := range strings.Split(layouts, ",") {
		e, ok := ParseEntry(strings.TrimSpace(l))
		if !ok {
			continue
		}
		if i < len(vs) {
			e = withVariant(e, strings.TrimSpace(vs[i]))
		}
		list = append(list, e.String())
	}
	return list
}

// withVariant gives entry e the variant of its layout, when it is a valid one.
func withVariant(e Entry, variant string) Entry {
	if with, ok := ParseEntry(e.Language + "(" + variant + ")"); ok {
		return with
	}
	return e
}

// ParseEntry reads an entry such as cz or cz(qwerty).
func ParseEntry(text string) (Entry, bool) {
	text = strings.TrimSpace(text)
	if text == "" || strings.ContainsAny(text, " \t\r\n,") {
		return Entry{}, false
	}
	lang, variant, has := strings.Cut(text, "(")
	if lang == "" || strings.ContainsAny(lang, "()") {
		return Entry{}, false
	}
	if !has {
		return Entry{Language: lang}, true
	}
	if !strings.HasSuffix(variant, ")") {
		return Entry{}, false
	}
	variant = strings.TrimSuffix(variant, ")")
	if variant == "" || strings.ContainsAny(variant, "()") {
		return Entry{}, false
	}
	return Entry{Language: lang, Variant: variant}, true
}

// Language is the language code of a layout entry.
func Language(entry string) string {
	if e, ok := ParseEntry(entry); ok {
		return e.Language
	}
	return strings.TrimSpace(entry)
}

type ruleList struct {
	layouts  []Choice
	labels   map[string]string
	variants map[string][]Choice
	options  []Choice
}

var rules = sync.OnceValue(loadRules)

func loadRules() ruleList {
	var r ruleList
	for _, path := range ruleFiles {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		p := parseRules(string(data))
		if len(r.layouts) == 0 {
			r.layouts, r.labels = p.layouts, p.labels
		}
		if len(r.variants) == 0 {
			r.variants = p.variants
		}
		if len(r.options) == 0 {
			r.options = p.options
		}
		if len(r.layouts) > 0 && len(r.variants) > 0 && len(r.options) > 0 {
			break
		}
	}
	return r
}

func parseRules(data string) ruleList {
	r := ruleList{labels: map[string]string{}, variants: map[string][]Choice{}}
	section := ""
	for _, line := range strings.Split(data, "\n") {
		line = strings.TrimSpace(line)
		if name, ok := strings.CutPrefix(line, "! "); ok {
			section = strings.TrimSpace(name)
			continue
		}
		if section == "" || line == "" {
			continue
		}
		id, label, ok := strings.Cut(line, " ")
		if !ok {
			continue
		}
		label = strings.TrimSpace(label)
		switch section {
		case "layout":
			r.layouts = append(r.layouts, Choice{id, label})
			r.labels[id] = label
		case "variant":
			if lang, rest, ok := strings.Cut(label, ": "); ok {
				r.variants[lang] = append(r.variants[lang], Choice{id, rest})
			}
		case "option":
			r.options = append(r.options, Choice{id, label})
		}
	}
	return r
}

// Layouts lists the languages of the XKB layout list.
func Layouts() []Choice { return slices.Clone(rules().layouts) }

// Options lists the XKB options of the rule list.
func Options() []Choice { return slices.Clone(rules().options) }

// Variants lists the XKB variants of one language.
func Variants(language string) []Choice { return slices.Clone(rules().variants[language]) }

// ValidEntry checks that an entry is a layout of the XKB list, with a variant of that language.
func ValidEntry(entry string) error {
	e, ok := ParseEntry(entry)
	if !ok {
		return fmt.Errorf("no such layout %q", entry)
	}
	if _, ok := rules().labels[e.Language]; !ok {
		return fmt.Errorf("no such layout %q", entry)
	}
	if e.Variant != "" && !slices.ContainsFunc(rules().variants[e.Language], func(c Choice) bool { return c.ID == e.Variant }) {
		return fmt.Errorf("no such variant in layout %q", entry)
	}
	return nil
}

// Label is the language label from the XKB layout list, such as Czech, for the settings list.
func Label(entry string) string {
	lang := Language(entry)
	if label := rules().labels[lang]; label != "" {
		return label
	}
	return lang
}

// Name is the language as its speakers write it, such as Čeština, for notifications.
func Name(entry string) string {
	lang := Language(entry)
	if name := layoutNames[lang]; name != "" {
		return name
	}
	return strings.ToUpper(lang)
}

// Short is the short name of a layout language, such as CZ, for the widget, dock and dialogs.
func Short(entry string) string {
	lang := Language(entry)
	if lang == "" {
		return "?"
	}
	if code := strings.ToUpper(lang); code != "US" && code != "GB" {
		return code
	}
	return "EN"
}

// ShortAt is Short for the layout at group, or "?" when there is none.
func ShortAt(layouts []string, group int) string {
	if group < 0 || group >= len(layouts) {
		return "?"
	}
	return Short(layouts[group])
}

// Switches lists the XKB group switches the settings offers: the common ones first, with Win written as Super.
func Switches() (list []Choice) {
	all := rules().options
	for _, id := range commonSwitches {
		for _, c := range all {
			if c.ID == id {
				list = append(list, Choice{ID: c.ID, Label: strings.Replace(c.Label, "Win+", "Super+", 1)})
			}
		}
	}
	for _, c := range all {
		if strings.HasPrefix(c.ID, "grp:") && !slices.Contains(commonSwitches, c.ID) {
			list = append(list, c)
		}
	}
	return list
}
