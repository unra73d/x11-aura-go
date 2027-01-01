package session

import (
	"fmt"
	"image"
	"log"
	"sync"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/light"
	"github.com/unra73d/x11-aura-go/internal/live"
	"github.com/unra73d/x11-aura-go/internal/pix"
	"github.com/unra73d/x11-aura-go/internal/sky"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"golang.org/x/image/draw"
)

// drawnProperty of the root window tells which sky is there.
const drawnProperty = "_AURA_WALLPAPER"

// drawWallpaper fills every monitor with the picture, cropped to its shape. The
// picture stays in the X server after this program ends.
func drawWallpaper(cfg *Config) error {
	if err := ui.Prepare(); err != nil {
		return err
	}
	if sky.Is(cfg.Wallpaper) { // a new sky takes seconds, and nobody should look at an empty screen for so long
		if err := hang(cfg, true); err != nil {
			return err
		}
	}
	return hang(cfg, false)
}

// hang draws the wallpaper. With rough it is only a quick sky for the first moment, if the right one is not kept.
func hang(cfg *Config, rough bool) error {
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
	theme := conf.Logged(conf.LoadTheme())
	// Any change of the settings leads here.
	key := ""
	if sky.Is(cfg.Wallpaper) {
		key = fmt.Sprint(cfg.Wallpaper, light.Of(theme), x.Screens(), all)
		if now := x.Prop32(x.Root, "_XROOTPMAP_ID"); len(now) > 0 && string(x.Prop(x.Root, drawnProperty, 4096)) == fmt.Sprint(now[0], key) {
			return nil
		}
	}
	if rough {
		ready := true
		for _, m := range x.Screens() {
			ready = ready && sky.Ready(sky.Folder(), cfg.Wallpaper, sky.Own(), light.Of(theme), m.Size(), 1)
		}
		if ready || len(x.Prop32(x.Root, "_XROOTPMAP_ID")) > 0 {
			return nil
		}
		key = "rough"
	}
	img := image.NewRGBA(all)
	draw.Draw(img, all, image.NewUniform(cfg.Color), image.Point{}, draw.Src)
	var parts []*image.RGBA // of a sky that moves
	switch {
	case cfg.Wallpaper == "":
	case rough:
		for _, m := range x.Screens() {
			draw.Draw(img, m, sky.Rough(cfg.Wallpaper, sky.Own(), light.Of(theme), m.Size()), image.Point{}, draw.Src)
		}
	case sky.Is(cfg.Wallpaper):
		strong, into := []float64{1}, []*image.RGBA{img}
		if cfg.Wallpaper == sky.Live {
			parts = []*image.RGBA{image.NewRGBA(all), image.NewRGBA(all)}
			strong, into = append(strong, sky.Dim, sky.Bright), append(into, parts...)
		}
		screens := x.Screens()
		var wg sync.WaitGroup
		for i, k := range strong {
			wg.Go(func() {
				done := map[image.Point]*image.RGBA{} // monitors of the same size
				for _, m := range screens {
					if done[m.Size()] == nil {
						done[m.Size()] = sky.Kept(sky.Folder(), cfg.Wallpaper, sky.Own(), light.Of(theme), m.Size(), k)
					}
					draw.Draw(into[i], m, done[m.Size()], image.Point{}, draw.Src)
				}
			})
		}
		wg.Wait()
	default:
		if src, err := ui.ReadImage(cfg.Wallpaper); err != nil {
			log.Print(err)
		} else {
			for _, m := range x.Screens() {
				pix.Smooth(img, m, src, ui.Cover(src.Bounds(), m.Size()), true)
			}
		}
	}
	put := func(img *image.RGBA) xproto.Pixmap {
		pix, _ := xproto.NewPixmapId(x.Conn)
		xproto.CreatePixmap(x.Conn, s.RootDepth, pix, xproto.Drawable(x.Root), uint16(all.Dx()), uint16(all.Dy()))
		gc, _ := xproto.NewGcontextId(x.Conn)
		xproto.CreateGC(x.Conn, gc, xproto.Drawable(pix), 0, nil)
		x.PutDepth(xproto.Window(pix), gc, img, s.RootDepth)
		xproto.FreeGC(x.Conn, gc)
		return pix
	}
	pix := put(img)
	if parts != nil {
		dim, bright := put(parts[0]), put(parts[1])
		x.Set32(x.Root, live.Property, xproto.AtomPixmap, uint32(dim), uint32(bright), uint32(all.Dx()), uint32(all.Dy()))
	} else {
		xproto.DeleteProperty(x.Conn, x.Root, x.Atom(live.Property))
	}

	x.SetStr(x.Root, drawnProperty, "STRING", fmt.Sprint(uint32(pix), key))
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
