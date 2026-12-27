package ui

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"syscall"

	"github.com/unra73d/x11-aura-go/internal/pix"
)

// maxPixels is for photos and wallpapers: more would take too much memory.
const maxPixels = 120e6

// ErrNoPicture is for a file that does not start like a picture that we know.
var ErrNoPicture = errors.New("this is not a picture")

// TooLarge is for a picture that says it has more pixels than allowed.
type TooLarge image.Point

func (t TooLarge) Error() string { return fmt.Sprintf("a picture of %d × %d is too large", t.X, t.Y) }

// OpenFile opens a normal file. It looks first, because to open a pipe can wait for ever.
func OpenFile(path string) (*os.File, error) {
	i, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !i.Mode().IsRegular() {
		return nil, fmt.Errorf("%s: this is not a normal file", path)
	}
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0) // it may have changed since
}

// ReadImage reads a picture file, turned as the camera was held.
func ReadImage(path string) (image.Image, error) { return ReadImageMax(path, maxPixels) }

// ReadImageMax is ReadImage with another limit for the pixels.
func ReadImageMax(path string, pixels int) (image.Image, error) {
	f, err := OpenFile(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	c, kind, err := image.DecodeConfig(f)
	switch {
	case err != nil:
		return nil, fmt.Errorf("%s: %w: %w", path, ErrNoPicture, err)
	case c.Width < 1 || c.Height < 1:
		return nil, fmt.Errorf("%s: the picture is empty", path)
	case float64(c.Width)*float64(c.Height) > float64(pixels):
		return nil, fmt.Errorf("%s: %w", path, TooLarge{c.Width, c.Height})
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if kind == "jpeg" {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		if how := Orientation(f); how > 1 {
			return Orient(img, how), nil
		}
	}
	return img, nil
}

// Cover is the largest part from the middle of b that has the shape of size.
func Cover(b image.Rectangle, size image.Point) image.Rectangle {
	w, h := b.Dx(), b.Dy()
	if w*size.Y > h*size.X {
		w = max(1, h*size.X/size.Y)
	} else {
		h = max(1, w*size.Y/size.X)
	}
	at := b.Min.Add(image.Pt((b.Dx()-w)/2, (b.Dy()-h)/2))
	return image.Rectangle{Min: at, Max: at.Add(image.Pt(w, h))}
}

// Orient turns and mirrors like the EXIF number says, 1 to 8. An upright *image.RGBA is not copied.
func Orient(src image.Image, how int) *image.RGBA {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	rgba, _ := src.(*image.RGBA)
	if rgba != nil && b.Min != (image.Point{}) {
		rgba = nil
	}
	if how < 2 || how > 8 {
		if rgba == nil {
			rgba = image.NewRGBA(image.Rect(0, 0, w, h))
			convert(rgba, src, b.Min)
		}
		return rgba
	}
	dw, dh := w, h
	if how > 4 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	if rgba != nil {
		place(dst, rgba.Pix, rgba.Stride, w, h, how, 0, h)
		return dst
	}
	// Other kinds are converted a band at a time, so that there is no second copy of the whole picture.
	const high = 64
	band := image.NewRGBA(image.Rect(0, 0, w, min(h, high)))
	for y := 0; y < h; y += high {
		convert(band, src, b.Min.Add(image.Pt(0, y)))
		place(dst, band.Pix, band.Stride, w, h, how, y, min(h, y+high))
	}
	return dst
}

// convert fills dst with the part of src that starts at sp.
func convert(dst *image.RGBA, src image.Image, sp image.Point) {
	if photo, ok := src.(*image.YCbCr); ok {
		pix.Photo(dst, photo, sp)
		return
	}
	draw.Draw(dst, dst.Rect, src, sp, draw.Src)
}

// place puts the rows from..till of a picture of w × h where they belong in dst. pix starts with the row from.
func place(dst *image.RGBA, pix []uint8, stride, w, h, how, from, till int) {
	for y := from; y < till; y++ {
		// where the row lands, and the step from one of its pixels to the next
		var x0, y0, dx, dy int
		switch how {
		case 2:
			x0, y0, dx = w-1, y, -1
		case 3:
			x0, y0, dx = w-1, h-1-y, -1
		case 4:
			x0, y0, dx = 0, h-1-y, 1
		case 5:
			x0, y0, dy = y, 0, 1
		case 6:
			x0, y0, dy = h-1-y, 0, 1
		case 7:
			x0, y0, dy = h-1-y, w-1, -1
		case 8:
			x0, y0, dy = y, w-1, -1
		}
		to, step := y0*dst.Stride+x0*4, dy*dst.Stride+dx*4
		row := pix[(y-from)*stride:][:4*w]
		for i := 0; i < len(row); i += 4 {
			copy(dst.Pix[to:to+4], row[i:i+4])
			to += step
		}
	}
}

// Orientation finds in a JPEG file how the camera was held.
func Orientation(r io.ReadSeeker) int {
	r.Seek(2, io.SeekStart)
	for {
		var h [4]byte
		if _, err := io.ReadFull(r, h[:]); err != nil || h[0] != 0xff || h[1] == 0xda {
			return 1
		}
		n := int(binary.BigEndian.Uint16(h[2:])) - 2
		if n < 0 {
			return 1
		}
		if h[1] != 0xe1 {
			r.Seek(int64(n), io.SeekCurrent)
			continue
		}
		d := make([]byte, n)
		if _, err := io.ReadFull(r, d); err != nil {
			return 1
		}
		if len(d) < 14 || string(d[:6]) != "Exif\x00\x00" {
			continue
		}
		d = d[6:]
		var o binary.ByteOrder = binary.BigEndian
		if d[0] == 'I' {
			o = binary.LittleEndian
		}
		at := int64(o.Uint32(d[4:]))
		if at+2 > int64(len(d)) {
			return 1
		}
		d = d[at:]
		for range o.Uint16(d) {
			if len(d) < 14 {
				return 1
			}
			if o.Uint16(d[2:]) == 0x0112 {
				if v := int(o.Uint16(d[10:])); v >= 1 && v <= 8 {
					return v
				}
				return 1
			}
			d = d[12:]
		}
		return 1
	}
}
