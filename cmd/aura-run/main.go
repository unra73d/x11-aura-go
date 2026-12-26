// Aura-run finds and starts programs. It waits in the background for its hotkey.
package main

import (
	"errors"
	"flag"
	"fmt"
	"image"
	"log"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"syscall"

	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/picker"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const selection = "_AURA_RUN" // held by the running copy

type Config struct {
	conf.Theme
	Key  string // the hotkey, or none
	Rows int
}

func loadConfig() (*Config, error) {
	theme, err := conf.LoadTheme()
	if err != nil {
		return nil, err
	}
	c := &Config{Theme: theme, Key: "super+space", Rows: 8}
	return c, conf.Load(conf.Path("run"), c.set)
}

func (c *Config) set(k, v string) (err error) {
	switch k {
	case "key":
		if v != "none" {
			_, _, err = ui.ParseHotkey(v)
		}
		c.Key = v
	case "rows":
		if _, err = fmt.Sscan(v, &c.Rows); err == nil && (c.Rows < 1 || c.Rows > 20) {
			err = errors.New("rows must be 1..20")
		}
	default:
		if known, e := c.Theme.Set(k, v); known {
			return e
		}
		err = fmt.Errorf("unknown key %q", k)
	}
	return err
}

// box is the list of programs.
type box struct {
	*picker.Box
	all  []*choice
	used map[string]int
}

func newBox(x *ui.X) *box {
	b := &box{Box: picker.New(x, "aura-run")}
	b.Hint = "Find a program or type a command"
	b.Opened = func() { apps.ForgetIcons(); b.all, b.used = append(appChoices(), sessionChoices()...), loadUsed() }
	b.Closed = func() { b.all, b.used = nil, nil }
	b.Search = func(text, other string) (list []*picker.Choice) {
		found := search(b.all, text, other, b.used)
		if c := commandChoice(text); c != nil {
			found = append(found, c)
		}
		for _, c := range found {
			list = append(list, &picker.Choice{Name: c.name, Hint: c.hint, Confirm: c.confirm,
				Icon: func(size int) *image.RGBA {
					return ui.LoadIcon(apps.FindIcon(c.icon, b.Theme.IconTheme, size), size)
				},
				Run: func() error { return b.run(c) }})
		}
		return list
	}
	return b
}

func (b *box) apply(cfg *Config) {
	b.Theme, b.Key, b.Rows = cfg.Theme, cfg.Key, cfg.Rows
	b.Apply()
}

func (b *box) run(c *choice) error {
	if err := c.run(); err != nil {
		return err
	}
	if c.id != "" {
		if err := saveUsed(b.used, c.id); err != nil {
			log.Print(err)
		}
	}
	return nil
}

func main() {
	show := flag.Bool("show", false, "open the window of the copy that runs in the background")
	flag.Parse()
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP) // early, as the default is to end
	log.SetFlags(0)
	log.SetPrefix("aura-run: ")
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
	b := newBox(x)
	if !x.Claim(selection, b.Window()) {
		log.Fatal("it is already running")
	}
	b.apply(cfg)

	events := x.Events()
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				log.Fatal("lost the X connection")
			}
			if x.Poked(ev, selection) {
				b.Show(0)
			} else {
				b.Handle(ev)
			}
		case <-hup:
			cfg, err := loadConfig()
			if err != nil {
				log.Print("config not reloaded: ", err)
				continue
			}
			b.apply(cfg)
		}
	}
}
