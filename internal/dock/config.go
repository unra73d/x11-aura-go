package dock

import (
	"fmt"
	"os"
	"slices"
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
	Previews   bool // pictures of the windows beside an icon
	conf.Theme      // the shared one; the keys can also be set here
	Items      []string
	Icons      map[string]string    // item id -> icon name or path
	Menu       map[string][]Command // item id, or * for every app

	// Only for the panel
	Panel      bool
	Height     int
	MenuButton bool
	Title      bool
	Left       []string
	Center     []string
	Right      []string
}

func loadConfig(path string) (*Config, error) {
	c := &Config{
		Position: "left", IconSize: 48, Autohide: true, Fill: true,
		ShowDelay: 50 * time.Millisecond, HideDelay: 600 * time.Millisecond,
		Animation: 120 * time.Millisecond, Tooltips: true, Tray: true, Previews: true,
		Icons: map[string]string{},
		Menu:  map[string][]Command{},
	}
	return c, conf.LoadThemed(path, &c.Theme, c.set)
}

func loadPanel(path string) (*Config, error) {
	c := newPanelConfig()
	if _, err := os.Stat(path); err != nil {
		// Before the panel has ever run, show what its default file holds.
		if t, terr := conf.LoadTheme(); terr == nil {
			c.Theme = t
		}
		err := conf.LoadText("panel.default", string(defaultPanel), c.setPanelLine)
		c.IconSize = c.Height
		return c, err
	}
	err := conf.LoadThemed(path, &c.Theme, c.set)
	c.IconSize = c.Height
	return c, err
}

func newPanelConfig() *Config {
	return &Config{Panel: true, Position: "top", Height: 28, MenuButton: true, Title: true,
		ShowDelay: 50 * time.Millisecond, HideDelay: 600 * time.Millisecond, Animation: 120 * time.Millisecond,
		Fill: true, Tooltips: true, Tray: true, Icons: map[string]string{}, Menu: map[string][]Command{}}
}

// PanelDefaults are the lines of one zone of the panel before it has ever run.
func PanelDefaults(zone string) []string {
	c := newPanelConfig()
	_ = conf.LoadText("panel.default", string(defaultPanel), c.setPanelLine)
	switch zone {
	case "left":
		return slices.Clone(c.Left)
	case "center":
		return slices.Clone(c.Center)
	case "right":
		return slices.Clone(c.Right)
	}
	return nil
}

// MigratePanel turns the old item lines of a panel file into right lines, and drops clock_center.
func MigratePanel(f *conf.File) {
	if !f.Has("item") && !f.Has("clock_center") {
		return
	}
	f.Set("right", append(f.All("right"), f.All("item")...)...)
	f.Delete("item")
	f.Delete("clock_center")
}

func (c *Config) setPanelLine(k, v string) error {
	_, err := c.setPanel(k, v)
	return err
}

// setPanel handles the keys that only the panel has, or that mean something else in it.
func (c *Config) setPanel(k, v string) (known bool, err error) {
	switch k {
	case "position":
		if v != "top" && v != "bottom" {
			return true, fmt.Errorf("the panel can be at the top or the bottom, not %q", v)
		}
		c.Position = v
	case "height":
		err = conf.SetInt(&c.Height, k, v, 20, 80)
	case "menu":
		err = conf.SetBool(&c.MenuButton, v)
	case "title":
		err = conf.SetBool(&c.Title, v)
	case "left":
		c.Left = append(c.Left, v)
	case "center":
		c.Center = append(c.Center, v)
	case "right":
		c.Right = append(c.Right, v)
	case "item":
		c.Right = append(c.Right, v)
	case "clock_center":
		// Only older versions had it; the zones say where the clock is now.
	default:
		return false, nil
	}
	return true, err
}

func (c *Config) set(k, v string) (err error) {
	ms := func(d *time.Duration) error {
		n, err := strconv.Atoi(v)
		if err == nil && n < 0 {
			err = fmt.Errorf("%s must not be negative", k)
		}
		if err == nil {
			*d = time.Duration(n) * time.Millisecond
		}
		return err
	}
	if known, err := c.Theme.Set(k, v); known {
		return err
	}
	if c.Panel {
		if known, err := c.setPanel(k, v); known {
			return err
		}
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
		err = conf.SetInt(&c.IconSize, k, v, 16, 256)
	case "autohide":
		err = conf.SetBool(&c.Autohide, v)
	case "fill":
		err = conf.SetBool(&c.Fill, v)
	case "tooltips":
		err = conf.SetBool(&c.Tooltips, v)
	case "previews":
		err = conf.SetBool(&c.Previews, v)
	case "tray":
		err = conf.SetBool(&c.Tray, v)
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
