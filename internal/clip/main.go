// Aura-clip remembers what was copied. It also keeps the clipboard when the program it came from ends.
package clip

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"strconv"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/part"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const selection = "_AURA_CLIP"

type Config struct {
	conf.Theme
	Key  string
	Rows int
	Max  int // how many things to remember
}

func loadConfig() (*Config, error) {
	theme, err := conf.LoadTheme()
	if err != nil {
		return nil, err
	}
	c := &Config{Theme: theme, Key: "super+v", Rows: 8, Max: 50}
	return c, conf.Load(conf.Path("clip"), c.set)
}

func (c *Config) set(k, v string) (err error) {
	number := func(n *int, low, high int) error {
		i, err := strconv.Atoi(v)
		if err == nil && (i < low || i > high) {
			err = fmt.Errorf("%s must be %d..%d", k, low, high)
		}
		*n = i
		return err
	}
	switch k {
	case "key":
		if v != "none" {
			_, _, err = ui.ParseHotkey(v)
		}
		c.Key = v
	case "rows":
		err = number(&c.Rows, 1, 20)
	case "max":
		err = number(&c.Max, 1, 500)
	default:
		if known, e := c.Theme.Set(k, v); known {
			return e
		}
		err = fmt.Errorf("unknown key %q", k)
	}
	return err
}

func Main() {
	show := flag.Bool("show", false, "open the window of the copy that runs in the background")
	flag.Parse()
	log.SetFlags(0)
	log.SetPrefix("aura-clip: ")
	if *show {
		x, err := ui.Open()
		if err != nil {
			log.Fatal(err)
		}
		if !x.Poke(selection) {
			log.Fatal("it is not running in the background")
		}
		return
	}
	part.Main(Run)
}

// Run waits for the hotkey.
func Run(p *part.Part) error {
	x, err := p.Open()
	if err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	h, err := newHistory(x)
	if err != nil {
		return err
	}
	if x.Owner(selection) != 0 {
		return errors.New("it is already running")
	}
	h.apply(cfg)
	// After the hotkey is ours: the session waits for this before it starts the window manager.
	if !x.Claim(selection, h.box.Window()) {
		return errors.New("it is already running")
	}
	h.changed()

	events := p.Events(x)
	for {
		select {
		case <-p.Done():
			return p.Err()
		case ev, ok := <-events:
			if !ok {
				return errors.New("lost the X connection")
			}
			h.handle(ev)
		case <-h.settle.C:
			h.changed()
		case <-p.Reload:
			cfg, err := loadConfig()
			if err != nil {
				log.Print("config not reloaded: ", err)
				continue
			}
			h.apply(cfg)
		}
	}
}
