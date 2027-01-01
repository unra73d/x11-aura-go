// Aura-clip remembers what was copied. It also keeps the clipboard when the program it came from ends.
package clip

import (
	"errors"
	"flag"
	"log"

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
	c := &Config{Key: "super+v", Rows: 8, Max: 50}
	return c, conf.LoadThemed(conf.Path("clip"), &c.Theme, c.set)
}

func (c *Config) set(k, v string) (err error) {
	switch k {
	case "key":
		err = ui.SetHotkey(&c.Key, v)
	case "rows":
		err = conf.SetInt(&c.Rows, k, v, 1, 20)
	case "max":
		err = conf.SetInt(&c.Max, k, v, 1, 500)
	default:
		err = c.Theme.Key(k, v)
	}
	return err
}

func Main() {
	show := flag.Bool("show", false, "open the window of the copy that runs in the background")
	flag.Parse()
	log.SetFlags(0)
	log.SetPrefix("aura-clip: ")
	if err := ui.Prepare(); err != nil {
		log.Fatal(err)
	}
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
	cfg := conf.Logged(loadConfig())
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
			h.apply(conf.Logged(loadConfig()))
		}
	}
}
