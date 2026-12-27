package apps

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestExpandExec(t *testing.T) {
	a := &App{Name: "My App"}
	two := []string{"/a b", "/c"}
	for line, want := range map[string][][]string{
		"x %U --end":      {{"x", "/a b", "/c", "--end"}},
		"x %f":            {{"x", "/a b"}, {"x", "/c"}},
		"x --file=%u":     {{"x", "--file=/a b"}, {"x", "--file=/c"}},
		"x":               {{"x", "/a b", "/c"}},
		`"my x" -n %c %F`: {{"my x", "-n", "My App", "/a b", "/c"}},
		"x 100%% %i %F":   {{"x", "100%", "/a b", "/c"}},
	} {
		if got := expandExec(line, a, two); !reflect.DeepEqual(got, want) {
			t.Errorf("%q gives %q, want %q", line, got, want)
		}
	}
	if got := expandExec("x %f", a, nil); !reflect.DeepEqual(got, [][]string{{"x"}}) {
		t.Errorf("without files: %q", got)
	}
}

func TestWithDefault(t *testing.T) {
	for in, want := range map[string]string{
		"": "[Default Applications]\ntext/x=a.desktop\n",
		"[Default Applications]\ntext/x=old.desktop\ntext/y=y.desktop\n\n[Added Associations]\ntext/x=old.desktop;\n": "[Default Applications]\ntext/x=a.desktop\ntext/y=y.desktop\n\n[Added Associations]\ntext/x=old.desktop;\n",
		"[Added Associations]\ntext/x=b;\n":       "[Added Associations]\ntext/x=b;\n[Default Applications]\ntext/x=a.desktop\n",
		"[Default Applications]\ntext/y=y\n[Z]\n": "[Default Applications]\ntext/y=y\ntext/x=a.desktop\n[Z]\n",
	} {
		if got := withDefault(in, "text/x", "a.desktop"); got != want {
			t.Errorf("%q became %q, want %q", in, got, want)
		}
	}
}

func TestMime(t *testing.T) {
	d := t.TempDir()
	for name, c := range map[string][2]string{"a": {"hello, привіт", "text/plain"}, "b": {"\x89PNG\r\n\x1a\n", "image/png"},
		"c": {"\x00\x01\xff", "application/octet-stream"}, "d": {"", "text/plain"}, "e": {"#!/bin/sh", "application/x-shellscript"}} {
		p := filepath.Join(d, name)
		os.WriteFile(p, []byte(c[0]), 0o600)
		if got := Mime(p); got != c[1] {
			t.Errorf("%s is %s, want %s", name, got, c[1])
		}
	}
	if Mime(d) != "inode/directory" {
		t.Error("a folder is not a folder")
	}
	if _, err := os.Stat("/usr/share/mime/globs2"); err == nil {
		for name, want := range map[string]string{"x.PDF": "application/pdf", "a.b.tar.gz": "application/x-compressed-tar", "Makefile": "text/x-makefile", "none": ""} {
			if got := MimeByName(name); got != want {
				t.Errorf("%s is %q, want %q", name, got, want)
			}
		}
	}
}

// A desktop has its own defaults, and the choice of the user is stronger.
func TestDesktopDefaults(t *testing.T) {
	home, data := t.TempDir(), t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", home)
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_CURRENT_DESKTOP", "Aura")
	list := mimeappsFiles()
	at := func(p string) int { return slices.Index(list, p) }
	own, all := at(filepath.Join(home, "mimeapps.list")), at(filepath.Join(data, "applications/aura-mimeapps.list"))
	if own < 0 || all < own || at(filepath.Join(data, "applications/mimeapps.list")) != all+1 {
		t.Fatal(list)
	}
}

func TestSetDefaultKeepsALink(t *testing.T) {
	d := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", d)
	os.WriteFile(filepath.Join(d, "dotfile"), nil, 0o600)
	os.Symlink("dotfile", filepath.Join(d, "mimeapps.list"))
	if err := SetDefault("text/x", "a"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(d, "dotfile")); !strings.Contains(string(b), "text/x=a.desktop") {
		t.Errorf("the link was replaced, the file has %q", b)
	}
}
