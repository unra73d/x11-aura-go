// Aura-dock is a small auto-hiding X11 dock that needs no system libraries.
package dock

import (
	_ "embed"
	"errors"
	"flag"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/part"
)

//go:embed config.default
var defaultConfig []byte

//go:embed panel.default
var defaultPanel []byte

// firstRun makes a config: from the old name of the dock, fridock, or the default one.
func firstRun(path string, panel bool) error {
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	if panel {
		return conf.WriteFile(path, defaultPanel)
	}
	old := filepath.Join(conf.UserDir(), "fridock")
	data, err := os.ReadFile(filepath.Join(old, "config"))
	if err != nil {
		return conf.WriteFile(path, defaultConfig)
	}
	icons, _ := filepath.Glob(filepath.Join(old, "icons", "*"))
	for _, f := range icons {
		to := filepath.Join(conf.Dir(), "icons", filepath.Base(f))
		if b, err := os.ReadFile(f); err == nil && os.MkdirAll(filepath.Dir(to), 0o700) == nil {
			if _, err := os.Stat(to); err != nil {
				conf.WriteFile(to, b)
			}
		}
	}
	return conf.WriteFile(path, splitTheme(data))
}

// splitTheme moves the colours of an old config to the shared theme, if there is none yet.
func splitTheme(data []byte) []byte {
	if _, err := os.Stat(conf.Path("theme")); err == nil {
		return data
	}
	var theme, rest []string
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		k, v, ok := strings.Cut(line, "=")
		known, err := (&conf.Theme{}).Set(strings.TrimSpace(k), strings.TrimSpace(v))
		if ok && known && err == nil {
			theme = append(theme, line)
		} else {
			rest = append(rest, line)
		}
	}
	if len(theme) == 0 || conf.WriteFile(conf.Path("theme"), []byte(strings.Join(theme, "\n")+"\n")) != nil {
		return data
	}
	conf.Reload("aura-run", "aura-notify") // they may have started before us
	return []byte(strings.Join(rest, "\n") + "\n")
}

func Main() {
	path := flag.String("config", "", "config file, instead of the usual one")
	panel := flag.Bool("panel", false, "be the panel and not the dock")
	flag.Parse()
	log.SetFlags(0)
	log.SetPrefix("aura-dock: ")
	part.Main(func(p *part.Part) error { return Run(p, *path, *panel) })
}

// Run shows the dock, or the panel. The path of the config may be empty.
func Run(p *part.Part, path string, panel bool) error {
	load, usual := loadConfig, "dock"
	if panel {
		load, usual = loadPanel, "panel"
	}
	if path == "" {
		path = conf.Path(usual)
	}
	if err := firstRun(path, panel); err != nil {
		log.Print("no config written: ", err)
	}
	cfg, err := load(path)
	if err != nil {
		return err
	}
	d, err := newDock(p, cfg, path)
	if err != nil {
		return err
	}

	events := p.Events(d.x)

	for {
		select {
		case <-p.Done():
			return p.Err()
		case ev, ok := <-events:
			if !ok {
				return errors.New("lost the X connection")
			}
			d.handle(ev)
		case done := <-d.posts:
			done()
		case <-d.wifiT.C:
			d.pollWifi()
		case <-d.volumeT.C:
			d.pollVolume()
		case <-d.showT.C:
			d.show()
		case <-d.hideT.C:
			if d.menu == nil && d.drag == nil && !d.pointerInside() {
				d.hide()
			}
		case <-d.previewT.C:
			d.previewTick()
		case <-d.tickT.C:
			if d.shown {
				d.redraw()
				d.schedule()
			}
		case <-p.Reload:
			cfg, err := load(d.path)
			if err != nil {
				log.Print("config not reloaded: ", err)
				continue
			}
			d.hide()
			d.cfg = cfg
			d.apply()
		}
	}
}
