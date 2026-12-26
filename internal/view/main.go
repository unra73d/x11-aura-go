// Aura-view shows pictures. Their own colours light up the space around them.
package view

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"slices"
	"strings"
	"syscall"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/fileops"
	"github.com/unra73d/x11-aura-go/internal/pic"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

type Config struct{ conf.Theme }

func loadConfig() (*Config, error) {
	theme, err := conf.LoadTheme()
	if err != nil {
		return nil, err
	}
	c := &Config{Theme: theme}
	return c, conf.Load(conf.Path("view"), func(k, v string) error {
		if known, err := c.Theme.Set(k, v); known {
			return err
		}
		return fmt.Errorf("unknown key %q", k)
	})
}

func Main() {
	flag.Usage = func() { fmt.Fprintln(os.Stderr, "usage: aura-view [picture or folder]...") }
	flag.Parse()
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP) // early, as the default is to end
	log.SetFlags(0)
	log.SetPrefix("aura-view: ")
	debug.SetGCPercent(40) // pictures are large, and old ones should go soon

	var paths []string
	for _, a := range flag.Args() {
		if p := ui.Paths([]byte(a)); len(p) == 1 {
			a = p[0]
		}
		p, err := filepath.Abs(a)
		if err != nil {
			log.Fatal(err)
		}
		paths = append(paths, p)
	}
	if len(paths) == 0 {
		paths = []string{conf.UserFolder("PICTURES", "Pictures")}
	}
	cfg, err := loadConfig()
	if err != nil {
		log.Fatal(err)
	}
	x, err := ui.Open()
	if err != nil {
		log.Fatal(err)
	}
	w := newWindow(x, cfg.Theme)
	if len(paths) > 1 {
		w.list = paths
		w.show(0)
	} else if i, err := os.Stat(paths[0]); err == nil && i.IsDir() {
		w.dir = paths[0]
		w.list = pictures(w.dir, "")
		w.show(0)
	} else {
		w.dir = filepath.Dir(paths[0])
		w.list = pictures(w.dir, paths[0])
		w.show(slices.Index(w.list, paths[0]))
	}
	events := x.Events()
	for !w.closed {
		select {
		case ev, ok := <-events:
			if !ok {
				return
			}
			w.handle(ev)
		case do := <-w.posts:
			do()
		case <-w.beat.C:
			w.tick()
		case <-w.frame.C:
			w.step()
		case <-hup:
			if cfg, err := loadConfig(); err == nil {
				w.setTheme(cfg.Theme)
			}
		}
		if len(events) == 0 {
			w.draw()
		}
	}
}

// pictures lists what can be shown in a folder, and always the file that was asked for.
func pictures(dir, asked string) (list []string) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		if p == asked || pic.Known(e.Name()) && !strings.HasPrefix(e.Name(), ".") && !e.IsDir() {
			list = append(list, p)
		}
	}
	if asked != "" && !slices.Contains(list, asked) {
		list = append(list, asked) // it is gone, and the window will say so
	}
	slices.SortStableFunc(list, func(a, b string) int { return fileops.Natural(strings.ToLower(a), strings.ToLower(b)) })
	return list
}
