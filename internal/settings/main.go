// Aura-settings is a window for the settings in ~/.config/aura. The files stay easy to edit by hand.
package settings

import (
	"flag"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/unra73d/x11-aura-go/internal/ui"
)

const (
	selection = "_AURA_SETTINGS" // held by the running copy
	wanted    = "_AURA_PAGE"     // of its window: the page that another copy was started for
)

func Main() {
	start := flag.String("page", "", "the page to open, such as Dock")
	flag.Parse()
	log.SetFlags(0)
	log.SetPrefix("aura-settings: ")
	if p, err := os.Executable(); err == nil {
		os.Setenv("PATH", filepath.Dir(p)+":"+os.Getenv("PATH")) // for aura-session
	}
	if err := ui.Prepare(); err != nil {
		log.Fatal(err)
	}
	x, err := ui.Open()
	if err != nil {
		log.Fatal(err)
	}
	if other := x.Owner(selection); other != 0 {
		x.SetStr(other, wanted, "UTF8_STRING", *start)
		if x.Poke(selection) {
			return
		}
	}
	w, err := newWindow(x, *start)
	if err != nil {
		log.Fatal(err)
	}
	events := x.Events()
	second := time.NewTicker(time.Second)
	defer second.Stop()
	w.draw()
	for {
		tick := second.C
		if w.trial.before == "" {
			tick = nil
		}
		// Everything that waits is handled before the next picture.
		select {
		case ev, ok := <-events:
			if !ok {
				return
			}
			if x.Poked(ev, selection) {
				w.comeBack()
				continue
			}
			if !w.handle(ev) {
				w.closePopup()
				if w.trial.before != "" {
					w.trial.back()
				}
				return
			}
		case do := <-w.posts:
			do()
			w.dirty = true
		case <-w.saidEnd.C:
			w.said, w.dirty = "", true
		case <-tick:
			w.second()
		}
		if w.dirty && len(events) == 0 {
			w.draw()
		}
	}
}
