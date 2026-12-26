package session

import (
	"log"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/unra73d/x11-aura-go/internal/clip"
	"github.com/unra73d/x11-aura-go/internal/dock"
	"github.com/unra73d/x11-aura-go/internal/glow"
	"github.com/unra73d/x11-aura-go/internal/notify"
	"github.com/unra73d/x11-aura-go/internal/part"
	"github.com/unra73d/x11-aura-go/internal/run"
	"github.com/unra73d/x11-aura-go/internal/switcher"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// hasParts reports whether something runs in the shared process.
func (c *Config) hasParts() bool {
	return c.Notify || c.Clip || c.Panel || c.Dock || c.Run || c.Switch || c.Glow
}

// parts are those with a hotkey, which start before the window manager, and the others.
func (c *Config) parts(composited func() bool) (early, rest []part.Spec) {
	add := func(list *[]part.Spec, on bool, name string, f part.Run) {
		if on {
			*list = append(*list, part.Spec{Name: name, Run: f})
		}
	}
	add(&early, c.Run, "run", run.Run)
	add(&early, c.Switch, "switch", switcher.Run)
	add(&early, c.Clip, "clip", clip.Run)
	add(&rest, c.Notify, "notify", notify.Run)
	add(&rest, c.Panel, "panel", func(p *part.Part) error { return dock.Run(p, "", true) })
	add(&rest, c.Dock, "dock", func(p *part.Part) error { return dock.Run(p, "", false) })
	if c.Glow {
		// Without a compositor the glow would be a black bar.
		rest = append(rest, part.Spec{Name: "glow", Args: c.GlowArgs, Ready: composited,
			Run: func(p *part.Part) error { return glow.Run(p, c.GlowArgs) }})
	}
	return early, rest
}

// Desktop runs all that is always there in one process. The session starts it, and starts it again if it falls.
func Desktop() {
	hup, term := make(chan os.Signal, 1), make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP) // early, as the default is to end
	signal.Notify(term, syscall.SIGTERM, syscall.SIGINT)
	log.SetFlags(0)
	log.SetPrefix("aura: ")
	part.Frugal(2)

	x, err := ui.Open()
	if err != nil {
		log.Fatal(err)
	}
	var mu sync.Mutex
	ask := func(f func() bool) func() bool {
		return func() bool {
			mu.Lock()
			defer mu.Unlock()
			return f()
		}
	}
	composited, managed := ask(x.Composited), ask(x.WindowManager)
	gone := make(chan struct{})
	go func() {
		for range x.Events() {
		}
		close(gone)
	}()

	cfg, err := loadConfig()
	if err != nil {
		log.Print(err, "; using the default settings")
		cfg = newConfig()
	}
	w := &part.Watcher{Hung: func(name string) { log.Fatal(name, " does not stop") }}
	early, rest := cfg.parts(composited)
	w.Want(early...)
	for end := time.Now().Add(6 * time.Second); !managed() && time.Now().Before(end); {
		time.Sleep(50 * time.Millisecond)
	}
	w.Want(append(early, rest...)...)
	for {
		select {
		case <-gone:
			log.Fatal("lost the X connection")
		case <-term:
			w.Want()
			return
		case <-hup:
			c, err := loadConfig()
			if err != nil {
				log.Print("config not reloaded: ", err)
				c = cfg
			}
			cfg = c
			early, rest := cfg.parts(composited)
			w.Want(append(early, rest...)...)
		}
	}
}
