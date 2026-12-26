// Aura-ring shows programs and windows in a circle around the pointer while its keys are held. A move of the mouse
// towards one and letting go of the keys is enough to choose it.
package ring

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"time"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/part"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const selection = "_AURA_RING" // held by the running copy

type Config struct {
	conf.Theme
	Key string // the hotkey, or none
}

func loadConfig() (*Config, error) {
	theme, err := conf.LoadTheme()
	if err != nil {
		return nil, err
	}
	c := &Config{Theme: theme, Key: "super+a"}
	return c, conf.Load(conf.Path("ring"), c.set)
}

func (c *Config) set(k, v string) (err error) {
	switch k {
	case "key":
		if v != "none" {
			_, _, err = ui.ParseHotkey(v)
		}
		c.Key = v
	default:
		if known, e := c.Theme.Set(k, v); known {
			return e
		}
		err = fmt.Errorf("unknown key %q", k)
	}
	return err
}

func Main() {
	show := flag.Bool("show", false, "open the ring of the copy that runs in the background")
	flag.Parse()
	log.SetFlags(0)
	log.SetPrefix("aura-ring: ")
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
	if x.Owner(selection) != 0 {
		return errors.New("it is already running")
	}
	s := newRing(p, x)
	s.apply(cfg)
	// After the hotkey is ours: the session waits for this before it starts the window manager.
	if !x.Claim(selection, s.win) {
		return errors.New("it is already running")
	}

	events := p.Events(x)
	tick := time.NewTicker(time.Hour)
	defer tick.Stop()
	tick.Stop()
	s.tick = tick
	for {
		select {
		case <-p.Done():
			return p.Err()
		case ev, ok := <-events:
			if !ok {
				return errors.New("lost the X connection")
			}
			if x.Poked(ev, selection) {
				s.show(0, true)
			} else {
				s.handle(ev)
			}
		case <-tick.C:
			s.frame()
		case <-p.Reload:
			cfg, err := loadConfig()
			if err != nil {
				log.Print("config not reloaded: ", err)
				continue
			}
			s.apply(cfg)
		}
	}
}
