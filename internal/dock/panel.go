package dock

import (
	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// The panel is a second copy of this program: a thin bar with the title of the active window, the
// clock, the widgets and the tray. It has the same widgets and menus as the dock, but no apps.

const clockFormat = "Mon 2 Jan   15:04"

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

func (d *Dock) panelLayout() layout {
	lay := layout{slots: make([]image.Rectangle, len(d.items)), tray: -1}
	h := d.h
	left, right := 4, d.w-6
	title, clock := -1, -1
	clockW := d.fonts.Width(time.Now().Format(clockFormat), d.panelPx()) + h
	for i, it := range d.items {
		switch it.widget {
		case "menu":
			lay.slots[i] = image.Rect(left, 0, left+h*5/4, h)
			left += h * 5 / 4
		case "title":
			title = i
		case "clock":
			clock = i
		}
	}
	if clock >= 0 && !d.cfg.ClockCenter {
		lay.slots[clock] = image.Rect(right-clockW, 0, right, h)
		right -= clockW
	}
	// From the right: the widgets, and the programs in the background before them.
	place := func(tray bool) {
		for i := len(d.items) - 1; i >= 0; i-- {
			it := d.items[i]
			if (it.tray != nil) != tray || it.widget == "menu" || it.widget == "title" || it.widget == "clock" || right-h < left {
				continue
			}
			lay.slots[i] = image.Rect(right-h, 0, right, h)
			right -= h
		}
	}
	place(false)
	place(true)
	end := right
	if clock >= 0 && d.cfg.ClockCenter {
		x := min((d.w-clockW)/2, right-clockW)
		lay.slots[clock] = image.Rect(x, 0, x+clockW, h)
		end = x
	}
	if title >= 0 && end-left > 3*h {
		lay.slots[title] = image.Rect(left, 0, end-h/2, h)
	}
	return lay
}

func (d *Dock) panelClock(img *image.RGBA, s image.Rectangle) {
	d.fonts.Center(img, time.Now().Format(clockFormat), (s.Min.X+s.Max.X)/2, s.Min.Y+s.Dy()/2, d.panelPx(), s.Dx(), d.cfg.Text)
}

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

// pollEvery is how often to look for changes. What is always on the screen looks less often.
func (d *Dock) pollEvery(t time.Duration) time.Duration {
	if d.cfg.Autohide {
		return t
	}
	return max(t, 3*time.Second)
}

// --- calendar ---

const (
	dayW, dayH = 34, 28
	calHead    = 40
	calW       = 7*dayW + 24
	calH       = calHead + 7*dayH + 12
)

// monthDays returns six weeks of days, from the Monday before the month begins.
func monthDays(month time.Time) (days [42]time.Time) {
	first := time.Date(month.Year(), month.Month(), 1, 12, 0, 0, 0, month.Location())
	first = first.AddDate(0, 0, -(int(first.Weekday())+6)%7)
	for i := range days {
		days[i] = first.AddDate(0, 0, i)
	}
	return days
}

func (d *Dock) openCalendar(i int, t xproto.Timestamp) {
	d.showMenu(&Menu{item: d.items[i], month: time.Now(), hover: -1, rect: d.beside(i, calW, calH)}, t)
}

func (d *Dock) turnMonth(by int) {
	m := d.menu.month
	d.menu.month = time.Date(m.Year(), m.Month()+time.Month(by), 1, 12, 0, 0, 0, m.Location())
	d.drawMenu()
}

// clickCalendar turns the pages with the arrows, and goes back to today with the name of the month.
func (d *Dock) clickCalendar(x, y int16) {
	if y < 0 || y >= calHead {
		return
	}
	switch {
	case x < calHead:
		d.turnMonth(-1)
	case x >= calW-calHead:
		d.turnMonth(1)
	default:
		d.menu.month = time.Now()
		d.drawMenu()
	}
}

func (d *Dock) drawCalendar(img *image.RGBA) {
	month, now := d.menu.month, time.Now()
	d.fonts.Center(img, month.Format("January 2006"), calW/2, calHead/2+2, 15, calW-2*calHead, d.cfg.Text)
	d.fonts.Center(img, "‹", calHead/2, calHead/2, 20, calHead, d.cfg.Text)
	d.fonts.Center(img, "›", calW-calHead/2, calHead/2, 20, calHead, d.cfg.Text)
	dim := d.cfg.Text
	dim.A = 0x70
	for i, day := range monthDays(month) {
		cx, cy := 12+i%7*dayW+dayW/2, calHead+dayH+i/7*dayH+dayH/2
		if i < 7 {
			d.thin.Center(img, day.Format("Mon"), cx, cy-dayH, 11, dayW, dim)
		}
		c := d.cfg.Text
		if day.Month() != month.Month() {
			c = dim
		}
		if day.YearDay() == now.YearDay() && day.Year() == now.Year() {
			ui.RoundRect(img, image.Rect(cx-dayW/2+3, cy-dayH/2+1, cx+dayW/2-3, cy+dayH/2-1), 7, d.cfg.Accent)
			if a := d.cfg.Accent; 299*int(a.R)+587*int(a.G)+114*int(a.B) > 140000 { // dark digits on a light accent
				c = color.NRGBA{0x10, 0x10, 0x14, 0xff}
			} else {
				c = color.NRGBA{0xff, 0xff, 0xff, 0xff}
			}
		}
		d.thin.Center(img, day.Format("2"), cx, cy, 13, dayW, c)
	}
}
