package pic

import (
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

func write(t *testing.T, name string, b []byte) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestExif(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 80, 40))
	var b bytes.Buffer
	jpeg.Encode(&b, src, nil)
	exif := append([]byte("Exif\x00\x00II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00"), 0, 0, 0, 0)
	head := append([]byte{0xff, 0xd8, 0xff, 0xe1, 0, byte(len(exif) + 2)}, exif...)
	path := write(t, "a.jpg", append(head, b.Bytes()[2:]...))
	p, err := Load(path)
	if err != nil || p.Size != image.Pt(40, 80) || p.Whole().Rect.Max != p.Size {
		t.Fatal(p, err)
	}
	p.Turn(true)
	if p.Size != image.Pt(80, 40) {
		t.Fatal(p.Size)
	}
	if th, err := Thumb(path, 16); err != nil || th.Rect.Dx() != 16 {
		t.Fatal(err)
	}
}

func TestGIF(t *testing.T) {
	pal := color.Palette{color.Transparent, color.RGBA{R: 255, A: 255}, color.RGBA{B: 255, A: 255}}
	one, two := image.NewPaletted(image.Rect(0, 0, 4, 4), pal), image.NewPaletted(image.Rect(0, 0, 2, 4), pal)
	for i := range one.Pix {
		one.Pix[i] = 1
	}
	for i := range two.Pix {
		two.Pix[i] = 2
	}
	var b bytes.Buffer
	gif.EncodeAll(&b, &gif.GIF{Image: []*image.Paletted{one, two}, Delay: []int{5, 0}})
	p, err := Load(write(t, "a.gif", b.Bytes()))
	if err != nil || !p.Moves() || p.Whole().RGBAAt(0, 0).R != 255 {
		t.Fatal(err)
	}
	p.Turn(true)
	if d := p.Step(); d.Milliseconds() != 100 {
		t.Error(d)
	}
	if a, b := p.Whole().RGBAAt(0, 0), p.Whole().RGBAAt(0, 3); a.B != 255 || b.R != 255 { // the left half is now above
		t.Error(a, b)
	}
}

func TestBad(t *testing.T) {
	for name, data := range map[string]string{"a.png": "no", "a.jpg": "\xff\xd8\xff\xe1\x00\x00", "a.svg": "<svg", "a.gif": ""} {
		if _, err := Load(write(t, name, []byte(data))); err == nil {
			t.Error(name, "was read")
		}
	}
	if _, err := Load(t.TempDir()); err == nil {
		t.Error("a folder was read")
	}
}

func TestSVG(t *testing.T) {
	p, err := Load(write(t, "a.svg", []byte(`<svg viewBox="0 0 200 100"><rect width="200" height="100" fill="#f00"/></svg>`)))
	if err != nil || p.Size != image.Pt(200, 100) || p.Whole().Rect.Max != image.Pt(svgSize, svgSize/2) || !p.Opaque {
		t.Fatal(p.Size, p.Opaque, err)
	}
}

// A long animation would take gigabytes: only its first frame is shown.
func TestLongGIF(t *testing.T) {
	frame := image.NewPaletted(image.Rect(0, 0, 2000, 1000), color.Palette{color.Black, color.White})
	var one bytes.Buffer
	gif.EncodeAll(&one, &gif.GIF{Image: []*image.Paletted{frame, frame}, Delay: []int{5, 5}})
	b := one.Bytes()
	if n := framePixels(b); n != 2*(2000*1000+4096) {
		t.Fatal(n)
	}
	// Repeat the frame, from its control block to the end of its data.
	from := bytes.Index(b, []byte{0x21, 0xf9, 4})
	next := from + 1 + bytes.Index(b[from+1:], []byte{0x21, 0xf9, 4})
	long := append([]byte{}, b[:from]...)
	for range 160 {
		long = append(long, b[from:next]...)
	}
	long = append(long, 0x3b)
	p, err := Load(write(t, "long.gif", long))
	if err != nil || p.Moves() || p.Size != image.Pt(2000, 1000) {
		t.Fatal(p.Moves(), err)
	}
	// Cut off files must not end the count in a panic.
	for i := range 60 {
		framePixels(b[:i])
	}
}
