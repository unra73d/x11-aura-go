package get

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGet(t *testing.T) {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	w := tar.NewWriter(z)
	for name, text := range map[string]string{"top/a": "one", "top/../../evil": "x", "top/b": "two"} {
		w.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Size: int64(len(text)), Mode: 0o644})
		w.Write([]byte(text))
	}
	w.Close()
	z.Close()
	ranged := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ranged = ranged || r.Header.Get("Range") != ""
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(b.Bytes()))
	}))
	defer srv.Close()
	f := file{url: srv.URL + "/x.tgz", sum: fmt.Sprintf("%x", sha256.Sum256(b.Bytes())), size: int64(b.Len()), take: [][2]string{{"a", "lib/a"}}}
	off := false
	g := &getter{dir: t.TempDir(), tmp: filepath.Join(t.TempDir(), "new"), tell: func(string, int) {}, off: func() bool { return off }}
	os.MkdirAll(g.tmp, 0o700)
	os.WriteFile(filepath.Join(g.tmp, "x.tgz.part"), b.Bytes()[:20], 0o600)
	if err := g.get(part{files: []file{f}}); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(g.dir, "lib/a")); string(got) != "one" || !ranged {
		t.Errorf("got %q, resumed %v", got, ranged)
	}
	f.take, f.sum = [][2]string{{"b", "b"}}, "bad"
	if err := g.get(part{files: []file{f}}); !errors.Is(err, errSum) {
		t.Error("a damaged file: ", err)
	}
	off, g.checked = true, time.Time{}
	if err := g.get(part{files: []file{f}}); !errors.Is(err, errOff) {
		t.Error("turned off: ", err)
	}
}
