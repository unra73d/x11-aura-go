package notes

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDamagedFileIsRefused(t *testing.T) {
	dir := t.TempDir()
	s := &store{dir: dir}
	s.load()
	file := filepath.Join(dir, "a")
	for _, bad := range []string{"Привіт, світе\xff", "\ufeffПривіт \xd0", "\xcf\x98\xf0"} {
		os.WriteFile(file, []byte(bad), 0o600)
		if s.open(file) == nil {
			t.Errorf("%q was opened", bad)
		}
		if b, _ := os.ReadFile(file); string(b) != bad {
			t.Error("the file was touched")
		}
	}
	// Windows-1251 with a short piece that happens to be valid UTF-8: «В».
	os.WriteFile(file, []byte("\xab\xc2\xbb \xf2\xe0\xea"), 0o600)
	if err := s.open(file); err != nil || !s.Tabs[s.Active].Old {
		t.Fatal(err)
	}
}

func TestRefusedReadKeepsTheTab(t *testing.T) {
	dir := t.TempDir()
	s := &store{dir: dir}
	s.load()
	file := filepath.Join(dir, "a")
	os.WriteFile(file, []byte("\ufeffдобре"), 0o600)
	if err := s.open(file); err != nil {
		t.Fatal(err)
	}
	f := s.Tabs[s.Active]
	os.WriteFile(file, []byte("Привіт, світе\xff"), 0o600)
	if f.read() == nil {
		t.Fatal("read")
	}
	if f.String() != "добре" || !f.BOM || f.Old {
		t.Error("the tab has changed", f.String(), f.BOM, f.Old)
	}
	if note, _ := s.look(); note == "" || f.String() != "добре" || !f.Changed {
		t.Error("the text must stay, as the only copy", note)
	}
}
