package conf

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestLoadGoesOnAfterABadLine(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x")
	os.WriteFile(p, []byte("a = 1\njunk\n\nb = no\r\n# c\nc = 3\n"), 0o600)
	var got []string
	err := Load(p, func(k, v string) error {
		if v == "no" {
			return errors.New("no good")
		}
		got = append(got, k+v)
		return nil
	})
	if !slices.Equal(got, []string{"a1", "c3"}) {
		t.Error("lines were lost:", got)
	}
	if err == nil || err.Error() != p+":2: expected key = value\n"+p+":4: no good" {
		t.Error(err)
	}
	if err := Load(t.TempDir(), func(string, string) error { return nil }); err == nil {
		t.Error("a file that cannot be read was accepted")
	}
}

func TestBadThemeValues(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	os.MkdirAll(Dir(), 0o700)
	os.WriteFile(Path("theme"), []byte("background = red\nhighlight = #1\naccent = x\ntext = \naura_look = pink\n"+
		"aura_shape = star\naura_colors = #000000,no\nicon_theme = mine\n"), 0o600)
	got, err := LoadTheme()
	want := DefaultTheme()
	want.IconTheme = "mine"
	if got != want {
		t.Errorf("got %+v", got)
	}
	if err == nil || strings.Count(err.Error(), "\n") != 6 {
		t.Error(err)
	}
}

func TestSetHelpers(t *testing.T) {
	b, n := true, 5
	for _, err := range []error{SetBool(&b, "maybe"), SetInt(&n, "n", "x", 1, 9), SetInt(&n, "n", "0", 1, 9), SetInt(&n, "n", "10", 1, 9)} {
		if err == nil {
			t.Error("a bad value was accepted")
		}
	}
	if !b || n != 5 {
		t.Error("a bad value changed a setting:", b, n)
	}
}

func TestTilde(t *testing.T) {
	t.Setenv("HOME", "/home/bob")
	for p, want := range map[string]string{"/home/bob": "~", "/home/bob/x": "~/x", "/home/bob2/x": "/home/bob2/x", "/mnt/home/bob/x": "/mnt/home/bob/x"} {
		if got := Tilde(p); got != want || Expand(got) != p && got != "~" {
			t.Errorf("%s became %s", p, got)
		}
	}
}

func TestDataDirs(t *testing.T) {
	t.Setenv("HOME", "/h")
	t.Setenv("XDG_DATA_HOME", "rel")
	t.Setenv("XDG_DATA_DIRS", "")
	if got := DataDirs(); !slices.Equal(got, []string{"/h/.local/share", "/usr/local/share", "/usr/share"}) {
		t.Error(got)
	}
	t.Setenv("XDG_DATA_HOME", "/d")
	t.Setenv("XDG_DATA_DIRS", "/a:rel::/b")
	if got := DataDirs(); !slices.Equal(got, []string{"/d", "/a", "/b"}) {
		t.Error(got)
	}
}

func TestWriteFileKeepsLinks(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "real"), []byte("old"), 0o640)
	os.Symlink("real", filepath.Join(d, "link"))
	if err := WriteFile(filepath.Join(d, "link"), []byte("new")); err != nil {
		t.Fatal(err)
	}
	if to, err := os.Readlink(filepath.Join(d, "link")); err != nil || to != "real" {
		t.Error("the link was replaced")
	}
	if b, _ := os.ReadFile(filepath.Join(d, "real")); string(b) != "new" {
		t.Errorf("the target has %q", b)
	}
}
