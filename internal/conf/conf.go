// Package conf reads and edits the "key = value" files in ~/.config/aura.
package conf

import (
	"cmp"
	"errors"
	"fmt"
	"image/color"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func Home() string { h, _ := os.UserHomeDir(); return h }

func xdg(env, fallback string) string {
	if d := os.Getenv(env); filepath.IsAbs(d) {
		return d
	}
	return filepath.Join(Home(), fallback)
}

// UserDir is where all programs keep their settings.
func UserDir() string { return xdg("XDG_CONFIG_HOME", ".config") }

// DataDir is where all programs keep what they have downloaded.
func DataDir() string { return xdg("XDG_DATA_HOME", ".local/share") }

// DataDirs are the folders with data of programs, the user's own first, as the XDG specification says.
func DataDirs() []string {
	dirs := []string{DataDir()}
	for _, d := range filepath.SplitList(cmp.Or(os.Getenv("XDG_DATA_DIRS"), "/usr/local/share:/usr/share")) {
		if filepath.IsAbs(d) {
			dirs = append(dirs, d)
		}
	}
	return dirs
}

// Dir is ~/.config/aura.
func Dir() string { return filepath.Join(UserDir(), "aura") }

// Path is the config file of one program, such as "dock".
func Path(name string) string { return filepath.Join(Dir(), name) }

// StatePath is a file the programs write for themselves.
func StatePath(name string) string {
	return filepath.Join(xdg("XDG_STATE_HOME", ".local/state"), "aura", name)
}

func Expand(p string) string {
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(Home(), p[2:])
	}
	return p
}

// Tilde is the opposite of Expand, to show a path. A folder such as /home/bob2 is not in /home/bob.
func Tilde(p string) string {
	if h := Home(); h != "" && (p == h || strings.HasPrefix(p, h+"/")) {
		return "~" + p[len(h):]
	}
	return p
}

// Exists tells that there is something at path that can be looked at.
func Exists(path string) bool { _, err := os.Stat(path); return err == nil }

// split returns the key and the value of a line; ok is false for comments and junk.
func split(line string) (k, v string, ok bool) {
	line = strings.TrimSpace(line)
	if line == "" || line[0] == '#' {
		return "", "", false
	}
	k, v, ok = strings.Cut(line, "=")
	return strings.TrimSpace(k), strings.TrimSpace(v), ok
}

// Load calls set for every line. A missing file is not an error. A bad line is left out and the
// others still count, so one typo does not take away the rest; all the errors are returned together.
func Load(path string, set func(k, v string) error) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return LoadText(path, string(b), set)
}

// LoadText is Load for a text that is already in memory, such as a default config.
func LoadText(name, text string, set func(k, v string) error) error {
	var bad []error
	for i, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line[0] == '#' {
			continue
		}
		if k, v, ok := split(line); !ok {
			bad = append(bad, fmt.Errorf("%s:%d: expected key = value", name, i+1))
		} else if err := set(k, v); err != nil {
			bad = append(bad, fmt.Errorf("%s:%d: %w", name, i+1, err))
		}
	}
	return errors.Join(bad...)
}

// SetBool, SetInt and SetColor change a setting only if the value is good: a bad line leaves what was there.
func SetBool(to *bool, v string) error {
	b, err := strconv.ParseBool(v)
	if err == nil {
		*to = b
	}
	return err
}

// SetInt takes a number from low to high for the key k.
func SetInt(to *int, k, v string, low, high int) error {
	n, err := strconv.Atoi(v)
	if err != nil || n < low || n > high {
		return fmt.Errorf("%s must be %d..%d, not %q", k, low, high, v)
	}
	*to = n
	return nil
}

func SetColor(to *color.NRGBA, v string) error {
	c, err := ParseColor(v)
	if err == nil {
		*to = c
	}
	return err
}

// ParseColor accepts #rrggbb and #rrggbbaa.
func ParseColor(s string) (c color.NRGBA, err error) {
	h := strings.TrimPrefix(s, "#")
	if len(h) == 6 {
		h += "ff"
	}
	v, err := strconv.ParseUint(h, 16, 32)
	if err != nil || len(h) != 8 {
		return c, fmt.Errorf("bad color %q", s)
	}
	return color.NRGBA{R: uint8(v >> 24), G: uint8(v >> 16), B: uint8(v >> 8), A: uint8(v)}, nil
}

// Theme is what all windows share. It is read from the file "theme".
type Theme struct {
	Background, Highlight, Accent, Text color.NRGBA
	Font, IconTheme                     string

	Aura       string         // the colours of all lights: rainbow, accent or own
	AuraShape  string         // cloud or rays
	AuraColors [3]color.NRGBA // for own; the ones that are not used have no opacity
}

// ParseColors reads one to three colours with commas between them.
func ParseColors(s string) (list [3]color.NRGBA, err error) {
	f := strings.Split(s, ",")
	if len(f) > len(list) {
		return list, errors.New("there can be only three colours")
	}
	for i, v := range f {
		if list[i], err = ParseColor(strings.TrimSpace(v)); err != nil {
			return list, err
		}
		list[i].A = 0xff
	}
	return list, nil
}

// AuraColors are used until the user has chosen some.
const AuraColors = "#e0143c,#7a2cff"

func DefaultTheme() Theme {
	own, _ := ParseColors(AuraColors)
	return Theme{
		Background: color.NRGBA{R: 0x18, G: 0x1a, B: 0x20, A: 0xb0},
		Highlight:  color.NRGBA{R: 0xff, G: 0xff, B: 0xff, A: 0x30},
		Accent:     color.NRGBA{R: 0x8f, G: 0xc7, B: 0xff, A: 0xff},
		Text:       color.NRGBA{R: 0xee, G: 0xee, B: 0xee, A: 0xff},
		IconTheme:  "hicolor",
		Aura:       "rainbow",
		AuraShape:  "cloud",
		AuraColors: own,
	}
}

// Light tells that the theme has dark text on a light background.
func (t *Theme) Light() bool {
	bright := func(c color.NRGBA) int { return 3*int(c.R) + 6*int(c.G) + int(c.B) }
	return bright(t.Background) > bright(t.Text)
}

// Set handles the keys of a theme; known is false for any other key.
func (t *Theme) Set(k, v string) (known bool, err error) {
	switch k {
	case "background":
		err = SetColor(&t.Background, v)
	case "highlight":
		err = SetColor(&t.Highlight, v)
	case "accent":
		err = SetColor(&t.Accent, v)
	case "text":
		err = SetColor(&t.Text, v)
	case "font":
		t.Font = Expand(v)
	case "icon_theme":
		t.IconTheme = v
	case "aura_look":
		if v != "rainbow" && v != "accent" && v != "own" {
			return true, fmt.Errorf("aura_look must be rainbow, accent or own, not %q", v)
		}
		t.Aura = v
	case "aura_shape":
		if v != "cloud" && v != "rays" {
			return true, fmt.Errorf("aura_shape must be cloud or rays, not %q", v)
		}
		t.AuraShape = v
	case "aura_colors":
		var list [3]color.NRGBA
		if list, err = ParseColors(v); err == nil {
			t.AuraColors = list
		}
	default:
		return false, nil
	}
	return true, err
}

// Key is Set for a key that nothing else has taken: one that is no theme key either is unknown.
func (t *Theme) Key(k, v string) error {
	known, err := t.Set(k, v)
	if !known {
		return fmt.Errorf("unknown key %q", k)
	}
	return err
}

// LoadTheme always returns a theme that can be used, also with an error.
func LoadTheme() (Theme, error) {
	t := DefaultTheme()
	err := Load(Path("theme"), t.Key)
	return t, err
}

// LoadThemed reads the config of a program with windows: the theme into t, then the file at path,
// whose set passes the keys it does not know to t.Key, so a program can have its own colours.
func LoadThemed(path string, t *Theme, set func(k, v string) error) error {
	theme, err := LoadTheme()
	*t = theme
	return errors.Join(err, Load(path, set))
}

// Logged is for a program that goes on with what could be read: it says what was wrong.
func Logged[T any](c T, err error) T {
	if err != nil {
		log.Print(err)
	}
	return c
}
