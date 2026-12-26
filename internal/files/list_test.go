package files

import (
	"fmt"
	"github.com/unra73d/x11-aura-go/internal/fileops"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestNatural(t *testing.T) {
	want := strings.Fields("_x 1 01 2 9a 10 a a1 a2 a10 a10b b г ґ д е є и і ї й я")
	got := slices.Clone(want)
	slices.Reverse(got)
	slices.SortFunc(got, fileops.Natural)
	if !slices.Equal(got, want) {
		t.Errorf("got  %v\nwant %v", got, want)
	}
}

func read(t testing.TB, dir string) (list []*entry, err error) {
	got := make(chan bool, 1)
	go readFolder(dir, order{by: "name"}, nil, func(l []*entry, done bool, e error) {
		if done {
			list, err = l, e
			got <- true
		}
	})
	select {
	case <-got:
	case <-time.After(20 * time.Second):
		t.Fatal("reading did not end")
	}
	return
}

func TestReadFolder(t *testing.T) {
	d := t.TempDir()
	os.Mkdir(filepath.Join(d, "z"), 0o700)
	os.WriteFile(filepath.Join(d, "a"), []byte("123"), 0o600)
	os.Symlink("z", filepath.Join(d, "link"))
	os.Symlink("none", filepath.Join(d, "broken"))
	l, err := read(t, d)
	var s []string
	for _, e := range l {
		s = append(s, fmt.Sprintf("%s%v%v", e.name, e.dir, e.link))
	}
	if err != nil || strings.Join(s, " ") != "linktruetrue ztruefalse afalsefalse brokenfalsetrue" {
		t.Error(err, s)
	}
	if _, err := read(t, filepath.Join(d, "none")); err == nil {
		t.Error("a missing folder is no error")
	}
}

func TestWatch(t *testing.T) {
	d := t.TempDir()
	n := make(chan bool, 10)
	stop := watch(d, func() { n <- true })
	os.WriteFile(filepath.Join(d, "a"), nil, 0o600)
	select {
	case <-n:
	case <-time.After(5 * time.Second):
		t.Error("the change was not seen")
	}
	stop()
}

func BenchmarkFolder100000(b *testing.B) {
	d := b.TempDir()
	for i := range 100000 {
		f, _ := os.Create(filepath.Join(d, fmt.Sprintf("file %d.txt", i)))
		f.Close()
	}
	for b.Loop() {
		read(b, d)
	}
}

func TestMixedOrder(t *testing.T) {
	names := func(o order) string {
		l := []*entry{{name: "c", low: "c", dir: true}, {name: "b", low: "b"}, {name: "a", low: "a", dir: true}}
		o.sort(l)
		return l[0].name + l[1].name + l[2].name
	}
	if got := names(order{by: "name"}); got != "acb" {
		t.Error(got)
	}
	if got := names(order{by: "name", mixed: true}); got != "abc" {
		t.Error(got)
	}
}

func TestOptions(t *testing.T) {
	c := &Config{}
	for k, v := range map[string]string{"folders_first": "false", "one_click": "true", "hidden": "true"} {
		if err := c.set(k, v); err != nil {
			t.Error(err)
		}
	}
	if !c.Order.mixed || !c.OneClick || !c.Hidden {
		t.Errorf("%+v", c)
	}
}
