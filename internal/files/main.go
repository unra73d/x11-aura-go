// Aura-files is a small file manager.
package files

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

type Config struct {
	conf.Theme
	Hidden   bool
	OneClick bool // opens; otherwise it takes two
	Order    order
}

func loadConfig() (*Config, error) {
	theme, err := conf.LoadTheme()
	if err != nil {
		return nil, err
	}
	c := &Config{Theme: theme, Order: order{by: "name"}}
	return c, conf.Load(conf.Path("files"), c.set)
}

func (c *Config) set(k, v string) (err error) {
	switch k {
	case "hidden":
		c.Hidden, err = strconv.ParseBool(v)
	case "sort":
		switch v {
		case "name", "size", "time":
			c.Order.by = v
		default:
			err = fmt.Errorf("sort must be name, size or time")
		}
	case "reverse":
		c.Order.down, err = strconv.ParseBool(v)
	case "folders_first":
		var first bool
		first, err = strconv.ParseBool(v)
		c.Order.mixed = !first
	case "one_click":
		c.OneClick, err = strconv.ParseBool(v)
	default:
		if known, e := c.Theme.Set(k, v); known {
			return e
		}
		err = fmt.Errorf("unknown key %q", k)
	}
	return err
}

func Main() {
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: aura-files [folder, or a file to show]\n       aura-files -save [path to offer]    asks where to save\n       aura-files -open [folder]           asks for files\nWhat was chosen is printed, each path with a zero byte after it.")
	}
	save, open := flag.Bool("save", false, ""), flag.Bool("open", false, "")
	parent := flag.Uint("for", 0, "") // the window that asks
	flag.Parse()
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP) // early, as the default is to end
	log.SetFlags(0)
	log.SetPrefix("aura-files: ")

	dir, file := conf.Home(), ""
	var pick *chooser
	if a := flag.Arg(0); a != "" {
		if p := ui.Paths([]byte(a)); len(p) == 1 {
			a = p[0]
		}
		if a != trashPath {
			p, err := filepath.Abs(a)
			if err != nil {
				log.Fatal(err)
			}
			if i, err := os.Stat(p); err == nil && !i.IsDir() {
				file, p = filepath.Base(p), filepath.Dir(p)
			} else if *save && err != nil { // a new one
				file, p = filepath.Base(p), filepath.Dir(p)
			}
			a = p
		}
		dir = a
	}
	cfg, err := loadConfig()
	if err != nil {
		log.Fatal(err)
	}
	if *save || *open {
		pick = newChooser(*save, file)
	}
	x, err := ui.Open()
	if err != nil {
		log.Fatal(err)
	}
	w := newWindow(x, cfg, pick, xproto.Window(*parent))
	if file != "" && !*save {
		w.choose = []string{file}
	}
	w.visit(dir)
	events := x.Events()
	for !w.closed {
		// Everything that waits is handled before the next picture.
		select {
		case ev, ok := <-events:
			if !ok {
				return
			}
			w.handle(ev)
		case do := <-w.posts:
			do()
			w.dirty = true
		case <-w.beat.C:
			w.pulse()
			w.dirty = true
		case <-hup:
			if cfg, err := loadConfig(); err == nil {
				w.setTheme(cfg.Theme)
				w.dirty = true
			}
		}
		if w.dirty && len(events) == 0 {
			w.draw()
		}
	}
	if pick != nil {
		for _, p := range pick.result {
			fmt.Print(p, "\x00")
		}
	}
}
