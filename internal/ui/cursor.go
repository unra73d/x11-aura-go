package ui

import (
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/jezek/xgb/render"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
)

// OverText shows the text cursor over a window, or the usual one.
func (x *X) OverText(w xproto.Window, on bool) {
	if on == (x.overText == w) {
		return
	}
	x.overText = 0
	c := xproto.Cursor(0) // that of the window below
	if on {
		if x.textCursor == 0 {
			x.textCursor = x.Cursor(152, "text", "xterm")
		}
		x.overText, c = w, x.textCursor
	}
	xproto.ChangeWindowAttributes(x.Conn, w, xproto.CwCursor, []uint32{uint32(c)})
}

// Cursor takes a cursor from the theme of the user, or a plain one of the X server by its number.
func (x *X) Cursor(plain uint16, names ...string) xproto.Cursor {
	id, err := xproto.NewCursorId(x.Conn)
	if err != nil {
		return 0
	}
	if p := findCursor(conf.Home(), names); p != "" {
		if b, err := os.ReadFile(p); err == nil {
			if img, err := readCursor(b, 24); err == nil && x.makeCursor(id, img) == nil {
				return id
			}
		}
	}
	font, _ := xproto.NewFontId(x.Conn)
	xproto.OpenFont(x.Conn, font, 6, "cursor")
	xproto.CreateGlyphCursor(x.Conn, id, font, font, plain, plain+1, 0, 0, 0, 0xffff, 0xffff, 0xffff)
	xproto.CloseFont(x.Conn, font)
	return id
}

func (x *X) makeCursor(id xproto.Cursor, c *cursorImage) error {
	if err := render.Init(x.Conn); err != nil {
		return err
	}
	formats, err := render.QueryPictFormats(x.Conn).Reply()
	if err != nil {
		return err
	}
	i := slices.IndexFunc(formats.Formats, func(f render.Pictforminfo) bool {
		d := f.Direct
		return f.Depth == 32 && d.AlphaMask == 0xff && d.AlphaShift == 24 && d.RedShift == 16 && d.GreenShift == 8 && d.BlueShift == 0
	})
	if i < 0 {
		return errors.New("no format with transparency")
	}
	pix, _ := xproto.NewPixmapId(x.Conn)
	gc, _ := xproto.NewGcontextId(x.Conn)
	pic, _ := render.NewPictureId(x.Conn)
	xproto.CreatePixmap(x.Conn, 32, pix, xproto.Drawable(x.Root), c.w, c.h)
	xproto.CreateGC(x.Conn, gc, xproto.Drawable(pix), 0, nil)
	xproto.PutImage(x.Conn, xproto.ImageFormatZPixmap, xproto.Drawable(pix), gc, c.w, c.h, 0, 0, 0, 32, c.pix)
	render.CreatePicture(x.Conn, pic, xproto.Drawable(pix), formats.Formats[i].Id, 0, nil)
	err = render.CreateCursorChecked(x.Conn, id, pic, c.x, c.y).Check()
	render.FreePicture(x.Conn, pic)
	xproto.FreeGC(x.Conn, gc)
	xproto.FreePixmap(x.Conn, pix)
	return err
}

// findCursor looks into the theme and into those that it inherits from.
func findCursor(home string, names []string) string {
	dirs := []string{filepath.Join(home, ".local/share/icons"), filepath.Join(home, ".icons"), "/usr/share/icons", "/usr/share/pixmaps"}
	themes := []string{os.Getenv("XCURSOR_THEME"), "default", "Adwaita"}
	seen := map[string]bool{"": true}
	for len(themes) > 0 {
		t := themes[0]
		themes = themes[1:]
		if seen[t] || strings.Contains(t, "/") {
			continue
		}
		seen[t] = true
		var next []string
		for _, d := range dirs {
			for _, n := range names {
				if p := filepath.Join(d, t, "cursors", n); fileExists(p) {
					return p
				}
			}
			b, _ := os.ReadFile(filepath.Join(d, t, "index.theme"))
			for l := range strings.Lines(string(b)) {
				if k, v, ok := strings.Cut(l, "="); ok && strings.TrimSpace(k) == "Inherits" {
					for _, s := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ';' }) {
						next = append(next, strings.TrimSpace(s))
					}
				}
			}
		}
		themes = append(next, themes...)
	}
	return ""
}

func fileExists(p string) bool { _, err := os.Stat(p); return err == nil }

type cursorImage struct {
	w, h, x, y uint16
	pix        []byte // as the X server wants it
}

// readCursor takes the picture of an Xcursor file that is nearest to a size.
func readCursor(b []byte, size int) (*cursorImage, error) {
	bad := errors.New("not a cursor")
	num := func(at int) int {
		if at < 0 || at+4 > len(b) {
			return -1
		}
		return int(binary.LittleEndian.Uint32(b[at:]))
	}
	if len(b) < 16 || string(b[:4]) != "Xcur" {
		return nil, bad
	}
	best, at := 1<<30, -1
	for i := range min(num(12), 1000) {
		e := num(4) + i*12
		if num(e) != 0xfffd0002 {
			continue
		}
		if d := max(num(e+4)-size, size-num(e+4)); d < best {
			best, at = d, num(e+8)
		}
	}
	if at < 0 {
		return nil, bad
	}
	w, h, x, y := num(at+16), num(at+20), num(at+24), num(at+28)
	from := at + 36
	if w < 1 || h < 1 || w > 256 || h > 256 || x < 0 || y < 0 || x >= w || y >= h || from+4*w*h > len(b) {
		return nil, bad
	}
	return &cursorImage{uint16(w), uint16(h), uint16(x), uint16(y), b[from : from+4*w*h]}, nil
}
