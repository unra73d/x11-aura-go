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
	"strconv"
	"syscall"

	"github.com/unra73d/x11-aura-go/internal/ui"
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
  aura-session volume up|down|set PERCENT|mute [on|off]
                           change the speaker volume, mute or unmute it
  aura-session brightness up|down|set PERCENT
                           change the brightness of the screen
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
		log.Print(err) // a typo must not lock anyone out: go on with what could be read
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
		if perr := ui.Prepare(); perr != nil {
			log.Print(perr)
		}
		err = lock(cfg)
	case "switch-user":
		if perr := ui.Prepare(); perr != nil {
			log.Print(perr)
		}
		err = switchUser(cfg)
	case "suspend":
		if perr := ui.Prepare(); perr != nil {
			log.Print(perr)
		}
		// The login screen comes after the sleep: a session in the background may not ask for it.
		if err = coverScreen(cfg); err == nil || errors.Is(err, errNoLocker) {
			err = logind("Suspend")
		}
	case "wallpaper":
		err = drawWallpaper(cfg)
	case "volume":
		err = volumeCommand(flag.Args()[1:])
	case "brightness":
		err = brightnessCommand(flag.Args()[1:])
	default:
		flag.Usage()
		os.Exit(2)
	}
	if err != nil {
		log.Fatal(err)
	}
}

func volumeCommand(args []string) error {
	if len(args) == 0 {
		return errors.New("say volume up, down, set PERCENT or mute [on|off]")
	}
	switch args[0] {
	case "up":
		if len(args) != 1 {
			return errors.New("volume up takes no argument")
		}
		return askSession("StepVolume", volumeStep)
	case "down":
		if len(args) != 1 {
			return errors.New("volume down takes no argument")
		}
		return askSession("StepVolume", -volumeStep)
	case "set":
		n, err := percentArg(args)
		if err != nil {
			return err
		}
		return askSession("SetVolume", n)
	case "mute":
		switch len(args) {
		case 1:
			return askSession("ToggleMute")
		case 2:
			on, err := parseMute(args[1])
			if err != nil {
				return err
			}
			return askSession("SetMute", on)
		}
		return errors.New("volume mute takes on or off, or nothing to toggle")
	}
	return fmt.Errorf("unknown volume command %q", args[0])
}

func brightnessCommand(args []string) error {
	if len(args) == 0 {
		return errors.New("say brightness up, down or set PERCENT")
	}
	switch args[0] {
	case "up":
		if len(args) != 1 {
			return errors.New("brightness up takes no argument")
		}
		return askSession("StepBrightness", 1)
	case "down":
		if len(args) != 1 {
			return errors.New("brightness down takes no argument")
		}
		return askSession("StepBrightness", -1)
	case "set":
		n, err := percentArg(args)
		if err != nil {
			return err
		}
		return askSession("SetBrightness", n)
	}
	return fmt.Errorf("unknown brightness command %q", args[0])
}

func percentArg(args []string) (int, error) {
	if len(args) != 2 {
		return 0, errors.New("set needs a percent")
	}
	n, err := strconv.Atoi(args[1])
	if err != nil {
		return 0, fmt.Errorf("%q is not a percent", args[1])
	}
	return n, nil
}

func parseMute(s string) (bool, error) {
	switch s {
	case "on":
		return true, nil
	case "off":
		return false, nil
	}
	return false, fmt.Errorf("%q is not on or off", s)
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
