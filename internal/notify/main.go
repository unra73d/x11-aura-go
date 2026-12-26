// Aura-notify shows the notifications of other programs.
package notify

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"strconv"
	"time"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/part"
)

type Config struct {
	conf.Theme
	Corner  string // top-right, top-left, bottom-right or bottom-left
	Timeout time.Duration
	Max     int    // how many at once
	Quiet   bool   // only the critical ones
	Aura    string // its colours: spectrum, icon, accent, or none for no light
}

func loadConfig() (*Config, error) {
	theme, err := conf.LoadTheme()
	if err != nil {
		return nil, err
	}
	c := &Config{Theme: theme, Corner: "top-right", Timeout: 7 * time.Second, Max: 5, Aura: "spectrum"}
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
	case "aura":
		if v != "spectrum" && v != "icon" && v != "accent" && v != "none" {
			err = fmt.Errorf("aura must be spectrum, icon, accent or none, not %q", v)
		}
		c.Aura = v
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

func Main() {
	flag.Parse()
	log.SetFlags(0)
	log.SetPrefix("aura-notify: ")
	part.Main(Run)
}

// Run shows the notifications.
func Run(p *part.Part) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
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
			cfg, err := loadConfig()
			if err != nil {
				log.Print("config not reloaded: ", err)
				continue
			}
			b.setConfig(cfg)
		}
	}
}
