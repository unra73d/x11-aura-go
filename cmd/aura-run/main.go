// Aura-run finds and starts programs. It waits in the background for its hotkey.
package main

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"syscall"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const (
	selection = "_AURA_RUN" // held by the running copy
	showMsg   = "_AURA_RUN_SHOW"
)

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

func main() {
	show := flag.Bool("show", false, "open the window of the copy that runs in the background")
	flag.Parse()
	log.SetFlags(0)
	log.SetPrefix("aura-run: ")
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(25)

	x, err := ui.Open()
	if err != nil {
		log.Fatal(err)
	}
	if *show {
		w := x.Owner(selection)
		if w == 0 {
			log.Fatal("it is not running in the background")
		}
		ev := xproto.ClientMessageEvent{Format: 32, Window: w, Type: x.Atom(showMsg),
			Data: xproto.ClientMessageDataUnionData32New(make([]uint32, 5))}
		xproto.SendEvent(x.Conn, false, w, 0, string(ev.Bytes()))
		x.Sync()
		return
	}
	cfg, err := loadConfig()
	if err != nil {
		log.Fatal(err)
	}
	b := newBox(x, cfg)
	if !x.Claim(selection, b.win) {
		log.Fatal("it is already running")
	}
	b.grab()

	events := x.Events()
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				log.Fatal("lost the X connection")
			}
			b.handle(ev)
		case <-hup:
			cfg, err := loadConfig()
			if err != nil {
				log.Print("config not reloaded: ", err)
				continue
			}
			b.close()
			b.setConfig(cfg)
			b.grab()
		}
	}
}
