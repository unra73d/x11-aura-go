package apps

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindIcon(t *testing.T) {
	d := t.TempDir()
	t.Setenv("HOME", d)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(d, "c"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(d, "h"))
	t.Setenv("XDG_DATA_DIRS", filepath.Join(d, "s"))
	ForgetIcons()
	defer ForgetIcons()
	for p, s := range map[string]string{
		"s/icons/Mine/index.theme":             "[Icon Theme]\nInherits=Base,hicolor\n",
		"s/icons/Mine/apps/48/a.svg":           "",
		"s/icons/Mine/apps/16/a.svg":           "",
		"s/icons/Base/index.theme":             "Inherits=Mine\n", // a circle
		"s/icons/Base/scalable/apps/b.svg":     "",
		"s/icons/hicolor/16x16/apps/c.png":     "",
		"s/icons/hicolor/48x48/apps/c.png":     "",
		"s/icons/hicolor/256x256/apps/c.png":   "",
		"s/icons/hicolor/scalable/apps/c.svg":  "",
		"s/icons/hicolor/256x256/apps/big.png": "",
		"s/icons/hicolor/16x16/apps/small.png": "",
		"c/aura/icons/mine.png":                "",
	} {
		p = filepath.Join(d, p)
		os.MkdirAll(filepath.Dir(p), 0o700)
		os.WriteFile(p, []byte(s), 0o600)
	}
	for _, c := range []struct {
		name string
		size int
		want string
	}{
		{"a", 40, "s/icons/Mine/apps/48/a.svg"},
		{"a", 20, "s/icons/Mine/apps/16/a.svg"},
		{"b", 48, "s/icons/Base/scalable/apps/b.svg"},
		{"c", 48, "s/icons/hicolor/48x48/apps/c.png"},
		{"c.png", 40, "s/icons/hicolor/48x48/apps/c.png"},
		{"c", 64, "s/icons/hicolor/scalable/apps/c.svg"}, // better than to shrink 256 so much
		{"big", 24, "s/icons/hicolor/256x256/apps/big.png"},
		{"small", 48, "s/icons/hicolor/16x16/apps/small.png"},
		{"mine", 48, "c/aura/icons/mine.png"},
	} {
		if got := FindIcon(c.name, "Mine", c.size); got != filepath.Join(d, c.want) {
			t.Errorf("%s at %d is %s, want %s", c.name, c.size, got, c.want)
		}
	}
	if got := FindIcon("none-at-all", "Mine", 48); got != "" {
		t.Error("found", got)
	}
}

func TestLightIcons(t *testing.T) {
	d := t.TempDir()
	t.Setenv("HOME", d)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(d, "c"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(d, "h"))
	t.Setenv("XDG_DATA_DIRS", filepath.Join(d, "s"))
	ForgetIcons()
	defer ForgetIcons()
	put := func(p, s string) {
		p = filepath.Join(d, p)
		os.MkdirAll(filepath.Dir(p), 0o700)
		os.WriteFile(p, []byte(s), 0o600)
	}
	for _, n := range []string{"aura-notes", "aura-notes-light", "aura-calc", "other", "other-light"} {
		put("s/icons/hicolor/scalable/apps/"+n+".svg", "")
	}
	check := func(name, want string) {
		t.Helper()
		if got := filepath.Base(FindIcon(name, "", 48)); got != want {
			t.Errorf("%s: %s, not %s", name, got, want)
		}
	}
	check("aura-notes", "aura-notes.svg")
	put("c/aura/theme", "background = #f4f4f6d0\ntext = #202020\n")
	check("aura-notes", "aura-notes-light.svg")
	check("aura-calc", "aura-calc.svg")
	check("other", "other.svg")
	put("c/aura/icons/aura-notes.png", "") // the choice of the user wins
	check("aura-notes", "aura-notes.png")
}
