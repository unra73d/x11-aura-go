package sky

import (
	"bufio"
	"cmp"
	"crypto/sha256"
	"fmt"
	"image"
	"image/png"
	"log"
	"os"
	"path/filepath"
	"slices"

	"github.com/unra73d/x11-aura-go/internal/light"
	"golang.org/x/image/draw"
)

// drawing has to change when the same sky is drawn in another way, or the old pictures stay. A test watches it.
const drawing = 1

const most = 12 // pictures on the disk: the three of a sky that moves, for some monitors

// Folder is where drawn skies are kept.
func Folder() string {
	d, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(d, "aura", "sky")
}

// Kept is a picture like the ones from Draw and Pair, but drawn only once: that takes most of a second on all
// processors, and reading it a few hundredths.
func Kept(dir, name string, seed Seed, colors light.Palette, size image.Point, strong float64) *image.RGBA {
	p := file(dir, name, seed, colors, size, strong)
	if img := read(p, size); img != nil {
		return img
	}
	img := paint(name, seed, colors, size, strong)
	if dir != "" {
		if err := keep(p, img); err != nil {
			log.Print("the sky is not kept: ", err)
		}
	}
	return img
}

func file(dir, name string, seed Seed, colors light.Palette, size image.Point, strong float64) string {
	key := sha256.Sum256(fmt.Append(nil, drawing, name, seed, colors, size, strong))
	return filepath.Join(dir, fmt.Sprintf("%x.png", key[:12]))
}

// Ready reports whether Kept has this picture already.
func Ready(dir, name string, seed Seed, colors light.Palette, size image.Point, strong float64) bool {
	_, err := os.Stat(file(dir, name, seed, colors, size, strong))
	return err == nil
}

// Rough is the sky at once, but soft: a small picture made larger.
func Rough(name string, seed Seed, colors light.Palette, size image.Point) *image.RGBA {
	small := paint(name, seed, colors, image.Pt(max(1, size.X/5), max(1, size.Y/5)), 1)
	img := image.NewRGBA(image.Rectangle{Max: size})
	draw.ApproxBiLinear.Scale(img, img.Rect, small, small.Rect, draw.Src, nil)
	return img
}

func read(p string, size image.Point) *image.RGBA {
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	img, err := png.Decode(bufio.NewReaderSize(f, 1<<18))
	if err != nil {
		return nil
	}
	if img, ok := img.(*image.RGBA); ok && img.Rect == (image.Rectangle{Max: size}) {
		return img
	}
	return nil
}

func keep(p string, img image.Image) error {
	dir := filepath.Dir(p)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "new-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // does nothing after the rename
	w := bufio.NewWriter(f)
	err = cmp.Or((&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(w, img), w.Flush(), f.Close())
	if err != nil {
		return err
	}
	if err := os.Rename(f.Name(), p); err != nil {
		return err
	}
	old, _ := filepath.Glob(filepath.Join(dir, "*.png"))
	age := func(p string) int64 {
		if i, err := os.Stat(p); err == nil {
			return i.ModTime().UnixNano()
		}
		return 0
	}
	slices.SortFunc(old, func(a, b string) int { return cmp.Compare(age(b), age(a)) })
	for _, p := range old[min(most, len(old)):] {
		os.Remove(p)
	}
	return nil
}
