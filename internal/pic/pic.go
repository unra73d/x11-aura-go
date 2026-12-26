// Package pic reads pictures, also turned and moving ones, and scales them.
package pic

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	stddraw "image/draw"
	"image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/unra73d/x11-aura-go/internal/ui"
	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

const (
	maxPixels = 120e6
	svgSize   = 2048
)

// Known reports whether a file with this name can be a picture that we can show.
func Known(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".jpe", ".jfif", ".gif", ".webp", ".bmp", ".tif", ".tiff", ".svg":
		return true
	}
	return false
}

type Picture struct {
	Size   image.Point // as it is shown at 100 %
	Vector bool        // it can grow
	Opaque bool

	levels []*image.RGBA // each has half the size of the one before
	turns  int           // quarters to the right
	moving *moving
}

type moving struct {
	gif    *gif.GIF
	next   int
	canvas *image.RGBA
}

// open reads the picture as it is in the file, and how it must be turned.
func open(path string, svg int) (src image.Image, g *gif.GIF, size image.Point, turn int, err error) {
	i, err := os.Stat(path)
	if err != nil {
		return nil, nil, size, 0, err
	}
	if !i.Mode().IsRegular() {
		return nil, nil, size, 0, errors.New("this is not a normal file")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, size, 0, err
	}
	if strings.EqualFold(filepath.Ext(path), ".svg") {
		img, size, err := ui.DrawSVGWhole(bytes.NewReader(b), svg)
		return img, nil, size, 1, err
	}
	c, kind, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil {
		return nil, nil, size, 0, err
	}
	size = image.Pt(c.Width, c.Height)
	if size.X < 1 || size.Y < 1 {
		return nil, nil, size, 0, errors.New("the picture is empty")
	}
	if float64(size.X)*float64(size.Y) > maxPixels {
		return nil, nil, size, 0, fmt.Errorf("a picture of %d × %d is too large", size.X, size.Y)
	}
	if kind == "gif" {
		if g, err = gif.DecodeAll(bytes.NewReader(b)); err == nil && len(g.Image) > 1 {
			return g.Image[0], g, size, 1, nil
		} // a broken one may still have a first picture
	}
	src, _, err = image.Decode(bytes.NewReader(b))
	turn = 1
	if kind == "jpeg" {
		turn = orientation(b)
	}
	return src, nil, size, turn, err
}

// Load reads a file and prepares it for all sizes.
func Load(path string) (*Picture, error) {
	src, g, size, turn, err := open(path, svgSize)
	if err != nil {
		return nil, err
	}
	p := &Picture{Size: size, Vector: strings.EqualFold(filepath.Ext(path), ".svg")}
	if g != nil {
		p.moving = &moving{gif: g, canvas: image.NewRGBA(image.Rectangle{Max: size})}
		p.Step()
		return p, nil
	}
	img := orient(toRGBA(src), turn)
	if turn > 4 {
		p.Size = image.Pt(size.Y, size.X)
	}
	p.Opaque = img.Opaque()
	p.levels = []*image.RGBA{img}
	p.fill()
	return p, nil
}

func toRGBA(src image.Image) *image.RGBA {
	b := src.Bounds()
	if img, ok := src.(*image.RGBA); ok && b.Min == (image.Point{}) {
		return img
	}
	img := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	stddraw.Draw(img, img.Rect, src, b.Min, stddraw.Src)
	return img
}

// fill makes the smaller sizes.
func (p *Picture) fill() {
	for {
		l := p.levels[len(p.levels)-1]
		if min(l.Rect.Dx(), l.Rect.Dy()) < 64 {
			return
		}
		p.levels = append(p.levels, half(l))
	}
}

func half(src *image.RGBA) *image.RGBA {
	w, h := src.Rect.Dx()/2, src.Rect.Dy()/2
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		a := src.Pix[2*y*src.Stride:][:8*w]
		b := src.Pix[(2*y+1)*src.Stride:][:8*w]
		d := dst.Pix[y*dst.Stride:][:4*w]
		for i := 0; i < len(d); i += 4 {
			s, t := a[2*i:2*i+8], b[2*i:2*i+8]
			for c := range 4 {
				d[i+c] = uint8((int(s[c]) + int(s[c+4]) + int(t[c]) + int(t[c+4]) + 2) / 4)
			}
		}
	}
	return dst
}

// Small is the smallest version.
func (p *Picture) Small() *image.RGBA { return p.levels[len(p.levels)-1] }

// Whole is the picture in full size.
func (p *Picture) Whole() *image.RGBA { return p.levels[0] }

func (p *Picture) Moves() bool { return p.moving != nil }

// Step goes to the next picture of a moving one, and tells how long to show it.
func (p *Picture) Step() time.Duration {
	m := p.moving
	if m.next == 0 {
		clear(m.canvas.Pix)
	}
	f := m.gif.Image[m.next]
	var before []uint8
	how := byte(0)
	if m.next < len(m.gif.Disposal) {
		how = m.gif.Disposal[m.next]
	}
	if how == gif.DisposalPrevious {
		before = append(before, m.canvas.Pix...)
	}
	stddraw.Draw(m.canvas, f.Rect, f, f.Rect.Min, stddraw.Over)
	shown := image.NewRGBA(m.canvas.Rect)
	copy(shown.Pix, m.canvas.Pix)
	switch how {
	case gif.DisposalPrevious:
		copy(m.canvas.Pix, before)
	case gif.DisposalBackground:
		stddraw.Draw(m.canvas, f.Rect, image.Transparent, image.Point{}, stddraw.Src)
	}
	wait := 0
	if m.next < len(m.gif.Delay) {
		wait = m.gif.Delay[m.next]
	}
	if wait < 2 {
		wait = 10 // like browsers do
	}
	m.next = (m.next + 1) % len(m.gif.Image)
	p.Opaque = shown.Opaque()
	p.levels = []*image.RGBA{orient(shown, []int{1, 6, 3, 8}[p.turns])}
	p.fill()
	return time.Duration(wait) * 10 * time.Millisecond
}

// Turn turns the picture by a quarter. The file stays as it is.
func (p *Picture) Turn(right bool) {
	how, by := 8, 3
	if right {
		how, by = 6, 1
	}
	p.turns = (p.turns + by) % 4
	for i, l := range p.levels {
		p.levels[i] = orient(l, how)
	}
	p.Size = image.Pt(p.Size.Y, p.Size.X)
}

// Draw scales the picture into the place at, as far as that is in dst.
func (p *Picture) Draw(dst *image.RGBA, at image.Rectangle) {
	scale := float64(at.Dx()) / float64(p.levels[0].Rect.Dx())
	l := p.levels[min(len(p.levels)-1, max(0, int(math.Log2(1/scale)+.01)))]
	op := draw.Over
	if p.Opaque {
		op = draw.Src
	}
	switch {
	case l.Rect.Size() == at.Size():
		draw.Draw(dst, at, l, image.Point{}, op)
	case scale >= 4 && !p.Vector: // show the pixels
		draw.NearestNeighbor.Scale(dst, at, l, l.Rect, op, nil)
	default:
		draw.ApproxBiLinear.Scale(dst, at, l, l.Rect, op, nil)
	}
}

// Thumb makes a small square from the middle of a picture.
func Thumb(path string, size int) (*image.RGBA, error) {
	src, _, _, turn, err := open(path, 4*size)
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	n := min(b.Dx(), b.Dy())
	mid := b.Min.Add(b.Size().Sub(image.Pt(n, n)).Div(2))
	sr := image.Rectangle{Min: mid, Max: mid.Add(image.Pt(n, n))}
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	at := dst.Rect
	if n < size { // small ones stay small
		at = image.Rect((size-n)/2, (size-n)/2, (size-n)/2+n, (size-n)/2+n)
	}
	if n > 8*size {
		dst = half(half(shrink(src, sr, 4*size)))
	} else {
		draw.BiLinear.Scale(dst, at, src, sr, draw.Src, nil)
	}
	return orient(dst, turn), nil
}

// shrink takes single points, which is quick for large pictures.
func shrink(src image.Image, sr image.Rectangle, size int) *image.RGBA {
	dst := image.NewRGBA(image.Rect(0, 0, size, size))
	draw.ApproxBiLinear.Scale(dst, dst.Rect, src, sr, draw.Src, nil)
	return dst
}

// orient turns and mirrors like the EXIF number says, 1 to 8.
func orient(src *image.RGBA, how int) *image.RGBA {
	if how < 2 || how > 8 {
		return src
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	dw, dh := w, h
	if how > 4 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := range dh {
		// where the row starts, and the step from one pixel to the next
		var sx, sy, dx, dy int
		switch how {
		case 2:
			sx, sy, dx = w-1, y, -1
		case 3:
			sx, sy, dx = w-1, h-1-y, -1
		case 4:
			sx, sy, dx = 0, h-1-y, 1
		case 5:
			sx, sy, dy = y, 0, 1
		case 6:
			sx, sy, dy = y, h-1, -1
		case 7:
			sx, sy, dy = w-1-y, h-1, -1
		case 8:
			sx, sy, dy = w-1-y, 0, 1
		}
		from, step := sy*src.Stride+sx*4, dy*src.Stride+dx*4
		row := dst.Pix[y*dst.Stride:][:4*dw]
		for x := 0; x < len(row); x += 4 {
			copy(row[x:x+4], src.Pix[from:from+4])
			from += step
		}
	}
	return dst
}

// orientation finds in a JPEG file how the camera was held.
func orientation(b []byte) int {
	r := bytes.NewReader(b)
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
