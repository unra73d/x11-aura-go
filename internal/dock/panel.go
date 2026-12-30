package dock

import (
	"image"
	"math"
	"os"
	"path/filepath"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
)

// The panel is a second copy of this program: a thin bar with the title of the active window,
// the widgets and the tray. It has its own file panel.

// usedPanel returns the config of the panel if the session shows one.
func usedPanel() *Config {
	f, err := conf.Open(conf.Path("session"))
	if err != nil || f.Get("panel", "false") != "true" {
		return nil
	}
	c, err := loadPanel(conf.Path("panel"))
	if err != nil {
		return nil
	}
	return c
}

func (d *Dock) panelPx() int { return d.cfg.Height * 46 / 100 }

func (d *Dock) panelTitle(img *image.RGBA, s image.Rectangle) {
	if d.active == 0 || s.Empty() {
		return
	}
	title := d.x.Title(d.active)
	d.fonts.Left(img, d.fonts.Clip(title, d.panelPx(), s.Dx()-s.Dy()/2), s.Min.X+s.Dy()/4, s.Min.Y+s.Dy()/2, d.panelPx(), d.cfg.Text)
}

// panelMenu draws the sign of Aura: a ring with a light in it.
func (d *Dock) panelMenu(img *image.RGBA, r image.Rectangle) {
	shape(img, r, d.cfg.Text, func(x, y float64) bool {
		dist := math.Hypot(x-.5, y-.5)
		return dist < .46 && dist > .34
	})
	shape(img, r, d.cfg.Accent, func(x, y float64) bool { return math.Hypot(x-.5, y-.5) < .18 })
}

func (d *Dock) clickPanel(it *Item, e xproto.ButtonPressEvent) {
	which := ""
	switch {
	case it.widget == "menu" && e.Detail != 4 && e.Detail != 5:
		which = "desktop"
	case it.widget == "title" && e.Detail == 3:
		which = "window"
	default:
		return
	}
	if err := apps.Start("", sibling("aura-menu"), which); err != nil {
		d.showTip(err.Error(), d.indexOf(it))
	}
}

// sibling finds another program of Aura beside this one.
func sibling(name string) string {
	if self, err := os.Executable(); err == nil {
		if p := filepath.Join(filepath.Dir(self), name); conf.Exists(p) {
			return p
		}
	}
	return name
}
