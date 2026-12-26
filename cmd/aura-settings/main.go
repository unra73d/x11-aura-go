// Aura-settings is a window for the settings in ~/.config/aura. The files stay easy to edit by hand.
package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/unra73d/x11-aura-go/internal/ui"
)

func main() {
	start := flag.String("page", "", "the page to open, such as Dock")
	flag.Parse()
	log.SetFlags(0)
	log.SetPrefix("aura-settings: ")
	if p, err := os.Executable(); err == nil {
		os.Setenv("PATH", filepath.Dir(p)+":"+os.Getenv("PATH")) // for aura-session
	}
	x, err := ui.Open()
	if err != nil {
		log.Fatal(err)
	}
	w, err := newWindow(x, *start)
	if err != nil {
		log.Fatal(err)
	}
	events := x.Events()
	second := time.NewTicker(time.Second)
	defer second.Stop()
	for {
		tick := second.C
		if w.trial.before == "" {
			tick = nil
		}
		select {
		case ev, ok := <-events:
			if !ok {
				return
			}
			if !w.handle(ev) {
				if w.trial.before != "" {
					w.trial.back()
				}
				return
			}
		case <-tick:
			w.tick()
		}
	}
}
