package sky

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"math"
	"math/rand/v2"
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
	if got := fmt.Sprintf("%x", sha256.Sum256(one.Pix))[:16]; runtime.GOARCH == "amd64" && got != known[fast] {
		t.Error("the sky of everybody has changed:", got)
	}
}

// The fast code rounds in another way: a few bytes in ten thousand differ by 1.
var known = map[bool]string{false: "dbd7cc3bd6529bca", true: "64dd4bb068f6d793"}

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

func TestTone(t *testing.T) {
	for v := 1e-7; v < 40; v *= 1.0007 {
		if d := math.Abs(tone(v) - exactTone(v)); d > .02 {
			t.Fatalf("tone(%v) is off by %v", v, d)
		}
	}
	if tone(0) != 0 || tone(-1) != 0 {
		t.Error("no light must be black")
	}
}

// The fast code gives nearly the same light as the plain one.
func TestFollow(t *testing.T) {
	if !fast {
		t.Skip("only the plain code runs here")
	}
	n := newNoise(dice{rand.NewChaCha8(Seed{3})})
	worst, lit := 0., 0
	for i := range 4000 {
		up := .95 * float64(i%50) / 50
		p := path{u: .85 * (float64(i/50)/40 - 1), near: 1 / (up*1.35 + .27), sin: math.Sin(.4), cos: math.Cos(.4), ox: 150, oz: 190, shift: float64(i%7) / 7}
		a, wideA := p.followFast(n)
		b, wideB := p.followPlain(n)
		worst = max(worst, math.Abs(wideA-wideB))
		for k := range a {
			worst = max(worst, math.Abs(a[k]-b[k])*.17)
		}
		if b[0] > .1 {
			lit++
		}
	}
	if worst > 2e-3 || lit == 0 {
		t.Errorf("differs by %v, %d points are lit", worst, lit)
	}
}
