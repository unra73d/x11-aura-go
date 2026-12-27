package ui

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// turned is a JPEG file that says how the camera was held.
func turned(t testing.TB, src image.Image, how byte) []byte {
	var b bytes.Buffer
	if err := jpeg.Encode(&b, src, &jpeg.Options{Quality: 100}); err != nil {
		t.Fatal(err)
	}
	exif := []byte("Exif\x00\x00II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00")
	exif[6+18] = how
	head := append([]byte{0xff, 0xd8, 0xff, 0xe1, 0, byte(len(exif) + 2)}, exif...)
	return append(head, b.Bytes()[2:]...)
}

func file(t testing.TB, name string, b []byte) string {
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// huge is a small PNG file that says it is very large.
func huge() []byte {
	var b bytes.Buffer
	png.Encode(&b, image.NewGray(image.Rect(0, 0, 1, 1)))
	d := b.Bytes()
	binary.BigEndian.PutUint32(d[16:], 100000)
	binary.BigEndian.PutUint32(d[20:], 100000)
	binary.BigEndian.PutUint32(d[29:], crc32.ChecksumIEEE(d[12:29]))
	return d
}

// All eight ways to hold a camera must give the same picture, from any kind of picture.
func TestOrient(t *testing.T) {
	want := image.NewRGBA(image.Rect(0, 0, 130, 70))
	for i := range want.Pix {
		want.Pix[i] = uint8(i*7 + i/251)
		if i%4 == 3 {
			want.Pix[i] = 255
		}
	}
	back := []int{0, 1, 2, 3, 4, 5, 8, 7, 6}
	for how := 1; how <= 8; how++ {
		one := Orient(want, how)
		got := Orient(one, back[how])
		if got.Rect != want.Rect || !bytes.Equal(got.Pix, want.Pix) {
			t.Error("wrong", how)
		}
		// NRGBA goes the way of the kinds that are not RGBA, in bands.
		other := &image.NRGBA{Pix: want.Pix, Stride: want.Stride, Rect: want.Rect}
		if o := Orient(other, how); o.Rect != one.Rect || !bytes.Equal(o.Pix, one.Pix) {
			t.Error("wrong in bands", how)
		}
	}
	if r := Orient(want, 6); r.RGBAAt(69, 0) != want.RGBAAt(0, 0) {
		t.Error("6 must turn to the right")
	}
	if Orient(want, 1) != want {
		t.Error("an upright picture was copied")
	}
}

func TestReadImage(t *testing.T) {
	src := image.NewGray(image.Rect(0, 0, 80, 40))
	for y := range 40 {
		for x := range 40 {
			src.SetGray(x, y, color.Gray{255}) // the left half is white
		}
	}
	img, err := ReadImage(file(t, "a.jpg", turned(t, src, 6)))
	if err != nil || img.Bounds() != image.Rect(0, 0, 40, 80) {
		t.Fatal(img, err)
	}
	if top, _, _, _ := img.At(20, 10).RGBA(); top < 0xf000 {
		t.Error("turned the wrong way")
	}
	img, err = ReadImage(file(t, "b.jpg", turned(t, src, 1)))
	if _, ok := img.(*image.Gray); err != nil || !ok {
		t.Error("an upright picture was converted", err)
	}
	var big TooLarge
	if _, err := ReadImage(file(t, "a.png", huge())); !errors.As(err, &big) || big.X != 100000 {
		t.Error(err)
	}
	if _, err := ReadImageMax(file(t, "c.jpg", turned(t, src, 1)), 100); !errors.As(err, &big) {
		t.Error(err)
	}
	if _, err := ReadImage(file(t, "a.txt", []byte("words"))); !errors.Is(err, ErrNoPicture) {
		t.Error(err)
	}
}

// A pipe in place of a picture must not make anything wait, and no file may take all memory.
func TestLoadIconBad(t *testing.T) {
	dir := t.TempDir()
	done := make(chan bool)
	for _, name := range []string{"a.png", "a.svg"} {
		p := filepath.Join(dir, name)
		if err := syscall.Mkfifo(p, 0o600); err != nil {
			t.Fatal(err)
		}
		go func() {
			_, err := ReadImage(p)
			done <- LoadIcon(p, 16) == nil && err != nil
		}()
		select {
		case ok := <-done:
			if !ok {
				t.Error(name, "was read")
			}
		case <-time.After(5 * time.Second):
			t.Fatal(name, "waits")
		}
	}
	if LoadIcon(file(t, "b.png", huge()), 16) != nil {
		t.Error("a huge picture was read")
	}
	long := "<svg viewBox='0 0 1 1'><rect width='1' height='1'/>" + strings.Repeat(" ", maxIconSVG) + "</svg>"
	if LoadIcon(file(t, "b.svg", []byte(long)), 16) != nil {
		t.Error("a huge SVG was read")
	}
}

func FuzzOrientation(f *testing.F) {
	f.Add([]byte("\xff\xd8\xff\xe1\x00\x22Exif\x00\x00II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00"))
	f.Fuzz(func(t *testing.T, b []byte) { Orientation(bytes.NewReader(b)) })
}

func BenchmarkOrient(b *testing.B) {
	src := image.NewYCbCr(image.Rect(0, 0, 4000, 3000), image.YCbCrSubsampleRatio420)
	for _, how := range []int{1, 3, 6} {
		b.Run(fmt.Sprint(how), func(b *testing.B) {
			for b.Loop() {
				Orient(src, how)
			}
		})
	}
}
