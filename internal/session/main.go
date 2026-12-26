// Aura-session starts the desktop, keeps its programs running, and ends it.
package session

import (
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/part"
)

const usage = `aura-session starts the Aura desktop. Usually the login screen runs it.

  aura-session             start the desktop
  aura-session reload      read the config again and restart what has changed
  aura-session logout      close all programs and end the desktop
  aura-session lock        lock the screen
  aura-session suspend     lock the screen and sleep
  aura-session reboot
  aura-session poweroff
  aura-session logout now  do not wait for programs that have unsaved files;
                           works with reboot and poweroff too
  aura-session wallpaper   draw the wallpaper again
`

//go:embed session.default
var defaultConfig []byte

func Main() {
	log.SetFlags(0)
	log.SetPrefix("aura-session: ")
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	flag.Parse()
	cfg, err := loadConfig()
	if err != nil {
		if flag.NArg() > 0 {
			log.Fatal(err)
		}
		log.Print(err, "; using the default settings") // a typo must not lock anyone out
		cfg = newConfig()
	}
	switch cmd := flag.Arg(0); cmd {
	case "":
		err = live(cfg)
	case "reload":
		err = askSession("Reload")
	case "logout", "reboot", "poweroff":
		err = askSession("Leave", cmd, flag.Arg(1) == "now")
		if way := leaveWays[cmd].logind; errors.Is(err, errNotRunning) && way != "" {
			err = logind(way) // from another desktop
		}
	case "lock":
		err = lock(cfg)
	case "suspend":
		// The login screen comes after the sleep: a session in the background may not ask for it.
		if err = coverScreen(cfg); err == nil || errors.Is(err, errNoLocker) {
			err = logind("Suspend")
		}
	case "wallpaper":
		err = drawWallpaper(cfg)
	default:
		flag.Usage()
		os.Exit(2)
	}
	if err != nil {
		log.Fatal(err)
	}
}

func live(cfg *Config) error {
	part.Frugal(2)
	if os.Getenv("DISPLAY") == "" {
		return errors.New("DISPLAY is not set: start Aura from the login screen, or with startx")
	}
	if err := findBus(); err != nil {
		return err
	}
	if p := conf.Path("session"); !exists(p) {
		if err := errors.Join(os.MkdirAll(conf.Dir(), 0o700), conf.WriteFile(p, defaultConfig)); err != nil {
			log.Print("no config written: ", err)
		}
	}
	os.Setenv("XDG_CURRENT_DESKTOP", "Aura")
	os.Setenv("XDG_SESSION_DESKTOP", "aura")
	os.Setenv("DESKTOP_SESSION", "aura")
	os.Setenv("XDG_SESSION_TYPE", "x11")
	// The menu commands of the dock call aura-session, so it has to be in PATH.
	if dir := filepath.Dir(self()); !inPath(dir) {
		os.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	}

	s, err := newSession(cfg)
	if err != nil {
		return err
	}
	sig := make(chan os.Signal, 1)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	s.start()
	select {
	case <-sig:
	case <-s.over:
	}
	s.stop()
	return nil
}

// knownBus finds the bus of the user, and reports whether there is one.
func knownBus() bool {
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") != "" {
		return true
	}
	p := filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "bus")
	if !filepath.IsAbs(p) || !exists(p) {
		return false
	}
	return os.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+p) == nil
}

// findBus makes sure that there is a session bus, if needed by starting again under a new one.
func findBus() error {
	if knownBus() {
		return nil
	}
	p, err := exec.LookPath("dbus-run-session")
	if err != nil {
		return errors.New("there is no D-Bus session bus, and no dbus-run-session to start one")
	}
	return syscall.Exec(p, append([]string{p, "--", program("aura-session")}, os.Args[1:]...), os.Environ())
}

func exists(p string) bool { _, err := os.Stat(p); return !errors.Is(err, fs.ErrNotExist) }

func self() string {
	p, err := os.Executable()
	if err != nil {
		return "aura-session"
	}
	return p
}

func inPath(dir string) bool {
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if d == dir {
			return true
		}
	}
	return false
}

// program finds one of our own programs next to this one, or else in PATH.
func program(name string) string {
	if p := filepath.Join(filepath.Dir(self()), name); exists(p) {
		return p
	}
	return name
}
