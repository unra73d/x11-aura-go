package sky

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/unra73d/x11-aura-go/internal/light"
)

func TestKept(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "sky")
	size := image.Pt(160, 90)
	get := func(strong float64) *image.RGBA {
		return Kept(dir, Live, Seed{1}, light.Spectrum, size, strong)
	}
	files := func() []string {
		l, _ := filepath.Glob(filepath.Join(dir, "*"))
		return l
	}
	first := get(1)
	if want := Draw(Live, Seed{1}, light.Spectrum, size); !bytes.Equal(first.Pix, want.Pix) {
		t.Error("it is not the same sky")
	}
	if len(files()) != 1 {
		t.Fatal("files: ", files())
	}
	if !bytes.Equal(get(1).Pix, first.Pix) || len(files()) != 1 {
		t.Error("the second time is another sky")
	}
	os.WriteFile(files()[0], []byte("broken"), 0o600)
	if !bytes.Equal(get(1).Pix, first.Pix) {
		t.Error("a broken file is used")
	}
	for i := range most + 3 {
		get(2 + float64(i))
	}
	if len(files()) != most {
		t.Errorf("%d files are left", len(files()))
	}
}

// Kept pictures live on after an update, so a change of the drawing needs another number.
func TestDrawing(t *testing.T) {
	if runtime.GOARCH != "amd64" {
		t.Skip("others may round in another way")
	}
	h := sha256.New()
	for _, name := range []string{"aura", "aura-silk", Live} {
		h.Write(Draw(name, Seed{1}, light.Spectrum, image.Pt(160, 90)).Pix)
	}
	if got := fmt.Sprintf("%d %x", drawing, h.Sum(nil)[:6]); got != map[bool]string{false: "1 981f0fe4047d", true: "1 02c71917df43"}[fast] {
		t.Errorf("the sky looks different: raise the number called drawing, and put %q here", got)
	}
}

func TestRough(t *testing.T) {
	size := image.Pt(320, 180)
	if Ready(t.TempDir(), Live, Seed{1}, light.Spectrum, size, 1) {
		t.Error("nothing is kept there")
	}
	a, b := Rough(Live, Seed{1}, light.Spectrum, size), Draw(Live, Seed{1}, light.Spectrum, size)
	far := 0
	for i := range a.Pix {
		far += max(int(a.Pix[i])-int(b.Pix[i]), int(b.Pix[i])-int(a.Pix[i]))
	}
	if far /= len(a.Pix); far > 8 {
		t.Error("it is another sky: ", far)
	}
}

func BenchmarkRough(b *testing.B) {
	for b.Loop() {
		Rough(Live, Seed{1}, light.Spectrum, image.Pt(1920, 1080))
	}
}

func BenchmarkKept(b *testing.B) {
	dir := b.TempDir()
	for b.Loop() {
		Kept(dir, Live, Seed{1}, light.Spectrum, image.Pt(1920, 1080), 1)
	}
}
