package session

import (
	"cmp"
	"fmt"
	"image/color"
	"maps"
	"slices"
	"strings"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/speech"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

type Config struct {
	MCP conf.MCP // the server for AI agents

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
	MouseSpeed, TouchpadSpeed speed
	MouseNaturalScroll        onOff
	MouseLeftHanded           onOff
	TouchpadTap               onOff
	TouchpadNaturalScroll     onOff
	TouchpadTypingOff         onOff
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

// loadConfig always returns settings that can be used, also with an error: the good lines count.
func loadConfig() (*Config, error) {
	c := newConfig()
	err := conf.Load(conf.Path("session"), c.set)
	c.MCP = conf.LoadMCP()
	if slices.ContainsFunc(c.Autostart, speech.OldStart) && speech.Ready(speech.Listen) {
		c.Listen = true
		c.Autostart = slices.DeleteFunc(c.Autostart, speech.OldStart)
	}
	return c, err
}

func (c *Config) set(k, v string) (err error) {
	minutes := func(n *int) error {
		return conf.SetInt(n, k, v, 0, 480) // minutes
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
		err = conf.SetBool(&c.Auth, v)
	case "key":
		err = conf.SetBool(&c.Key, v)
	case "clip":
		err = conf.SetBool(&c.Clip, v)
	case "ring":
		err = conf.SetBool(&c.Ring, v)
	case "switch":
		err = conf.SetBool(&c.Switch, v)
	case "media_keys":
		err = conf.SetBool(&c.MediaKeys, v)
	case "layout_note":
		err = conf.SetBool(&c.LayoutNote, v)
	case "battery_warning":
		err = conf.SetBool(&c.BatteryWarning, v)
	case "lock_after":
		err = minutes(&c.LockAfter)
	case "screen_off":
		err = minutes(&c.ScreenOff)
	case "dark":
		err = conf.SetBool(&c.Dark, v)
	case "gtk_theme":
		c.GTKTheme = v
	case "gtk_font":
		c.GTKFont = v
	case "dpi":
		if v == "" || v == "0" {
			c.DPI = 0
		} else {
			err = conf.SetInt(&c.DPI, k, v, 48, 480)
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
		err = conf.SetBool(&c.Dock, v)
	case "panel":
		err = conf.SetBool(&c.Panel, v)
	case "listen", "dictate": // the old name
		err = conf.SetBool(&c.Listen, v)
	case "frieren":
		err = conf.SetBool(&c.Frieren, v)
	case "notify":
		err = conf.SetBool(&c.Notify, v)
	case "run":
		err = conf.SetBool(&c.Run, v)
	case "glow":
		err = conf.SetBool(&c.Glow, v)
	case "glow_args":
		c.GlowArgs = strings.Fields(v)
	case "wallpaper":
		c.Wallpaper = conf.Expand(v)
	case "wallpaper_color":
		err = conf.SetColor(&c.Color, v)
	case "lock_on_sleep":
		err = conf.SetBool(&c.LockOnSleep, v)
	case "xdg_autostart":
		err = conf.SetBool(&c.XDGAutostart, v)
	case "keyboard":
		c.Keyboard = v
	case "keyboard_options":
		c.KeyboardOptions = v
	case "mouse_speed":
		err = c.MouseSpeed.set(k, v)
	case "touchpad_speed":
		err = c.TouchpadSpeed.set(k, v)
	case "mouse_natural_scroll":
		err = c.MouseNaturalScroll.set(k, v)
	case "mouse_left_handed":
		err = c.MouseLeftHanded.set(k, v)
	case "touchpad_tap":
		err = c.TouchpadTap.set(k, v)
	case "touchpad_natural_scroll":
		err = c.TouchpadNaturalScroll.set(k, v)
	case "touchpad_typing_off":
		err = c.TouchpadTypingOff.set(k, v)
	case "autostart":
		if v != "" {
			c.Autostart = append(c.Autostart, v)
		}
	default:
		err = fmt.Errorf("unknown key %q", k)
	}
	return err
}
