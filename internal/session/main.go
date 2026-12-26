// Package session decides what runs on the desktop, reacts to keys, sleep and new monitors, and locks and
// ends the session. The programs belong to the process of package keeper, so they stay when this one falls.
package session

import (
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"syscall"
)

const usage = `aura-session starts the Aura desktop. Usually the login screen runs it.

  aura-session             start the desktop
  aura-session reload      read the config again and restart what has changed
  aura-session logout      close all programs and end the desktop
  aura-session lock        lock the screen
  aura-session switch-user show the login screen for somebody else; this session stays open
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
		p := program("aura-session") // the small program that starts "aura desktop"
		err = syscall.Exec(p, []string{p}, os.Environ())
	case "reload":
		err = askSession("Reload")
	case "logout", "reboot", "poweroff":
		err = askSession("Leave", cmd, flag.Arg(1) == "now")
		if way := leaveWays[cmd].logind; errors.Is(err, errNotRunning) && way != "" {
			err = logind(way) // from another desktop
		}
	case "lock":
		err = lock(cfg)
	case "switch-user":
		err = switchUser(cfg)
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

func exists(p string) bool { _, err := os.Stat(p); return !errors.Is(err, fs.ErrNotExist) }

func self() string {
	p, err := os.Executable()
	if err != nil {
		return "aura-session"
	}
	return p
}

// program finds one of our own programs next to this one, or else in PATH.
func program(name string) string {
	if p := filepath.Join(filepath.Dir(self()), name); exists(p) {
		return p
	}
	return name
}
