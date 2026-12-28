package run

import (
	"bytes"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
)

// sideways is a JPEG of 80 × 40 from a camera that was held on its side.
func sideways(t *testing.T) string {
	var b bytes.Buffer
	jpeg.Encode(&b, image.NewGray(image.Rect(0, 0, 80, 40)), nil)
	exif := []byte("Exif\x00\x00II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00\x00")
	head := append([]byte{0xff, 0xd8, 0xff, 0xe1, 0, byte(len(exif) + 2)}, exif...)
	p := filepath.Join(t.TempDir(), "a.jpg")
	if err := os.WriteFile(p, append(head, b.Bytes()[2:]...), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestThumbTurned(t *testing.T) {
	if img := thumb(sideways(t), 32); img == nil || img.Rect.Size() != image.Pt(16, 32) {
		t.Fatal("not turned")
	}
}
