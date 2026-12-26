// Aura-clip remembers what was copied. It also keeps the clipboard when the program it came from ends.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"strconv"
	"syscall"

	"github.com/unra73d/x11-aura-go/internal/conf"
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

func main() {
	show := flag.Bool("show", false, "open the window of the copy that runs in the background")
	flag.Parse()
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP) // early, as the default is to end
	log.SetFlags(0)
	log.SetPrefix("aura-clip: ")
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(25)

	x, err := ui.Open()
	if err != nil {
		log.Fatal(err)
	}
	if *show {
		if !x.Poke(selection) {
			log.Fatal("it is not running in the background")
		}
		return
	}
	cfg, err := loadConfig()
	if err != nil {
		log.Fatal(err)
	}
	h, err := newHistory(x)
	if err != nil {
		log.Fatal(err)
	}
	if !x.Claim(selection, h.box.Window()) {
		log.Fatal("it is already running")
	}
	h.apply(cfg)
	h.changed()

	events := x.Events()
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				log.Fatal("lost the X connection")
			}
			h.handle(ev)
		case <-h.settle.C:
			h.changed()
		case <-hup:
			cfg, err := loadConfig()
			if err != nil {
				log.Print("config not reloaded: ", err)
				continue
			}
			h.apply(cfg)
		}
	}
}
