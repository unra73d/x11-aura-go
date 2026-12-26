package ui

import (
	"image"
	_ "image/png"
	"os"
	"strings"

	"golang.org/x/image/draw"
)

func LoadIcon(path string, size int) *image.RGBA {
	if path == "" {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	if strings.HasSuffix(path, ".svg") {
		img, err := DrawSVG(f, size)
		if err != nil {
			return nil
		}
		return img
	}
	src, _, err := image.Decode(f)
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
	draw.CatmullRom.Scale(dst, at, src, b, draw.Src, nil)
	return dst
}
