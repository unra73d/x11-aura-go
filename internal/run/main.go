// Aura-run finds and starts programs. It waits in the background for its hotkey.
package run

import (
	"errors"
	"flag"
	"fmt"
	"image"
	"log"
	"maps"
	"slices"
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
	Key string // the hotkey, or none
}

func loadConfig() (*Config, error) {
	c := &Config{Key: "alt+space"}
	return c, conf.LoadThemed(conf.Path("run"), &c.Theme, c.set)
}

func (c *Config) set(k, v string) (err error) {
	switch k {
	case "key":
		err = ui.SetHotkey(&c.Key, v)
	default:
		err = c.Theme.Key(k, v)
	}
	return err
}

// box is the list of programs.
type box struct {
	*Bar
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
	bar := NewBar(x)
	b := &box{x: x, Bar: bar}
	bar.Opened = func() {
		apps.ForgetIcons()
		used, all := loadUsed(), append(allChoices(), windowChoices(x)...)
		files := sync.OnceValue(fileChoices)
		ch := make(chan []*choice, 1)
		go func() {
			list := files()
			select {
			case ch <- list:
			default:
			}
		}()
		b.lock.Lock()
		defer b.lock.Unlock()
		b.used, b.all, b.files = used, append(all, settingChoices()...), files
		b.theme, b.icons = b.Theme.IconTheme, map[string]*image.RGBA{}
		b.Bar.fileCh = ch
	}
	bar.Closed = func() {
		b.lock.Lock()
		defer b.lock.Unlock()
		b.all, b.files, b.used, b.icons = nil, nil, nil, nil
	}
	bar.SwarmWords = b.swarmWords
	bar.Search = func(text, other string) (res Found) {
		b.lock.Lock()
		all, readFiles, used := b.all, b.files, b.used
		b.lock.Unlock()
		row := func(c *choice, score int) *Row {
			return &Row{
				Choice: &picker.Choice{Name: c.name, Hint: c.hint, Confirm: c.confirm, Text: c.text, Key: c.ident(), Picture: c.picture,
					Icon: func(size int) *image.RGBA { return b.icon(c, size) },
					Run:  func() error { return b.run(c) }},
				Key: c.ident(), Group: c.group, Score: score,
			}
		}
		found := search(all, text, other, used)
		for g := range found {
			for _, s := range found[g] {
				res.Groups[g] = append(res.Groups[g], row(s.c, s.score))
			}
		}
		if readFiles != nil && utf8.RuneCountInString(strings.TrimSpace(text)) > 1 {
			files := search(readFiles(), text, other, used)[groupFiles]
			for _, s := range files[:min(len(files), 50)] {
				res.Groups[groupFiles] = append(res.Groups[groupFiles], row(s.c, s.score))
			}
		}
		if c := commandChoice(text); c != nil {
			res.Groups[groupActions] = append(res.Groups[groupActions], row(c, 1))
		}
		if c := sumChoice(text); c != nil {
			res.Sum = row(c, 0)
		}
		return res
	}
	return b
}

func (b *box) swarmWords() []swarmName {
	b.lock.Lock()
	all := slices.Clone(b.all)
	used := maps.Clone(b.used)
	b.lock.Unlock()
	var progs, wins, acts []swarmName
	for _, c := range all {
		n := swarmName{key: c.ident(), name: c.name, group: c.group}
		switch {
		case c.group == groupPrograms:
			progs = append(progs, n)
		case c.group == groupWindows:
			wins = append(wins, n)
		case c.group == groupActions && !strings.HasPrefix(c.id, ":set "):
			acts = append(acts, n)
		}
	}
	slices.SortStableFunc(progs, func(a, c swarmName) int { return used[c.key] - used[a.key] })
	var out []swarmName
	pools := [][]swarmName{progs, wins, acts}
	for len(out) < 60 {
		more := false
		for i := range pools {
			if len(pools[i]) == 0 {
				continue
			}
			more = true
			out = append(out, pools[i][0])
			pools[i] = pools[i][1:]
			if len(out) == 60 {
				break
			}
		}
		if !more {
			break
		}
	}
	return out
}

func (b *box) apply(cfg *Config) {
	b.Theme, b.Key = cfg.Theme, cfg.Key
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
	cfg := conf.Logged(loadConfig())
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
			cfg := conf.Logged(loadConfig())
			if try != "" {
				cfg.Key = try
			}
			b.apply(cfg)
		}
	}
}
