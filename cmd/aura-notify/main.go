// Aura-notify shows the notifications of other programs.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"strconv"
	"syscall"
	"time"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

type Config struct {
	conf.Theme
	Corner  string // top-right, top-left, bottom-right or bottom-left
	Timeout time.Duration
	Max     int  // how many at once
	Quiet   bool // only the critical ones
}

func loadConfig() (*Config, error) {
	theme, err := conf.LoadTheme()
	if err != nil {
		return nil, err
	}
	c := &Config{Theme: theme, Corner: "top-right", Timeout: 7 * time.Second, Max: 5}
	return c, conf.Load(conf.Path("notify"), c.set)
}

func (c *Config) set(k, v string) (err error) {
	switch k {
	case "corner":
		switch v {
		case "top-right", "top-left", "bottom-right", "bottom-left":
			c.Corner = v
		default:
			err = fmt.Errorf("bad corner %q", v)
		}
	case "timeout":
		n, e := strconv.Atoi(v)
		if err = e; err == nil && (n < 1 || n > 600) {
			err = fmt.Errorf("timeout must be 1..600 seconds")
		}
		c.Timeout = time.Duration(n) * time.Second
	case "max":
		c.Max, err = strconv.Atoi(v)
		if err == nil && (c.Max < 1 || c.Max > 20) {
			err = fmt.Errorf("max must be 1..20")
		}
	case "quiet":
		c.Quiet, err = strconv.ParseBool(v)
	default:
		if known, e := c.Theme.Set(k, v); known {
			return e
		}
		err = fmt.Errorf("unknown key %q", k)
	}
	return err
}

func main() {
	flag.Parse()
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP) // early, as the default is to end
	log.SetFlags(0)
	log.SetPrefix("aura-notify: ")
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(25)

	cfg, err := loadConfig()
	if err != nil {
		log.Fatal(err)
	}
	b, err := newBoard(cfg)
	if err != nil {
		log.Fatal(err)
	}
	srv, err := serve(b.posts)
	if err != nil {
		log.Fatal(err)
	}
	b.closed, b.invoked = srv.closed, srv.invoked

	events := b.x.Events()
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				log.Fatal("lost the X connection")
			}
			b.handle(ev)
		case do := <-b.posts:
			do(b)
		case <-srv.conn.Context().Done():
			log.Fatal("lost the D-Bus connection")
		case <-b.timer.C:
			b.expire(time.Now())
		case <-hup:
			cfg, err := loadConfig()
			if err != nil {
				log.Print("config not reloaded: ", err)
				continue
			}
			b.setConfig(cfg)
		}
	}
}
