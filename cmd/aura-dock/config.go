package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

type Config struct {
	Position   string // left, right, top, bottom
	IconSize   int
	Autohide   bool
	Fill       bool // panel spans the whole edge
	ShowDelay  time.Duration
	HideDelay  time.Duration
	Animation  time.Duration
	Tooltips   bool
	Tray       bool // small widgets and tray icons at the end of the dock
	conf.Theme      // the shared one; the keys can also be set here
	Items      []string
	Icons      map[string]string    // item id -> icon name or path
	Menu       map[string][]Command // item id, or * for every app
}

func loadConfig(path string) (*Config, error) {
	theme, err := conf.LoadTheme()
	if err != nil {
		return nil, err
	}
	c := &Config{
		Position: "left", IconSize: 48, Autohide: true, Fill: true,
		ShowDelay: 50 * time.Millisecond, HideDelay: 600 * time.Millisecond,
		Animation: 120 * time.Millisecond, Tooltips: true, Tray: true, Theme: theme,
		Icons: map[string]string{},
		Menu:  map[string][]Command{},
	}
	return c, conf.Load(path, c.set)
}

func (c *Config) set(k, v string) (err error) {
	ms := func(d *time.Duration) error {
		n, err := strconv.Atoi(v)
		if err == nil && n < 0 {
			err = fmt.Errorf("%s must not be negative", k)
		}
		*d = time.Duration(n) * time.Millisecond
		return err
	}
	if known, err := c.Theme.Set(k, v); known {
		return err
	}
	switch k {
	case "position":
		switch v {
		case "left", "right", "top", "bottom":
			c.Position = v
		default:
			err = fmt.Errorf("bad position %q", v)
		}
	case "icon_size":
		c.IconSize, err = strconv.Atoi(v)
		if err == nil && (c.IconSize < 16 || c.IconSize > 256) {
			err = fmt.Errorf("icon_size must be 16..256")
		}
	case "autohide":
		c.Autohide, err = strconv.ParseBool(v)
	case "fill":
		c.Fill, err = strconv.ParseBool(v)
	case "tooltips":
		c.Tooltips, err = strconv.ParseBool(v)
	case "tray":
		c.Tray, err = strconv.ParseBool(v)
	case "show_delay":
		err = ms(&c.ShowDelay)
	case "hide_delay":
		err = ms(&c.HideDelay)
	case "animation":
		err = ms(&c.Animation)
	case "item":
		c.Items = append(c.Items, v)
	default:
		if id, ok := strings.CutPrefix(k, "menu."); ok {
			label, cmd, _ := strings.Cut(v, "|")
			label, cmd = strings.TrimSpace(label), strings.TrimSpace(cmd)
			if label == "" || cmd == "" {
				return fmt.Errorf("expected %s = Label | command", k)
			}
			c.Menu[id] = append(c.Menu[id], Command{label, cmd})
			return nil
		}
		id, ok := strings.CutPrefix(k, "icon.")
		if !ok {
			return fmt.Errorf("unknown key %q", k)
		}
		c.Icons[id] = conf.Expand(v)
	}
	return err
}
