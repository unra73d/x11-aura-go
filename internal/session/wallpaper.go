package session

import (
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"log"
	"os"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/light"
	"github.com/unra73d/x11-aura-go/internal/sky"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"golang.org/x/image/draw"
)

// drawWallpaper fills every monitor with the picture, cropped to its shape. The
// picture stays in the X server after this program ends.
func drawWallpaper(cfg *Config) error {
	x, err := ui.Open()
	if err != nil {
		return err
	}
	defer x.Close()
	s := xproto.Setup(x.Conn).DefaultScreen(x.Conn)
	if s.RootDepth != 24 && s.RootDepth != 32 {
		return fmt.Errorf("the screen has %d bits per pixel, and only 24 are supported", s.RootDepth)
	}
	all := x.Whole()
	img := image.NewRGBA(all)
	draw.Draw(img, all, image.NewUniform(cfg.Color), image.Point{}, draw.Src)
	switch {
	case cfg.Wallpaper == "":
	case sky.Is(cfg.Wallpaper):
		theme, err := conf.LoadTheme()
		if err != nil {
			log.Print(err)
		}
		done := map[image.Point]*image.RGBA{} // monitors of the same size
		for _, m := range x.Screens() {
			if done[m.Size()] == nil {
				done[m.Size()] = sky.Draw(cfg.Wallpaper, sky.Own(), light.Of(theme), m.Size())
			}
			draw.Draw(img, m, done[m.Size()], image.Point{}, draw.Src)
		}
	default:
		if src, err := readImage(cfg.Wallpaper); err != nil {
			log.Print(err)
		} else {
			for _, m := range x.Screens() {
				draw.CatmullRom.Scale(img, m, src, cover(src.Bounds(), m.Size()), draw.Over, nil)
			}
		}
	}
	pix, err := xproto.NewPixmapId(x.Conn)
	if err != nil {
		return err
	}
	xproto.CreatePixmap(x.Conn, s.RootDepth, pix, xproto.Drawable(x.Root), uint16(all.Dx()), uint16(all.Dy()))
	gc, _ := xproto.NewGcontextId(x.Conn)
	xproto.CreateGC(x.Conn, gc, xproto.Drawable(pix), 0, nil)
	x.PutDepth(xproto.Window(pix), gc, img, s.RootDepth)

	old := x.Prop32(x.Root, "ESETROOT_PMAP_ID")
	// Compositors and transparent terminals look for the picture here.
	x.Set32(x.Root, "_XROOTPMAP_ID", xproto.AtomPixmap, uint32(pix))
	x.Set32(x.Root, "ESETROOT_PMAP_ID", xproto.AtomPixmap, uint32(pix))
	xproto.ChangeWindowAttributes(x.Conn, x.Root, xproto.CwBackPixmap, []uint32{uint32(pix)})
	xproto.ClearArea(x.Conn, false, x.Root, 0, 0, 0, 0)
	xproto.SetCloseDownMode(x.Conn, xproto.CloseDownRetainPermanent)
	if len(old) > 0 && old[0] != 0 {
		xproto.KillClient(x.Conn, old[0]) // frees the one before
	}
	x.Sync()
	return nil
}

func readImage(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return img, nil
}

// cover is the largest part from the middle of b that has the shape of size.
func cover(b image.Rectangle, size image.Point) image.Rectangle {
	w, h := b.Dx(), b.Dy()
	if w*size.Y > h*size.X {
		w = max(1, h*size.X/size.Y)
	} else {
		h = max(1, w*size.Y/size.X)
	}
	at := b.Min.Add(image.Pt((b.Dx()-w)/2, (b.Dy()-h)/2))
	return image.Rectangle{Min: at, Max: at.Add(image.Pt(w, h))}
}
