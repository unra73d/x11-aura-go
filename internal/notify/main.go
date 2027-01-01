// Aura-notify shows the notifications of other programs.
package notify

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"time"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/part"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

type Config struct {
	conf.Theme
	Corner  string // top-right, top-left, bottom-right or bottom-left
	Timeout time.Duration
	Max     int  // how many at once
	Quiet   bool // only the critical ones
	Light   bool // around the cards
}

func loadConfig() (*Config, error) {
	c := &Config{Corner: "top-right", Timeout: 7 * time.Second, Max: 5, Light: true}
	return c, conf.LoadThemed(conf.Path("notify"), &c.Theme, c.set)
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
		n := 0
		if err = conf.SetInt(&n, k, v, 1, 600); err == nil {
			c.Timeout = time.Duration(n) * time.Second
		}
	case "max":
		err = conf.SetInt(&c.Max, k, v, 1, 20)
	case "aura":
		switch v { // the colours were here before they moved to the theme
		case "spectrum", "icon", "accent":
			v = "true"
		case "none":
			v = "false"
		}
		err = conf.SetBool(&c.Light, v)
	case "quiet":
		err = conf.SetBool(&c.Quiet, v)
	default:
		err = c.Theme.Key(k, v)
	}
	return err
}

func Main() {
	flag.Parse()
	log.SetFlags(0)
	log.SetPrefix("aura-notify: ")
	if err := ui.Prepare(); err != nil {
		log.Fatal(err)
	}
	part.Main(Run)
}

// Run shows the notifications.
func Run(p *part.Part) error {
	cfg := conf.Logged(loadConfig())
	b, err := newBoard(p, cfg)
	if err != nil {
		return err
	}
	srv, err := serve(p, b.posts)
	if err != nil {
		return err
	}
	b.closed, b.invoked = srv.closed, srv.invoked

	events := p.Events(b.x)
	for {
		select {
		case <-p.Done():
			return p.Err()
		case ev, ok := <-events:
			if !ok {
				return errors.New("lost the X connection")
			}
			b.handle(ev)
		case do := <-b.posts:
			do(b)
		case <-srv.conn.Context().Done():
			return errors.New("lost the D-Bus connection")
		case <-b.timer.C:
			b.expire(time.Now())
		case <-b.pulse.C:
			b.glow()
		case <-p.Reload:
			b.setConfig(conf.Logged(loadConfig()))
		}
	}
}
