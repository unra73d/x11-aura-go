package greeter

import (
	"bufio"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/godbus/dbus/v5"
	"github.com/unra73d/x11-aura-go/internal/conf"
)

// --- the config ---

const (
	configPath = "/etc/lightdm/aura-greeter.conf"
	choicePath = "/etc/lightdm/lightdm.conf.d/90-aura-greeter.conf"
	program    = "/usr/bin/aura-greeter"
)

type Config struct {
	conf.Theme
	Wallpaper string // a picture, or the name of a sky
	Users     string // list, type, or auto for what LightDM wants
}

func loadConfig(path string) (*Config, error) {
	c := &Config{Theme: conf.DefaultTheme(), Wallpaper: "aura", Users: "auto"}
	return c, conf.Load(path, c.set)
}

func (c *Config) set(k, v string) error {
	switch k {
	case "wallpaper":
		c.Wallpaper = v
	case "users":
		if v != "auto" && v != "list" && v != "type" {
			return fmt.Errorf("users must be auto, list or type, not %q", v)
		}
		c.Users = v
	default:
		if known, err := c.Theme.Set(k, v); known {
			return err
		}
		return fmt.Errorf("unknown key %q", k)
	}
	return nil
}

// --- users and sessions ---

type user struct{ name, full string }

func (u user) label() string {
	if u.full != "" {
		return u.full
	}
	return u.name
}

// readUsers lists the people in a passwd file.
func readUsers(path string) (list []user) {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	for sc := bufio.NewScanner(f); sc.Scan(); {
		p := strings.Split(sc.Text(), ":")
		if len(p) < 7 {
			continue
		}
		id, err := strconv.Atoi(p[2])
		shell := filepath.Base(p[6])
		if err != nil || id < 1000 || id >= 60000 || shell == "nologin" || shell == "false" {
			continue
		}
		full, _, _ := strings.Cut(p[4], ",")
		list = append(list, user{p[0], strings.TrimSpace(full)})
	}
	slices.SortFunc(list, func(a, b user) int { return strings.Compare(a.label(), b.label()) })
	return list
}

type session struct{ id, name string }

// readSessions lists what LightDM can start. The first one is what the user had the last time.
func readSessions(dirs ...string) []session {
	list := []session{{"", "Last session"}}
	for _, d := range dirs {
		files, _ := filepath.Glob(filepath.Join(d, "*.desktop"))
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			s := session{id: strings.TrimSuffix(filepath.Base(f), ".desktop")}
			hidden := false
			for l := range strings.Lines(string(b)) {
				k, v, _ := strings.Cut(strings.TrimSpace(l), "=")
				switch {
				case k == "Name" && s.name == "":
					s.name = v
				case (k == "Hidden" || k == "NoDisplay") && v == "true":
					hidden = true
				case k == "TryExec":
					if _, err := exec.LookPath(v); err != nil {
						hidden = true
					}
				}
			}
			if s.name != "" && !hidden && !slices.ContainsFunc(list, func(o session) bool { return o.id == s.id }) {
				list = append(list, s)
			}
		}
	}
	return list
}

// The last user is remembered in the home of the greeter.
func statePath() string { return filepath.Join(conf.Home(), ".cache", "aura-greeter", "user") }

func lastUser() string {
	b, _ := os.ReadFile(statePath())
	return strings.TrimSpace(string(b))
}

func rememberUser(name string) {
	if err := os.MkdirAll(filepath.Dir(statePath()), 0o700); err == nil {
		os.WriteFile(statePath(), []byte(name+"\n"), 0o600)
	}
}

// --- power ---

type power struct{ label, method string }

// powers are the ways to turn the computer off that are allowed here.
func powers() (list []power) {
	bus, err := dbus.ConnectSystemBus()
	if err != nil {
		return nil
	}
	defer bus.Close()
	for _, p := range []power{{"Sleep", "Suspend"}, {"Restart", "Reboot"}, {"Shut down", "PowerOff"}} {
		var can string
		if login(bus).Call("org.freedesktop.login1.Manager.Can"+p.method, 0).Store(&can) == nil && can == "yes" {
			list = append(list, p)
		}
	}
	return list
}

func login(bus *dbus.Conn) dbus.BusObject {
	return bus.Object("org.freedesktop.login1", "/org/freedesktop/login1")
}

func (p power) run() error {
	bus, err := dbus.ConnectSystemBus()
	if err != nil {
		return err
	}
	defer bus.Close()
	return login(bus).Call("org.freedesktop.login1.Manager."+p.method, 0, false).Err
}

// --- turning it on ---

// setup makes LightDM show this program, or the one from before again.
func setup(undo bool) error {
	if os.Geteuid() != 0 {
		return errors.New("this needs an administrator: sudo aura-greeter setup")
	}
	if undo {
		if err := os.Remove(choicePath); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		fmt.Println("LightDM shows its old login window again, from the next time on.")
		return nil
	}
	if _, err := os.Stat("/usr/share/xgreeters/aura-greeter.desktop"); err != nil {
		return errors.New("the package of Aura has to be installed first")
	}
	if _, err := os.Stat("/etc/lightdm"); err != nil {
		return errors.New("there is no LightDM on this computer")
	}
	if _, err := os.Stat(configPath); errors.Is(err, fs.ErrNotExist) {
		text := firstConfig("/etc/lightdm/lightdm-gtk-greeter.conf", os.Getenv("SUDO_USER"))
		if err := os.WriteFile(configPath, []byte(text), 0o644); err != nil {
			return err
		}
		fmt.Println("The look is in", configPath)
	}
	if err := os.MkdirAll(filepath.Dir(choicePath), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(choicePath, []byte("# Made by aura-greeter setup. \"aura-greeter setup undo\" removes it.\n[Seat:*]\ngreeter-session=aura-greeter\n"), 0o644); err != nil {
		return err
	}
	fmt.Println("Done. The next login window is the one of Aura. If it is wrong, press Ctrl+Alt+F3, log in there and run\n  sudo aura-greeter setup undo")
	return nil
}

// firstConfig takes over the picture of the old login window, and the colours of the user who runs setup.
func firstConfig(old, name string) string {
	var b strings.Builder
	b.WriteString("# The login window of Aura. The colours work as in ~/.config/aura/theme.\n")
	b.WriteString("# wallpaper is a picture that everybody may read, or aura or aura-silk for a sky.\n")
	b.WriteString("# aura_shape is cloud or rays, for the light around the card.\n")
	b.WriteString("# users: list shows the names, type asks for one, auto does what LightDM is set to.\n")
	picture := "aura"
	text, _ := os.ReadFile(old)
	for l := range strings.Lines(string(text)) {
		if k, v, ok := strings.Cut(strings.TrimSpace(l), "="); ok && strings.TrimSpace(k) == "background" && strings.HasPrefix(strings.TrimSpace(v), "/") {
			picture = strings.TrimSpace(v)
		}
	}
	fmt.Fprintf(&b, "wallpaper = %s\nusers = list\naura_shape = cloud\n", picture)
	for l := range strings.Lines(string(themeOf(name))) {
		k, v, ok := strings.Cut(strings.TrimSpace(l), "=")
		k, v = strings.TrimSpace(k), strings.TrimSpace(v)
		t := conf.DefaultTheme()
		switch k {
		case "background", "text", "accent", "highlight", "aura_look", "aura_colors":
			if known, err := t.Set(k, v); ok && known && err == nil {
				fmt.Fprintf(&b, "%s = %s\n", k, v)
			}
		}
	}
	return b.String()
}

// themeOf reads the colours of a user. It runs as root, so it does not follow a link that the user could set.
func themeOf(name string) []byte {
	if name == "" || strings.ContainsAny(name, "/.") {
		return nil
	}
	f, err := os.Open("/etc/passwd")
	if err != nil {
		return nil
	}
	defer f.Close()
	for sc := bufio.NewScanner(f); sc.Scan(); {
		if p := strings.Split(sc.Text(), ":"); len(p) > 5 && p[0] == name {
			path := filepath.Join(p[5], ".config", "aura", "theme")
			if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() || st.Size() > 1<<16 {
				return nil
			}
			b, _ := os.ReadFile(path)
			return b
		}
	}
	return nil
}
