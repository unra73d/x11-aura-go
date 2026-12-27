package fileops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestLinkOntoItsTarget(t *testing.T) {
	for _, link := range []string{"../b/x", "absolute"} {
		for _, move := range []bool{false, true} {
			d := t.TempDir()
			to := link
			if to == "absolute" {
				to = filepath.Join(d, "b/x")
			}
			tree(t, d, map[string]string{"a/x": "->" + to, "b/x": "precious"})
			before := dump(d)
			j := run(always(Replace), move, filepath.Join(d, "b"), filepath.Join(d, "a/x"))
			if len(j.Errors) != 1 || !strings.Contains(j.Errors[0].Error(), "same file") {
				t.Error(move, j.Errors)
			}
			want(t, d, before)
		}
	}
}

func TestLongName(t *testing.T) {
	d := t.TempDir()
	name := strings.Repeat("ї", 125) + ".txt" // 254 bytes
	tree(t, d, map[string]string{name: "1"})
	clean(t, run(never(t), false, d, filepath.Join(d, name)))
	j := run(never(t), false, d, filepath.Join(d, name))
	clean(t, j)
	if len(j.Made) != 1 {
		t.Fatal(j.Made)
	}
	made := filepath.Base(j.Made[0])
	if len(made) > 255 || !utf8.ValidString(made) || !strings.HasSuffix(made, " (3).txt") {
		t.Errorf("%d bytes: %s", len(made), made)
	}
	// An ending that is too long to be one is cut too.
	long := "a." + strings.Repeat("x", 250)
	tree(t, d, map[string]string{long: "1"})
	clean(t, run(never(t), false, d, filepath.Join(d, long)))
}

func TestFreeGivesUp(t *testing.T) {
	d := t.TempDir()
	if _, err := free(filepath.Join(d, strings.Repeat("x", 300))); err == nil {
		t.Error("no error for a name that cannot be")
	}
	if os.Getuid() == 0 {
		return
	}
	os.Mkdir(filepath.Join(d, "shut"), 0)
	defer os.Chmod(filepath.Join(d, "shut"), 0o700)
	if _, err := free(filepath.Join(d, "shut/x")); err == nil {
		t.Error("no error for a folder that cannot be looked into")
	}
}

// watchSync replaces the writing to the disk for the length of a test.
func watchSync(t *testing.T, f func(*os.File) error) {
	old := syncDisk
	syncDisk = f
	t.Cleanup(func() { syncDisk = old })
}

func TestOtherDiskSyncsOnceBeforeRemoving(t *testing.T) {
	d, o := t.TempDir(), otherDisk(t)
	tree(t, d, map[string]string{"a/x": "1", "a/sub/y": "2", "f": "3", "g": "4", "m/in": "5", "m/sub/z": "6"})
	tree(t, o, map[string]string{"m/sub/old": "0"})
	all, syncs := dump(d), 0
	watchSync(t, func(*os.File) error {
		syncs++
		if got := dump(d); got != all {
			t.Errorf("removed before the sync: %s", got)
		}
		return nil
	})
	j := run(always(Replace), true, o, filepath.Join(d, "a"), filepath.Join(d, "f"), filepath.Join(d, "g"), filepath.Join(d, "m"))
	clean(t, j)
	if syncs != 1 {
		t.Errorf("%d syncs", syncs)
	}
	want(t, d, "")
	want(t, o, "a/ a/sub/ a/sub/y=2 a/x=1 f=3 g=4 m/ m/in=5 m/sub/ m/sub/old=0 m/sub/z=6")
	if p := j.Progress(); p.FilesDone != p.Files || p.BytesDone != p.Bytes {
		t.Errorf("%+v", p)
	}
}

func TestOtherDiskKeepsOriginalsIfSyncFails(t *testing.T) {
	d, o := t.TempDir(), otherDisk(t)
	tree(t, d, map[string]string{"a/x": "1", "f": "3"})
	before := dump(d)
	watchSync(t, func(*os.File) error { return errors.New("broken disk") })
	j := run(never(t), true, o, filepath.Join(d, "a"), filepath.Join(d, "f"))
	if len(j.Errors) != 1 {
		t.Error(j.Errors)
	}
	want(t, d, before)
}

func TestOtherDiskKeepsWhatChanged(t *testing.T) {
	d, o := t.TempDir(), otherDisk(t)
	tree(t, d, map[string]string{"a/x": "1", "a/sub/y": "2"})
	watchSync(t, func(*os.File) error {
		return os.WriteFile(filepath.Join(d, "a/sub/y"), []byte("newer"), 0o644)
	})
	j := run(never(t), true, o, filepath.Join(d, "a"))
	if len(j.Errors) != 1 {
		t.Error(j.Errors)
	}
	want(t, d, "a/ a/sub/ a/sub/y=newer")
}

func TestStoppedMoveToOtherDisk(t *testing.T) {
	d, o := t.TempDir(), otherDisk(t)
	tree(t, d, map[string]string{"a": "1", "b": "2"})
	tree(t, o, map[string]string{"b": "old"})
	ctx, cancel := context.WithCancel(context.Background())
	j := New(ctx, func(Conflict) (Answer, bool) { cancel(); return Stop, false })
	j.Run([]string{filepath.Join(d, "a"), filepath.Join(d, "b")}, o, true)
	clean(t, j)
	want(t, d, "b=2")
	want(t, o, "a=1 b=old")
}

func TestMountPoints(t *testing.T) {
	got := mountPoints("36 35 98:0 /mnt1 /mnt/a\\040b rw shared:1 - ext3 /dev/root rw\n37 35 98:0 / /x\\134y rw - ext4 /dev/sda rw\n")
	if !slices.Equal(got, []string{"/mnt/a b", `/x\y`}) {
		t.Errorf("%q", got)
	}
}

// A folder of the same disk that is mounted again shows only in the list of mounts.
func TestBindMount(t *testing.T) {
	d := t.TempDir()
	d, err := filepath.EvalSymlinks(d)
	if err != nil {
		t.Fatal(err)
	}
	tree(t, d, map[string]string{"a/b c/x": "1", "link": "->a"})
	list := filepath.Join(t.TempDir(), "mountinfo")
	os.WriteFile(list, []byte("36 35 8:1 /src "+d+"/a/b\\040c rw - ext4 /dev/sda1 rw\n"), 0o600)
	old := mountInfo
	mountInfo = list
	defer func() { mountInfo = old }()
	for _, p := range []string{"a", "a/b c", "link/b c"} {
		if errs := Delete(context.Background(), []string{filepath.Join(d, p)}); len(errs) != 1 {
			t.Error(p, errs)
		}
	}
	want(t, d, "a/ a/b c/ a/b c/x=1 link->a")
}
