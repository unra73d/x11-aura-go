package notes

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// answers makes a program that stands in for the file manager.
func answers(t *testing.T, w *window, path string) (asked string) {
	dir := t.TempDir()
	p := filepath.Join(dir, "files")
	asked = filepath.Join(dir, "asked")
	os.WriteFile(p, []byte("#!/bin/sh\necho \"$@\" > "+asked+"\nprintf '"+path+"'\n"), 0o700)
	w.files, w.posts = []string{p}, make(chan func(), 4)
	return asked
}

func TestSave(t *testing.T) {
	w := testWindow(t)
	home := t.TempDir()
	w.Folder = home
	w.save()
	if w.chooser != nil {
		t.Fatal("an empty tab has nothing to save")
	}
	x := w.tab()
	x.insert("Список: a/b\nхліб", false)
	file := filepath.Join(home, "мій список.txt")

	asked := answers(t, w, "") // the user has changed their mind
	w.save()
	w.wait(t)
	if x.Path != "" || w.bad {
		t.Fatal(x.Path, w.note)
	}
	if b, _ := os.ReadFile(asked); !strings.Contains(string(b), "-save "+home+"/Список: a b.txt") {
		t.Errorf("offered: %s", b)
	}

	answers(t, w, file+`\0`)
	w.save()
	w.wait(t)
	if b, _ := os.ReadFile(file); string(b) != "Список: a/b\nхліб" || x.Path != file || x.Changed {
		t.Fatalf("%q %q %s", b, x.Path, w.note)
	}
	x.insert("!", false)
	w.edited()
	w.save() // does not ask again
	if b, _ := os.ReadFile(file); w.chooser != nil || !strings.HasSuffix(string(b), "!") {
		t.Fatalf("%q", b)
	}

	// Under another name, where a file is already that is open in another tab.
	other := filepath.Join(home, "other.txt")
	os.WriteFile(other, []byte("old"), 0o600)
	w.openAll([]string{other})
	w.Active = 0
	answers(t, w, other+`\0`)
	w.saveAs()
	w.wait(t)
	if b, _ := os.ReadFile(other); string(b) != x.String() || x.Path != other || len(w.Tabs) != 1 || w.tab() != x {
		t.Fatalf("%q %q %d", b, x.Path, len(w.Tabs))
	}
	w.openClosed() // what the other tab had
	if s := w.tab().String(); s != "old" {
		t.Errorf("%q", s)
	}

	answers(t, w, file+`\0`)
	w.openFile()
	w.wait(t)
	if w.tab().Path != file {
		t.Error(w.tab().Path)
	}
	w.Active = 0
	answers(t, w, `/proc/no/such\0`)
	w.saveAs()
	w.wait(t)
	if x.Path != other || !w.bad {
		t.Error("a failure must not lose the old file:", x.Path)
	}
}

func TestFileName(t *testing.T) {
	for in, want := range map[string]string{"New": "New.txt", "a/b\tc": "a b c.txt", "...": "New.txt", strings.Repeat("ж", 90): strings.Repeat("ж", 40) + ".txt"} {
		if got := fileName(in); got != want {
			t.Error(in, got)
		}
	}
}
