package sky

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/light"
)

// The same computer and user must get the same picture, to the last pixel, however many processors draw it.
func TestAlwaysTheSame(t *testing.T) {
	size := image.Pt(480, 270)
	one := Draw("aura", Seed{1}, light.Spectrum, size)
	was := runtime.GOMAXPROCS(1)
	again := Draw("aura", Seed{1}, light.Spectrum, size)
	runtime.GOMAXPROCS(was)
	if !bytes.Equal(one.Pix, again.Pix) {
		t.Error("the picture has changed")
	}
	if other := Draw("aura", Seed{2}, light.Spectrum, size); bytes.Equal(one.Pix, other.Pix) {
		t.Error("another seed gives the same picture")
	}
	// If this fails, all users would get a new sky after an update. Other processors may round differently.
	if got := fmt.Sprintf("%x", sha256.Sum256(one.Pix))[:16]; runtime.GOARCH == "amd64" && got != known {
		t.Error("the sky of everybody has changed:", got)
	}
}

const known = "22d9ed63dbd6d0ae"

func TestSeed(t *testing.T) {
	root := t.TempDir()
	put := func(path, s string) {
		p := filepath.Join(root, path)
		os.MkdirAll(filepath.Dir(p), 0o700)
		os.WriteFile(p, []byte(s+"\n"), 0o600)
	}
	put("sys/class/dmi/id/board_name", "B1")
	put("etc/machine-id", "abc")
	a := seedOf(root, "ann")
	if a != seedOf(root, "ann") || a == seedOf(root, "bob") {
		t.Fatal("the seed must depend on the user, and on nothing that changes")
	}
	put("sys/block/nvme0n1/device/serial", "S1")
	b := seedOf(root, "ann")
	put("etc/machine-id", "installed again")
	if a == b || b != seedOf(root, "ann") {
		t.Fatal("the hardware must come before the system")
	}
	put("sys/class/net/eth0/address", "00:11")
	put("sys/class/net/eth0/addr_assign_type", "0")
	put("sys/class/net/eth0/device/vendor", "1")
	c := seedOf(root, "ann")
	put("sys/class/net/aaa0/address", "a virtual one")
	put("sys/block/nvme0n1/device/serial", "a new disk")
	if c == b || c != seedOf(root, "ann") {
		t.Fatal("the board must come before the disk")
	}
	if Own() != Own() {
		t.Fatal("not the same here")
	}
}

func TestPicture(t *testing.T) {
	p := strings.TrimSuffix(os.Getenv("PICTURE"), ".png")
	if p == "" {
		t.Skip()
	}
	th, _ := conf.LoadTheme()
	for _, l := range Looks {
		save(p+"-"+l.Name+".png", Draw(l.Name, Own(), light.Of(th), image.Pt(1920, 1080)))
	}
	sheet := image.NewRGBA(image.Rect(0, 0, 1920, 1080))
	for i := range 9 { // others would get these
		img := Draw(Looks[i/6].Name, Seed{byte(40 + i)}, light.Spectrum, image.Pt(640, 360))
		draw.Draw(sheet, img.Rect.Add(image.Pt(i%3*640, i/3*360)), img, image.Point{}, draw.Src)
	}
	save(p+"-others.png", sheet)
}

func save(p string, img image.Image) {
	f, _ := os.Create(p)
	defer f.Close()
	png.Encode(f, img)
}

func BenchmarkFullScreen(b *testing.B) {
	for b.Loop() {
		Draw("aura", Seed{1}, light.Spectrum, image.Pt(1920, 1080))
	}
}
