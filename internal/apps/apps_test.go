package apps

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSplitExec(t *testing.T) {
	for in, want := range map[string][]string{
		"firefox %u":                     {"firefox"},
		`"/opt/My App/run" --x "a b" %F`: {"/opt/My App/run", "--x", "a b"},
		`sh -c "echo \"hi\" 100%%"`:      {"sh", "-c", `echo "hi" 100%`},
		`app ""`:                         {"app", ""},
	} {
		if got := SplitExec(in); !slices.Equal(got, want) {
			t.Errorf("splitExec(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestScore(t *testing.T) {
	a := &App{ID: "org.x.Files", WMClass: "Files", Exec: []string{"env", "A=1", "/usr/bin/files-bin"}}
	for class, want := range map[string]int{"files": 3, "org.x.files": 2, "Files-bin": 1, "other": 0, "": 0} {
		if got := a.Score("", class); got != want {
			t.Errorf("score(%q) = %d, want %d", class, got, want)
		}
	}
}

func TestAll(t *testing.T) {
	d := t.TempDir()
	t.Setenv("XDG_DATA_HOME", filepath.Join(d, "home"))
	t.Setenv("XDG_DATA_DIRS", filepath.Join(d, "sys"))
	t.Setenv("XDG_CURRENT_DESKTOP", "Aura")
	t.Setenv("LC_ALL", "uk_UA.UTF-8")
	write := func(p, s string) {
		p = filepath.Join(d, p)
		os.MkdirAll(filepath.Dir(p), 0o700)
		os.WriteFile(p, []byte("[Desktop Entry]\nType=Application\n"+s), 0o600)
	}
	t.Setenv("PATH", filepath.Join(d, "bin"))
	os.Mkdir(filepath.Join(d, "bin"), 0o700)
	for _, name := range []string{"files", "b", "c", "d", "e", "g"} {
		os.WriteFile(filepath.Join(d, "bin", name), nil, 0o700)
	}
	write("home/applications/removed.desktop", "Name=Removed\nExec=removed %U\n")
	write("sys/applications/a.desktop", "Name=Files\nName[uk]=Файли\nExec=files\nKeywords=folder;disk;\n[Desktop Action x]\nName=no\nExec=no\n")
	write("sys/applications/b.desktop", "Name=B\nExec=b\n")
	write("home/applications/b.desktop", "Name=B\nExec=b\nHidden=true\n") // hides the one of the system
	write("sys/applications/c.desktop", "Name=C\nExec=c\nNoDisplay=true\n")
	write("sys/applications/d.desktop", "Name=D\nExec=d\nOnlyShowIn=GNOME;\n")
	write("sys/applications/e.desktop", "Name=E\nExec=e\nTryExec=/no/such/program\n")
	write("sys/applications/f/g.desktop", "Name=G\nExec=g\nNotShowIn=KDE;\n")
	all := All()
	if len(all) != 2 || all[1].Local != "Файли" || all[1].Name != "Files" || all[1].Exec[0] != "files" ||
		!slices.Equal(all[1].Keywords, []string{"folder", "disk"}) || all[0].ID != "f-g" {
		for _, a := range all {
			t.Errorf("%+v", *a)
		}
	}
}

func TestRelativeDataHome(t *testing.T) {
	t.Setenv("HOME", "/h")
	t.Setenv("XDG_DATA_HOME", "rel")
	if d := appDirs(); d[0] != "/h/.local/share/applications" {
		t.Error(d)
	}
}
