package ui

import (
	"bytes"
	"image"
	"io"
	"strings"

	"github.com/unra73d/x11-aura-go/internal/pix"
)

// Any program can name an icon file, in a notification for one, so these are limited.
const (
	maxIconPixels = 40e6 // a screenshot of several screens still fits
	maxIconSVG    = 4 << 20
)

// IconMenu is the SVG path of the menu button: three lines.
const IconMenu = `<path d="M5 7h14M5 12h14M5 17h14"/>`

func LoadIcon(path string, size int) *image.RGBA {
	if path == "" {
		return nil
	}
	if strings.HasSuffix(path, ".svg") {
		f, err := OpenFile(path)
		if err != nil {
			return nil
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, maxIconSVG+1))
		if err != nil || len(data) > maxIconSVG {
			return nil
		}
		if bytes.Contains(data, []byte("<pattern")) { // we would draw it black
			png := strings.TrimSuffix(strings.Replace(path, "/scalable/", "/48x48/", 1), ".svg") + ".png"
			if img := LoadIcon(png, size); img != nil {
				return img
			}
		}
		img, err := DrawSVG(bytes.NewReader(data), size)
		if err != nil {
			return nil
		}
		return img
	}
	src, err := ReadImageMax(path, maxIconPixels)
	if err != nil {
		return nil
	}
	return Fit(src, size)
}

// Fit scales src into a size x size square, keeping its aspect ratio.
func Fit(src image.Image, size int) *image.RGBA {
	b := src.Bounds()
	if b.Empty() {
		return nil
	}
	w, h := size, size
	if b.Dx() > b.Dy() {
		h = max(1, size*b.Dy()/b.Dx())
	} else {
		w = max(1, size*b.Dx()/b.Dy())
	}
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	at := image.Rect((size-w)/2, (size-h)/2, (size-w)/2+w, (size-h)/2+h)
	pix.Smooth(dst, at, src, b, false)
	return dst
}
