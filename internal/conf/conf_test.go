package conf

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestEditKeepsTheRest(t *testing.T) {
	p := filepath.Join(t.TempDir(), "dock")
	os.WriteFile(p, []byte("# mine\na = 1\n\nitem = x\nitem = y\n# end\nodd line\n"), 0o640)
	f, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	f.Set("a", "2")
	f.Set("item", "y", "z", "x")
	f.Set("new", "v = w")
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	want := "# mine\na = 2\n\nitem = y\nitem = z\nitem = x\n# end\nodd line\nnew = v = w\n"
	if string(b) != want {
		t.Errorf("got %q\nwant %q", b, want)
	}
	if st, _ := os.Stat(p); st.Mode().Perm() != 0o640 {
		t.Error("the mode changed")
	}
	f, _ = Open(p)
	if !slices.Equal(f.All("item"), []string{"y", "z", "x"}) || f.Get("new", "") != "v = w" || f.Get("no", "d") != "d" {
		t.Error("wrong values")
	}
	f.Set("item")
	if len(f.All("item")) != 0 {
		t.Error("the list was not emptied")
	}
}

func TestSaveFollowsLinks(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "real"), []byte("a = 1\n"), 0o600)
	os.Symlink("real", filepath.Join(d, "link"))
	f, _ := Open(filepath.Join(d, "link"))
	f.Set("a", "2")
	f.Save()
	if b, _ := os.ReadFile(filepath.Join(d, "real")); string(b) != "a = 2\n" {
		t.Errorf("the target has %q", b)
	}
}
