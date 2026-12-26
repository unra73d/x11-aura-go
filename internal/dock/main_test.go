package dock

import (
	"image/color"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

func TestConfig(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config")
	load := func(s string) (*Config, error) {
		os.WriteFile(p, []byte(s), 0o600)
		return loadConfig(p)
	}
	c, err := load("# comment\nposition = bottom\nbackground = #01020380\nitem = a\nitem = clock\nicon.a = /x.png\nmenu.a = Two words | echo a | cat\nmenu.a = B | b=1\n")
	if err != nil {
		t.Fatal(err)
	}
	if c.Position != "bottom" || c.Background != (color.NRGBA{1, 2, 3, 0x80}) ||
		!slices.Equal(c.Items, []string{"a", "clock"}) || c.Icons["a"] != "/x.png" ||
		!slices.Equal(c.Menu["a"], []Command{{"Two words", "echo a | cat"}, {"B", "b=1"}}) {
		t.Errorf("wrong config: %+v", c)
	}
	for _, bad := range []string{"nope = 1", "position = up", "icon_size = 5", "text = red", "hide_delay = -1", "junk", "tray = maybe", "menu.a = x", "menu.a = | x"} {
		if _, err := load(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestExampleConfig(t *testing.T) {
	if _, err := loadConfig("config.default"); err != nil {
		t.Fatal(err)
	}
}

func TestFirstRun(t *testing.T) {
	d := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", d)
	os.MkdirAll(filepath.Join(d, "fridock/icons"), 0o700)
	os.WriteFile(filepath.Join(d, "fridock/config"), []byte("position = top\naccent = #010203\n"), 0o600)
	os.WriteFile(filepath.Join(d, "fridock/icons/a.png"), []byte("x"), 0o600)
	p := conf.Path("dock")
	if err := firstRun(p, false); err != nil {
		t.Fatal(err)
	}
	if c, err := loadConfig(p); err != nil || c.Position != "top" || c.Accent.G != 2 {
		t.Errorf("the old config was not taken over: %v", err)
	}
	if th, err := conf.LoadTheme(); err != nil || th.Accent.B != 3 {
		t.Error("the colours did not move to the theme")
	}
	if _, err := os.Stat(filepath.Join(d, "aura/icons/a.png")); err != nil {
		t.Error(err)
	}
	os.WriteFile(p, []byte("position = left\n"), 0o600)
	firstRun(p, false)
	if c, _ := loadConfig(p); c.Position != "left" {
		t.Error("an existing config was replaced")
	}
}
