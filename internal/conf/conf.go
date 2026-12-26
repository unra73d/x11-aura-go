// Package conf reads and edits the "key = value" files in ~/.config/aura.
package conf

import (
	"bufio"
	"errors"
	"fmt"
	"image/color"
	"io/fs"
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

// split returns the key and the value of a line; ok is false for comments and junk.
func split(line string) (k, v string, ok bool) {
	line = strings.TrimSpace(line)
	if line == "" || line[0] == '#' {
		return "", "", false
	}
	k, v, ok = strings.Cut(line, "=")
	return strings.TrimSpace(k), strings.TrimSpace(v), ok
}

// Load calls set for every line. A missing file is not an error.
func Load(path string, set func(k, v string) error) error {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' {
			continue
		}
		k, v, ok := split(line)
		if !ok {
			return fmt.Errorf("%s:%d: expected key = value", path, n)
		}
		if err := set(k, v); err != nil {
			return fmt.Errorf("%s:%d: %w", path, n, err)
		}
	}
	return sc.Err()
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
		t.Background, err = ParseColor(v)
	case "highlight":
		t.Highlight, err = ParseColor(v)
	case "accent":
		t.Accent, err = ParseColor(v)
	case "text":
		t.Text, err = ParseColor(v)
	case "font":
		t.Font = Expand(v)
	case "icon_theme":
		t.IconTheme = v
	case "aura_look":
		if v != "rainbow" && v != "accent" && v != "own" {
			err = fmt.Errorf("aura_look must be rainbow, accent or own, not %q", v)
		}
		t.Aura = v
	case "aura_shape":
		if v != "cloud" && v != "rays" {
			err = fmt.Errorf("aura_shape must be cloud or rays, not %q", v)
		}
		t.AuraShape = v
	case "aura_colors":
		t.AuraColors, err = ParseColors(v)
	default:
		return false, nil
	}
	return true, err
}

func LoadTheme() (Theme, error) {
	t := DefaultTheme()
	err := Load(Path("theme"), func(k, v string) error {
		known, err := t.Set(k, v)
		if !known {
			return fmt.Errorf("unknown key %q", k)
		}
		return err
	})
	return t, err
}
