// Aura-run finds and starts programs. It waits in the background for its hotkey.
package run

import (
	"errors"
	"flag"
	"fmt"
	"image"
	"log"
	"maps"
	"strings"
	"sync"
	"unicode/utf8"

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
	Look string // wheel or list
}

func loadConfig() (*Config, error) {
	theme, err := conf.LoadTheme()
	if err != nil {
		return nil, err
	}
	c := &Config{Theme: theme, Key: "alt+space", Rows: 8, Look: "wheel"}
	return c, conf.Load(conf.Path("run"), c.set)
}

func (c *Config) set(k, v string) (err error) {
	switch k {
	case "key":
		if v != "none" {
			_, _, err = ui.ParseHotkey(v)
		}
		c.Key = v
	case "look":
		if v != "wheel" && v != "list" {
			err = errors.New("look must be wheel or list")
		}
		c.Look = v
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
	x *ui.X

	lock  sync.Mutex // for all below, since searches run in the background
	all   []*choice
	files func() []*choice // waits until they are read
	used  map[string]int
	theme string
	icons map[string]*image.RGBA
}

// icon keeps the icons while the window is open, since every letter shows many of them again.
func (b *box) icon(c *choice, size int) *image.RGBA {
	find, file := apps.FindIcon, strings.HasPrefix(c.id, ":file ")
	if file {
		find = apps.ThemeIcon
	}
	key := fmt.Sprint(size, file, c.icon)
	b.lock.Lock()
	theme, icons := b.theme, b.icons
	img, ok := icons[key]
	b.lock.Unlock()
	if ok {
		return img
	}
	path := find(c.icon, theme, size)
	if path == "" && file {
		group, _, _ := strings.Cut(c.icon, "-")
		if path = find(group+"-x-generic", theme, size); path == "" {
			path = find("text-x-generic", theme, size)
		}
	}
	img = ui.LoadIcon(path, size)
	b.lock.Lock()
	if icons != nil {
		icons[key] = img
	}
	b.lock.Unlock()
	return img
}

func newBox(x *ui.X) *box {
	b := &box{x: x, Box: picker.New(x, "aura-run")}
	b.Opened = func() {
		apps.ForgetIcons()
		used, all := loadUsed(), append(allChoices(), windowChoices(x)...)
		files := sync.OnceValue(fileChoices)
		go files()
		b.lock.Lock()
		defer b.lock.Unlock()
		b.used, b.all, b.files = used, append(all, settingChoices()...), files
		b.theme, b.icons = b.Theme.IconTheme, map[string]*image.RGBA{}
	}
	b.Closed = func() {
		b.lock.Lock()
		defer b.lock.Unlock()
		b.all, b.files, b.used, b.icons = nil, nil, nil, nil
	}
	b.Search = func(text, other string) (list []*picker.Choice) {
		b.lock.Lock()
		all, readFiles, used := b.all, b.files, b.used
		b.lock.Unlock()
		found := search(all, text, other, used)
		if readFiles != nil && utf8.RuneCountInString(strings.TrimSpace(text)) > 1 {
			files := search(readFiles(), text, other, used)
			found = append(found, files[:min(len(files), 12)]...)
		}
		if c := commandChoice(text); c != nil {
			found = append(found, c)
		}
		if c := sumChoice(text); c != nil {
			found = append([]*choice{c}, found...)
		}
		for _, c := range found {
			list = append(list, &picker.Choice{Name: c.name, Hint: c.hint, Confirm: c.confirm, Text: c.text, Key: c.id, Picture: c.picture,
				Icon: func(size int) *image.RGBA { return b.icon(c, size) },
				Run:  func() error { return b.run(c) }})
		}
		return list
	}
	return b
}

func (b *box) apply(cfg *Config) {
	b.Theme, b.Key, b.Rows, b.Wheel = cfg.Theme, cfg.Key, cfg.Rows, cfg.Look == "wheel"
	b.Hint = "Find a program, a file, a setting…"
	if b.Wheel {
		b.Hint = "Type to find"
	}
	b.Apply()
}

func (b *box) run(c *choice) error {
	if err := c.run(); err != nil {
		return err
	}
	if c.id != "" {
		if err := saveUsed(maps.Clone(b.used), c.id); err != nil {
			log.Print(err)
		}
	}
	return nil
}

func Main() {
	show := flag.Bool("show", false, "open the window of the copy that runs in the background")
	try := flag.String("try", "", "wait for this hotkey, beside the copy that already runs")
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
	if *try != "" {
		part.Main(func(p *part.Part) error { return run(p, *try) })
		return
	}
	part.Main(Run)
}

// Run waits for the hotkey.
func Run(p *part.Part) error { return run(p, "") }

func run(p *part.Part, try string) error {
	x, err := p.Open()
	if err != nil {
		return err
	}
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	b := newBox(x)
	if try != "" {
		if err := cfg.set("key", try); err != nil {
			return err
		}
	} else if x.Owner(selection) != 0 {
		return errors.New("it is already running")
	}
	b.apply(cfg)
	// After the hotkey is ours: the session waits for this before it starts the window manager.
	if try == "" && !x.Claim(selection, b.Window()) {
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
		case <-b.Ticks():
			b.Frame()
		case <-p.Reload:
			cfg, err := loadConfig()
			if err != nil {
				log.Print("config not reloaded: ", err)
				continue
			}
			if try != "" {
				cfg.Key = try
			}
			b.apply(cfg)
		}
	}
}
