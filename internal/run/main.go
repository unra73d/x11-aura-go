// Aura-run finds and starts programs. It waits in the background for its hotkey.
package run

import (
	"errors"
	"flag"
	"fmt"
	"image"
	"log"

	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/part"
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
	c := &Config{Theme: theme, Key: "alt+space", Rows: 8}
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
	b.Opened = func() { apps.ForgetIcons(); b.all, b.used = allChoices(), loadUsed() }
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

func Main() {
	show := flag.Bool("show", false, "open the window of the copy that runs in the background")
	flag.Parse()
	log.SetFlags(0)
	log.SetPrefix("aura-run: ")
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
	b := newBox(x)
	if x.Owner(selection) != 0 {
		return errors.New("it is already running")
	}
	b.apply(cfg)
	// After the hotkey is ours: the session waits for this before it starts the window manager.
	if !x.Claim(selection, b.Window()) {
		return errors.New("it is already running")
	}

	events := p.Events(x)
	for {
		select {
		case <-p.Done():
			return p.Err()
		case ev, ok := <-events:
			if !ok {
				return errors.New("lost the X connection")
			}
			if x.Poked(ev, selection) {
				b.Show(0)
			} else {
				b.Handle(ev)
			}
		case <-p.Reload:
			cfg, err := loadConfig()
			if err != nil {
				log.Print("config not reloaded: ", err)
				continue
			}
			b.apply(cfg)
		}
	}
}
