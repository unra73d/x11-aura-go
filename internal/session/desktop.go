package session

import (
	"errors"
	"log"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/unra73d/x11-aura-go/internal/auth"
	"github.com/unra73d/x11-aura-go/internal/clip"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/deskwidget"
	"github.com/unra73d/x11-aura-go/internal/dock"
	"github.com/unra73d/x11-aura-go/internal/frame"
	"github.com/unra73d/x11-aura-go/internal/glow"
	"github.com/unra73d/x11-aura-go/internal/keeper"
	"github.com/unra73d/x11-aura-go/internal/key"
	"github.com/unra73d/x11-aura-go/internal/listen"
	"github.com/unra73d/x11-aura-go/internal/live"
	"github.com/unra73d/x11-aura-go/internal/notify"
	"github.com/unra73d/x11-aura-go/internal/part"
	"github.com/unra73d/x11-aura-go/internal/ring"
	"github.com/unra73d/x11-aura-go/internal/run"
	"github.com/unra73d/x11-aura-go/internal/sky"
	"github.com/unra73d/x11-aura-go/internal/speech"
	"github.com/unra73d/x11-aura-go/internal/switcher"
)

// parts are those with a hotkey, which start before the window manager, and the others.
func (c *Config) parts(composited func() bool) (early, rest []part.Spec) {
	add := func(list *[]part.Spec, on bool, name string, f part.Run) {
		if on {
			*list = append(*list, part.Spec{Name: name, Run: f})
		}
	}
	add(&early, c.Run, "run", run.Run)
	add(&early, c.Switch, "switch", switcher.Run)
	add(&early, c.Ring, "ring", ring.Run)
	add(&early, c.Clip, "clip", clip.Run)
	add(&rest, c.Notify, "notify", notify.Run)
	add(&rest, c.Auth, "auth", auth.Run)
	add(&rest, c.Panel, "panel", func(p *part.Part) error { return dock.Run(p, "", true) })
	add(&rest, c.Dock, "dock", func(p *part.Part) error { return dock.Run(p, "", false) })
	rest = append(rest, part.Spec{Name: "deskwidget", Run: func(p *part.Part) error { return deskwidget.Run(p, locked) }})
	add(&rest, c.Key, "key", func(p *part.Part) error { return key.Run(p, locked, onScreen) })
	if c.Listen {
		rest = append(rest, part.Spec{Name: "listen", Run: listen.Run, Ready: func() bool { return speech.Ready(speech.Listen) }})
	}
	if usesOpenbox(c) && ourFrames(c.Frames) {
		rest = append(rest, part.Spec{Name: "frame", Run: frame.Run})
	}
	if c.Wallpaper == sky.Live {
		rest = append(rest, part.Spec{Name: "sky", Run: func(p *part.Part) error { return live.Run(p, locked) }})
	}
	if c.Glow {
		// Without a compositor the glow would be a black bar.
		rest = append(rest, part.Spec{Name: "glow", Args: c.GlowArgs, Ready: composited,
			Run: func(p *part.Part) error { return glow.Run(p, c.GlowArgs) }})
	}
	if c.MCP.Port != 0 && Agents != nil {
		// The access is read at every call: only these need a new start.
		rest = append(rest, part.Spec{Name: "mcp", Args: []string{strconv.Itoa(c.MCP.Port), c.MCP.Token}, Run: Agents})
	}
	return early, rest
}

// Agents is the server for AI agents. The program sets it: the server uses this package.
var Agents part.Run

// Desktop is the main process: it decides about the session and runs all that is always there. Aura-session
// starts it, and starts it again if it falls.
func Desktop() {
	hup, term := make(chan os.Signal, 1), make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP) // early, as the default is to end
	signal.Notify(term, syscall.SIGTERM, syscall.SIGINT)
	stopSignals := func() {
		signal.Stop(hup)
		signal.Stop(term)
	}
	defer stopSignals()
	log.SetFlags(0)
	log.SetPrefix("aura: ")
	part.Frugal(2)

	k, err := keeper.Dial()
	if err != nil {
		stopSignals()
		log.Fatal(err)
	}
	if p := conf.Path("session"); !exists(p) {
		if err := errors.Join(os.MkdirAll(conf.Dir(), 0o700), conf.WriteFile(p, defaultConfig)); err != nil {
			log.Print("no config written: ", err)
		}
	}
	cfg := conf.Logged(loadConfig()) // a typo must not lock anyone out
	s, err := newSession(cfg, k)
	if err != nil {
		log.Print(err)
		stopSignals()
		os.Exit(keeper.Lost)
	}
	w := &part.Watcher{Hung: func(name string) {
		stopSignals()
		log.Fatal(name, " does not stop")
	}}
	early, _ := cfg.parts(s.composited)
	w.Want(early...) // before the window manager, which may want the same keys: the first one gets them
	started := make(chan struct{})
	go func() { s.start(); close(started) }()
	select {
	case <-started:
	case <-term:
		return
	}
	for {
		s.mu.Lock()
		early, rest := s.cfg.parts(s.composited)
		s.mu.Unlock()
		w.Want(append(early, rest...)...)
		select {
		case <-term:
			w.Want()
			s.close()
			return
		case <-s.changed:
		case <-hup: // the config of one part, or somebody who does not know "aura-session reload"
		}
	}
}
