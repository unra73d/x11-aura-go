package scenario

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

//go:embed fakes
var fixtures embed.FS

//go:embed widgets
var widgetFiles embed.FS

// setup is what a desktop starts with; the options below fill it in.
type setup struct {
	hasDock, hasPanel bool
	dockItems         []string
	panelLines        []string
	widgets           []string
	fakes             []string
	devices           []hardwareDev
	configs           []configFile
	radio             bool
}

// configFile is a whole file of ~/.config/aura written before the session starts.
type configFile struct{ name, text string }

// device is a folder of the system that a fixture fills, as the kernel shows it; files/NAME links to it.
type hardwareDev struct{ name, root string }

// opt changes a setup.
type opt func(*setup)

func dock(items ...string) opt { return func(s *setup) { s.hasDock, s.dockItems = true, items } }
func fake(names ...string) opt { return func(s *setup) { s.fakes = append(s.fakes, names...) } }
func battery() opt             { return hardware("battery", "/sys/class/power_supply") }
func backlight() opt           { return hardware("backlight", "/sys/class/backlight") }
func firmware() opt            { return hardware("firmware", "/sys/firmware") }
func config(name, text string) opt {
	return func(s *setup) { s.configs = append(s.configs, configFile{name, text}) }
}

// hardware puts the fixture fakes/NAME.start into the folder root of the system, and removes it again at the end.
func hardware(name, root string) opt {
	return func(s *setup) { s.devices = append(s.devices, hardwareDev{name, root}) }
}

// wifi is the Wi-Fi card, the radio switch and /dev/rfkill. The test plays the kernel: what Aura writes to /dev/rfkill
// sets the soft switch.
func wifi() opt {
	return func(s *setup) {
		hardware("net", "/sys/class/net")(s)
		hardware("rfkill", "/sys/class/rfkill")(s)
		s.radio = true
	}
}

// panel puts widgets into one place of the panel: "left", "center" or "right", in this order.
func panel(zone string, items ...string) opt {
	return func(s *setup) {
		s.hasPanel = true
		for _, w := range items {
			s.panelLines = append(s.panelLines, zone+" = "+w)
		}
	}
}

// widgets copies test widgets from test/scenario/widgets into the widgets of Aura.
func widgets(names ...string) opt { return func(s *setup) { s.widgets = append(s.widgets, names...) } }

// start creates a desktop with its fakes and waits for the bar.
func start(t *testing.T, opts ...opt) *desktop {
	d := newDesktop(t)
	var s setup
	for _, o := range opts {
		o(&s)
	}
	files := filepath.Join(d.home, "files")
	d.must(os.MkdirAll(files, 0o755))
	t.Setenv("AURA_FILES", files)
	var copyDir func(src, dst string)
	copyDir = func(src, dst string) {
		d.must(os.MkdirAll(dst, 0o755))
		entries, _ := fixtures.ReadDir(src)
		for _, e := range entries {
			if e.IsDir() {
				copyDir(src+"/"+e.Name(), filepath.Join(dst, e.Name()))
			} else {
				d.write(filepath.Join(dst, e.Name()), d.fixture(src+"/"+e.Name()), 0o644)
			}
		}
	}
	empty := func(root string) {
		entries, _ := os.ReadDir(root)
		for _, e := range entries {
			os.RemoveAll(filepath.Join(root, e.Name()))
		}
	}
	for _, dv := range s.devices {
		empty(dv.root)
		copyDir("fakes/"+dv.name+".start", dv.root)
		d.must(os.Symlink(dv.root, filepath.Join(files, dv.name)))
		t.Cleanup(func() { empty(dv.root) })
	}
	if s.radio {
		kernelSwitch(t, files)
	}
	var paths []string
	for _, name := range s.fakes {
		dir := filepath.Join(files, name)
		d.write(filepath.Join(dir, name), d.fixture("fakes/"+name), 0o755)
		entries, _ := fixtures.ReadDir("fakes/" + name + ".start")
		for _, e := range entries {
			d.write(filepath.Join(dir, e.Name()), d.fixture("fakes/"+name+".start/"+e.Name()), 0o644)
		}
		if name == "wpa_cli" { // as on a real computer, where it is not in the PATH of a user
			sbin := "/usr/local/sbin/" + name
			d.write(sbin, []byte("#!/bin/sh\nexec "+filepath.Join(dir, name)+" \"$@\"\n"), 0o755)
			t.Cleanup(func() { os.Remove(sbin) })
			continue
		}
		paths = append(paths, dir)
	}
	t.Setenv("PATH", strings.Join(append(paths, os.Getenv("PATH")), string(os.PathListSeparator)))
	config := filepath.Join(d.home, ".config/aura")
	for _, name := range s.widgets {
		body, err := widgetFiles.ReadFile("widgets/" + name + ".lua")
		d.must(err)
		d.write(filepath.Join(config, "widgets", name+".lua"), body, 0o644)
	}
	if s.hasDock || s.hasPanel {
		session := fmt.Sprintf("dock = %v\npanel = %v\n", s.hasDock, s.hasPanel)
		d.write(filepath.Join(config, "session"), []byte(session), 0o644)
	}
	if s.hasDock {
		lines := []string{"position = bottom", "autohide = false", "fill = false", "tray = false", "icon_size = 64"}
		for _, w := range s.dockItems {
			lines = append(lines, "item = "+w)
		}
		d.write(filepath.Join(config, "dock"), []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	}
	if s.hasPanel {
		lines := []string{"position = top", "height = 40", "menu = false", "title = false", "clock_center = false", "autohide = false"}
		lines = append(lines, s.panelLines...)
		d.write(filepath.Join(config, "panel"), []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	}
	for _, c := range s.configs {
		d.write(filepath.Join(config, c.name), []byte(c.text), 0o644)
	}
	d.start()
	if s.hasDock || s.hasPanel {
		d.must(d.Shows("aura-dock", ""))
	}
	return d
}
func (d *desktop) write(path string, data []byte, mode os.FileMode) {
	d.must(os.MkdirAll(filepath.Dir(path), 0o755))
	d.must(os.WriteFile(path, data, mode))
}
func (d *desktop) fixture(name string) []byte {
	b, err := fixtures.ReadFile(name)
	d.must(err)
	return b
}
func (d *desktop) step(name string) { d.stepName, d.limit = name, 0 }
