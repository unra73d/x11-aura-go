package session

import (
	"cmp"
	"fmt"
	"image/color"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/speech"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

type Config struct {
	WM, Compositor, Locker    string
	Frames                    string // auto, aura or a theme of Openbox
	Dock, Notify, Run, Glow   bool
	Panel, Listen, Frieren    bool
	Key                       bool
	GlowArgs                  []string
	Wallpaper                 string
	Color                     color.NRGBA
	LockOnSleep, XDGAutostart bool
	Keyboard, KeyboardOptions string
	Autostart                 []string

	Auth, Clip, MediaKeys, BatteryWarning bool
	Switch, Ring, LayoutNote              bool
	LockAfter, ScreenOff                  int // minutes, or 0 for never
	Dark                                  bool
	GTKTheme, GTKFont                     string
	DPI                                   int
	Keys                                  map[string]string
}

func newConfig() *Config {
	return &Config{WM: "auto", Compositor: "auto", Locker: "auto", Frames: "auto", Dock: true, Notify: true, Run: true, Glow: true,
		Color: color.NRGBA{R: 0x20, G: 0x24, B: 0x2c, A: 0xff}, LockOnSleep: true, XDGAutostart: true,
		Auth: true, Clip: true, Switch: true, Ring: true, LayoutNote: true, MediaKeys: true, BatteryWarning: true, LockAfter: 15, ScreenOff: 10, Dark: true,
		Keys: maps.Clone(conf.SessionKeys)}
}

func loadConfig() (*Config, error) {
	c := newConfig()
	err := conf.Load(conf.Path("session"), c.set)
	if slices.ContainsFunc(c.Autostart, speech.OldStart) && speech.Ready(speech.Listen) {
		c.Listen = true
		c.Autostart = slices.DeleteFunc(c.Autostart, speech.OldStart)
	}
	return c, err
}

func (c *Config) set(k, v string) (err error) {
	minutes := func(n *int) error {
		*n, err = strconv.Atoi(v)
		if err == nil && (*n < 0 || *n > 480) {
			err = fmt.Errorf("%s must be 0..480 minutes", k)
		}
		return err
	}
	if name, ok := strings.CutPrefix(k, "key."); ok {
		if _, _, err := ui.ParseHotkey(name); err != nil {
			return err
		}
		c.Keys[strings.ToLower(name)] = v
		return nil
	}
	switch k {
	case "auth":
		c.Auth, err = strconv.ParseBool(v)
	case "key":
		c.Key, err = strconv.ParseBool(v)
	case "clip":
		c.Clip, err = strconv.ParseBool(v)
	case "ring":
		c.Ring, err = strconv.ParseBool(v)
	case "switch":
		c.Switch, err = strconv.ParseBool(v)
	case "media_keys":
		c.MediaKeys, err = strconv.ParseBool(v)
	case "layout_note":
		c.LayoutNote, err = strconv.ParseBool(v)
	case "battery_warning":
		c.BatteryWarning, err = strconv.ParseBool(v)
	case "lock_after":
		err = minutes(&c.LockAfter)
	case "screen_off":
		err = minutes(&c.ScreenOff)
	case "dark":
		c.Dark, err = strconv.ParseBool(v)
	case "gtk_theme":
		c.GTKTheme = v
	case "gtk_font":
		c.GTKFont = v
	case "dpi":
		if v == "" {
			v = "0"
		}
		c.DPI, err = strconv.Atoi(v)
		if err == nil && c.DPI != 0 && (c.DPI < 48 || c.DPI > 480) {
			err = fmt.Errorf("dpi must be 48..480")
		}
	case "wm":
		c.WM = v
	case "frames":
		c.Frames = cmp.Or(v, "auto")
	case "compositor":
		c.Compositor = v
	case "locker":
		c.Locker = v
	case "dock":
		c.Dock, err = strconv.ParseBool(v)
	case "panel":
		c.Panel, err = strconv.ParseBool(v)
	case "listen", "dictate": // the old name
		c.Listen, err = strconv.ParseBool(v)
	case "frieren":
		c.Frieren, err = strconv.ParseBool(v)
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
