package main

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

type Config struct {
	WM, Compositor, Locker    string
	Dock, Notify, Run, Glow   bool
	GlowArgs                  []string
	Wallpaper                 string
	Color                     color.NRGBA
	LockOnSleep, XDGAutostart bool
	Keyboard, KeyboardOptions string
	Autostart                 []string
}

func newConfig() *Config {
	return &Config{WM: "auto", Compositor: "auto", Locker: "auto", Dock: true, Notify: true, Run: true, Glow: true,
		Color: color.NRGBA{R: 0x20, G: 0x24, B: 0x2c, A: 0xff}, LockOnSleep: true, XDGAutostart: true}
}

func loadConfig() (*Config, error) {
	c := newConfig()
	return c, conf.Load(conf.Path("session"), c.set)
}

func (c *Config) set(k, v string) (err error) {
	switch k {
	case "wm":
		c.WM = v
	case "compositor":
		c.Compositor = v
	case "locker":
		c.Locker = v
	case "dock":
		c.Dock, err = strconv.ParseBool(v)
	case "notify":
		c.Notify, err = strconv.ParseBool(v)
	case "run":
		c.Run, err = strconv.ParseBool(v)
	case "glow":
		c.Glow, err = strconv.ParseBool(v)
	case "glow_args":
		c.GlowArgs = strings.Fields(v)
	case "wallpaper":
		c.Wallpaper = conf.Expand(v)
	case "wallpaper_color":
		c.Color, err = conf.ParseColor(v)
	case "lock_on_sleep":
		c.LockOnSleep, err = strconv.ParseBool(v)
	case "xdg_autostart":
		c.XDGAutostart, err = strconv.ParseBool(v)
	case "keyboard":
		c.Keyboard = v
	case "keyboard_options":
		c.KeyboardOptions = v
	case "autostart":
		if v != "" {
			c.Autostart = append(c.Autostart, v)
		}
	default:
		err = fmt.Errorf("unknown key %q", k)
	}
	return err
}
