package settings

import (
	"bytes"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

// A phone photo must stand upright in the list of wallpapers.
func TestSmallPicture(t *testing.T) {
	src := image.NewGray(image.Rect(0, 0, 80, 40))
	for i := range src.Pix {
		if i%80 < 40 {
			src.Pix[i] = 255 // the left half is white
		}
	}
	var b bytes.Buffer
	jpeg.Encode(&b, src, nil)
	// The camera says: turn to the right.
	exif := []byte("Exif\x00\x00II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00\x00")
	head := append([]byte{0xff, 0xd8, 0xff, 0xe1, 0, byte(len(exif) + 2)}, exif...)
	p := filepath.Join(t.TempDir(), "a.jpg")
	if err := os.WriteFile(p, append(head, b.Bytes()[2:]...), 0o600); err != nil {
		t.Fatal(err)
	}
	img := smallPicture(p, image.Pt(10, 20))
	if img == nil || img.RGBAAt(8, 2).R < 200 || img.RGBAAt(2, 17).R > 50 { // the white half is now above
		t.Fatal("not turned")
	}
}
