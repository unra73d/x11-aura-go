package fileops

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// tree makes files from a map: a name that ends with / is a folder, a value that begins with -> is a link.
func tree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for n, s := range files {
		p := filepath.Join(dir, n)
		os.MkdirAll(filepath.Dir(p), 0o755)
		var err error
		if strings.HasSuffix(n, "/") {
			err = os.MkdirAll(p, 0o755)
		} else if l, ok := strings.CutPrefix(s, "->"); ok {
			err = os.Symlink(l, p)
		} else {
			err = os.WriteFile(p, []byte(s), 0o644)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

// dump is the opposite of tree.
func dump(dir string) string {
	var out []string
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(dir, p)
		switch {
		case err != nil:
			out = append(out, "error "+err.Error())
		case rel == ".":
		case d.IsDir():
			out = append(out, rel+"/")
		case d.Type()&fs.ModeSymlink != 0:
			l, _ := os.Readlink(p)
			out = append(out, rel+"->"+l)
		default:
			b, _ := os.ReadFile(p)
			out = append(out, rel+"="+string(b))
		}
		return nil
	})
	slices.Sort(out)
	return strings.Join(out, " ")
}

func always(a Answer) func(Conflict) (Answer, bool) {
	return func(Conflict) (Answer, bool) { return a, false }
}

func never(t *testing.T) func(Conflict) (Answer, bool) {
	return func(c Conflict) (Answer, bool) { t.Errorf("asked about %s", c.To); return Stop, false }
}

func run(ask func(Conflict) (Answer, bool), move bool, to string, src ...string) *Job {
	j := New(context.Background(), ask)
	j.Run(src, to, move)
	return j
}

func want(t *testing.T, dir, s string) {
	t.Helper()
	if got := dump(dir); got != s {
		t.Errorf("%s has\n  %s\nwant\n  %s", filepath.Base(dir), got, s)
	}
}

func clean(t *testing.T, j *Job) {
	t.Helper()
	for _, e := range j.Errors {
		t.Error(e)
	}
}

func TestCopy(t *testing.T) {
	d := t.TempDir()
	tree(t, d, map[string]string{"a/x": "1", "a/sub/y": "2", "a/l": "->x", "a/broken": "->nowhere", "a/empty/": "", "b/": "", "f": "ff"})
	when := time.Date(2020, 1, 2, 3, 4, 5, 0, time.Local)
	os.Chmod(filepath.Join(d, "a/x"), 0o750)
	os.Chtimes(filepath.Join(d, "a/x"), when, when)
	os.Chmod(filepath.Join(d, "a/sub"), 0o500)
	defer os.Chmod(filepath.Join(d, "a/sub"), 0o700)
	defer os.Chmod(filepath.Join(d, "b/a/sub"), 0o700)
	j := run(never(t), false, filepath.Join(d, "b"), filepath.Join(d, "a"), filepath.Join(d, "f"))
	clean(t, j)
	want(t, filepath.Join(d, "b"), "a/ a/broken->nowhere a/empty/ a/l->x a/sub/ a/sub/y=2 a/x=1 f=ff")
	want(t, filepath.Join(d, "a"), "broken->nowhere empty/ l->x sub/ sub/y=2 x=1")
	i, _ := os.Stat(filepath.Join(d, "b/a/x"))
	if i.Mode().Perm() != 0o750 || !i.ModTime().Equal(when) {
		t.Error("the mode or the time is lost:", i.Mode(), i.ModTime())
	}
	if i, _ := os.Stat(filepath.Join(d, "b/a/sub")); i.Mode().Perm() != 0o500 {
		t.Error("the mode of a folder is lost")
	}
	if p := j.Progress(); p.FilesDone != p.Files || p.BytesDone != p.Bytes || p.Files != 5 {
		t.Errorf("%+v", p)
	}
	if len(j.Made) != 2 {
		t.Error(j.Made)
	}
}

func TestCopyBeside(t *testing.T) {
	d := t.TempDir()
	tree(t, d, map[string]string{"a.txt": "1", "a (2).txt": "2", "f.d/x": "3", ".rc": "4", "b.tar.gz": "5"})
	clean(t, run(never(t), false, d, filepath.Join(d, "a.txt"), filepath.Join(d, "f.d"), filepath.Join(d, ".rc"), filepath.Join(d, "b.tar.gz")))
	want(t, d, ".rc (2)=4 .rc=4 a (2).txt=2 a (3).txt=1 a.txt=1 b (2).tar.gz=5 b.tar.gz=5 f.d (2)/ f.d (2)/x=3 f.d/ f.d/x=3")
	// Moving to the same place does nothing, also through a link.
	os.Symlink(d, filepath.Join(d, "self"))
	before := dump(d)
	clean(t, run(never(t), true, filepath.Join(d, "self"), filepath.Join(d, "a.txt")))
	want(t, d, before)
}

func TestConflicts(t *testing.T) {
	files := map[string]string{"s/x": "new", "s/dir/same": "new", "s/dir/only": "new", "s/k": "file",
		"t/x": "old", "t/dir/same": "old", "t/dir/other": "old", "t/k/in": "old"}
	for _, move := range []bool{false, true} {
		for a, result := range map[Answer]string{
			Skip:     "dir/ dir/other=old dir/same=old k/ k/in=old x=old",
			Replace:  "dir/ dir/only=new dir/other=old dir/same=new k/ k/in=old x=new",
			KeepBoth: "dir (2)/ dir (2)/only=new dir (2)/same=new dir/ dir/other=old dir/same=old k (2)=file k/ k/in=old x (2)=new x=old",
			Stop:     "dir/ dir/other=old dir/same=old k/ k/in=old x=old",
		} {
			d := t.TempDir()
			tree(t, d, files)
			j := run(always(a), move, filepath.Join(d, "t"), filepath.Join(d, "s/x"), filepath.Join(d, "s/dir"), filepath.Join(d, "s/k"))
			clean(t, j)
			want(t, filepath.Join(d, "t"), result)
			left := map[Answer]string{
				Skip:     "dir/ dir/only=new dir/same=new k=file x=new",
				Replace:  "k=file", // a file never replaces a folder
				KeepBoth: "",
				Stop:     "dir/ dir/only=new dir/same=new k=file x=new"}[a]
			if !move {
				left = "dir/ dir/only=new dir/same=new k=file x=new"
			}
			want(t, filepath.Join(d, "s"), left)
		}
	}
}

func TestForAll(t *testing.T) {
	d := t.TempDir()
	tree(t, d, map[string]string{"s/a": "1", "s/b": "1", "s/c": "1", "t/a": "0", "t/b": "0", "t/c": "0"})
	n := 0
	ask := func(Conflict) (Answer, bool) { n++; return Replace, true }
	clean(t, run(ask, false, filepath.Join(d, "t"), filepath.Join(d, "s/a"), filepath.Join(d, "s/b"), filepath.Join(d, "s/c")))
	want(t, filepath.Join(d, "t"), "a=1 b=1 c=1")
	if n != 1 {
		t.Errorf("asked %d times", n)
	}
}

func TestIntoItself(t *testing.T) {
	d := t.TempDir()
	tree(t, d, map[string]string{"a/b/x": "1", "link": "->a/b", "ab/": ""})
	before := dump(d)
	for _, move := range []bool{false, true} {
		for _, to := range []string{"a", "a/b", "link"} {
			if j := run(never(t), move, filepath.Join(d, to), filepath.Join(d, "a")); len(j.Errors) != 1 {
				t.Errorf("into %s: %v", to, j.Errors)
			}
			want(t, d, before)
		}
	}
	clean(t, run(never(t), true, filepath.Join(d, "ab"), filepath.Join(d, "a"))) // a similar name is fine
	want(t, d, "ab/ ab/a/ ab/a/b/ ab/a/b/x=1 link->a/b")
}

func TestSameFile(t *testing.T) {
	d := t.TempDir()
	tree(t, d, map[string]string{"s/a": "precious", "t/": ""})
	os.Link(filepath.Join(d, "s/a"), filepath.Join(d, "t/a"))
	for _, move := range []bool{false, true} {
		j := run(always(Replace), move, filepath.Join(d, "t"), filepath.Join(d, "s/a"))
		if len(j.Errors) != 1 {
			t.Error(j.Errors)
		}
		want(t, d, "s/ s/a=precious t/ t/a=precious")
	}
}

func TestSpecialAndUnreadable(t *testing.T) {
	d := t.TempDir()
	tree(t, d, map[string]string{"s/ok": "1", "t/": ""})
	if err := makePipe(filepath.Join(d, "s/pipe")); err != nil {
		t.Skip(err)
	}
	j := run(never(t), false, filepath.Join(d, "t"), filepath.Join(d, "s"))
	if len(j.Errors) != 1 {
		t.Error(j.Errors)
	}
	want(t, filepath.Join(d, "t"), "s/ s/ok=1")
}

// otherDisk is a folder on another file system than the temporary one.
func otherDisk(t *testing.T) string {
	d, err := os.MkdirTemp("/dev/shm", "aura-test")
	if err != nil {
		t.Skip("there is no second disk")
	}
	a, _ := os.Stat(d)
	b, _ := os.Stat(t.TempDir())
	if device(a) == device(b) {
		t.Skip("there is no second disk")
	}
	t.Cleanup(func() { os.RemoveAll(d) })
	return d
}

func TestMoveToOtherDisk(t *testing.T) {
	d, o := t.TempDir(), otherDisk(t)
	big := strings.Repeat("0123456789", 1<<20)
	tree(t, d, map[string]string{"a/x": "1", "a/sub/y": "2", "a/l": "->x", "big": big})
	j := run(never(t), true, o, filepath.Join(d, "a"), filepath.Join(d, "big"))
	clean(t, j)
	want(t, d, "")
	if b, _ := os.ReadFile(filepath.Join(o, "big")); string(b) != big {
		t.Error("the large file has changed")
	}
	os.Remove(filepath.Join(o, "big"))
	want(t, o, "a/ a/l->x a/sub/ a/sub/y=2 a/x=1")
}

func TestMoveToOtherDiskKeepsWhatFails(t *testing.T) {
	d, o := t.TempDir(), otherDisk(t)
	tree(t, d, map[string]string{"a/x": "1", "a/sub/y": "2"})
	if err := makePipe(filepath.Join(d, "a/sub/pipe")); err != nil {
		t.Skip(err)
	}
	j := run(never(t), true, o, filepath.Join(d, "a"))
	if len(j.Errors) != 2 { // the pipe, and the folder that stayed
		t.Error(j.Errors)
	}
	want(t, o, "a/ a/sub/ a/sub/y=2 a/x=1")
	if _, err := os.Lstat(filepath.Join(d, "a/sub/pipe")); err != nil {
		t.Error("what could not be copied is gone")
	}
}

func TestStopLeavesNoHalfFile(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "big"), bytes.Repeat([]byte("x"), 40<<20), 0o600)
	os.Mkdir(filepath.Join(d, "t"), 0o700)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	j := New(ctx, never(t))
	if err := j.copyData(filepath.Join(d, "big"), filepath.Join(d, "t/big"), must(os.Lstat(filepath.Join(d, "big"))), false); err == nil {
		t.Skip("this disk copies at once")
	}
	want(t, filepath.Join(d, "t"), "")
}

func must(i fs.FileInfo, err error) fs.FileInfo {
	if err != nil {
		panic(err)
	}
	return i
}

func TestNewFileNeverReplaces(t *testing.T) {
	d := t.TempDir()
	tree(t, d, map[string]string{"a": "1", "b": "2"})
	if RenameNew(filepath.Join(d, "a"), filepath.Join(d, "b")) == nil {
		t.Error("b was replaced")
	}
	if _, err := Rename(filepath.Join(d, "a"), "b"); err == nil || !strings.Contains(err.Error(), "exists") {
		t.Error(err)
	}
	for _, bad := range []string{"", ".", "..", "x/y", strings.Repeat("x", 256)} {
		if _, err := Rename(filepath.Join(d, "a"), bad); err == nil {
			t.Errorf("%.20q was accepted", bad)
		}
	}
	want(t, d, "a=1 b=2")
}

func TestUndoMove(t *testing.T) {
	d := t.TempDir()
	tree(t, d, map[string]string{"s/a": "1", "s/b/c": "2", "t/": ""})
	j := run(never(t), true, filepath.Join(d, "t"), filepath.Join(d, "s/a"), filepath.Join(d, "s/b"))
	want(t, filepath.Join(d, "s"), "")
	tree(t, d, map[string]string{"s/a": "someone else"})
	if errs := PutBack(j.Moved); len(errs) != 1 {
		t.Error(errs)
	}
	want(t, d, "s/ s/a=someone else s/b/ s/b/c=2 t/ t/a=1")
}

func TestTrash(t *testing.T) {
	d := t.TempDir()
	t.Setenv("XDG_DATA_HOME", filepath.Join(d, "data"))
	tree(t, d, map[string]string{"w/a b%.txt": "1", "w/dir/x": "2", "w/l": "->nowhere"})
	var all []*Trashed
	for _, n := range []string{"a b%.txt", "dir", "l"} {
		e, err := Trash(filepath.Join(d, "w", n))
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, e)
	}
	want(t, filepath.Join(d, "w"), "")
	tree(t, d, map[string]string{"w/a b%.txt": "again"})
	if _, err := Trash(filepath.Join(d, "w/a b%.txt")); err != nil { // the same name twice
		t.Fatal(err)
	}
	list := ListTrash()
	mine := slices.DeleteFunc(list, func(e *Trashed) bool { return !strings.HasPrefix(e.Original, d) })
	if len(mine) != 4 {
		t.Fatalf("%d things in the trash", len(mine))
	}
	for _, e := range all {
		if err := e.Restore(); err != nil {
			t.Error(err)
		}
	}
	want(t, filepath.Join(d, "w"), "a b%.txt=1 dir/ dir/x=2 l->nowhere")
	for _, e := range mine {
		if _, err := os.Lstat(e.Path); err == nil {
			if e.Restore() == nil {
				t.Error("an existing file was replaced")
			}
			if err := e.Delete(); err != nil {
				t.Error(err)
			}
		}
	}
	want(t, filepath.Join(d, "data/Trash"), "files/ info/")
	if _, err := Trash(filepath.Join(d, "data")); err == nil {
		t.Error("the trash went into itself")
	}
}

func TestTrashOnOtherDisk(t *testing.T) {
	o := otherDisk(t)
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	tree(t, o, map[string]string{"x": "1"})
	e, err := Trash(filepath.Join(o, "x"))
	if err != nil {
		t.Skip(err) // the disk may not be ours
	}
	if strings.HasPrefix(e.Path, homeTrash()) {
		t.Error("it was copied to the trash at home")
	}
	found := slices.ContainsFunc(ListTrash(), func(l *Trashed) bool { return l.Path == e.Path && l.Original == filepath.Join(o, "x") })
	if !found {
		t.Error("it is not in the list")
	}
	if err := e.Restore(); err != nil {
		t.Error(err)
	}
	want(t, o, "x=1")
}

func TestDelete(t *testing.T) {
	d := t.TempDir()
	tree(t, d, map[string]string{"a/x": "1", "keep/y": "2", "a/link": "->../keep"})
	if errs := Delete(context.Background(), []string{filepath.Join(d, "a"), filepath.Join(d, "none")}); len(errs) != 1 {
		t.Error(errs)
	}
	want(t, d, "keep/ keep/y=2") // links are not followed
	if errs := Delete(context.Background(), []string{"/proc/self"}); len(errs) == 0 {
		t.Error("deleted /proc/self")
	}
	if !mountInside("/dev") {
		t.Error("/dev/shm was not noticed")
	}
}

func BenchmarkManyFiles(b *testing.B) {
	d := b.TempDir()
	for i := range 2000 {
		os.WriteFile(filepath.Join(d, fmt.Sprint(i)), []byte("x"), 0o600)
	}
	for b.Loop() {
		to := b.TempDir()
		run(always(Stop), false, to, d)
	}
}
