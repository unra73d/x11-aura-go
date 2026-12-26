// Aura-session starts the desktop and keeps its programs running. It is a program of its own, and not
// a part of aura, because it is there all the time and a small program needs less memory.
package main

import (
	"os"
	"strings"
	"syscall"

	"github.com/unra73d/x11-aura-go/internal/keeper"
)

// These make the runtime of Go small. They have to be there before it starts.
var small = []string{"GOMAXPROCS=1", "GOGC=off", "GOMEMLIMIT=8MiB", "GODEBUG=disablethp=1"}

const again = "AURA_SESSION_SMALL"

func say(s string) { os.Stderr.WriteString("aura-session: " + s + "\n") }

func fatal(s string) {
	say(s)
	os.Exit(1)
}

func main() {
	self, err := os.Executable()
	if err != nil {
		fatal(err.Error())
	}
	dir := self[:strings.LastIndex(self, "/")]
	if len(os.Args) > 1 { // reload, lock and the like
		fatal(syscall.Exec(dir+"/aura", append([]string{"aura", "session"}, os.Args[1:]...), os.Environ()).Error())
	}
	if os.Getenv("DISPLAY") == "" {
		fatal("DISPLAY is not set: start Aura from the login screen, or with startx")
	}
	if os.Getenv("DBUS_SESSION_BUS_ADDRESS") == "" {
		bus := os.Getenv("XDG_RUNTIME_DIR") + "/bus"
		if _, err := os.Stat(bus); err == nil && bus[0] == '/' && bus != "/bus" {
			os.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path="+bus)
		} else {
			run := "/usr/bin/dbus-run-session"
			fatal("no D-Bus session bus, and " + run + ": " + syscall.Exec(run, []string{run, "--", self}, os.Environ()).Error())
		}
	}
	if os.Getenv(again) == "" {
		syscall.Exec(self, os.Args, append(append(os.Environ(), again+"=1"), small...))
	}
	os.Unsetenv(again)
	for _, v := range small {
		os.Unsetenv(v[:strings.Index(v, "=")])
	}
	for k, v := range map[string]string{"XDG_CURRENT_DESKTOP": "Aura", "XDG_SESSION_DESKTOP": "aura", "DESKTOP_SESSION": "aura", "XDG_SESSION_TYPE": "x11"} {
		os.Setenv(k, v)
	}
	// The menu commands of the dock call aura-session, so it has to be in PATH.
	if path := os.Getenv("PATH"); !strings.Contains(":"+path+":", ":"+dir+":") {
		os.Setenv("PATH", dir+":"+path)
	}
	if s := keeper.Run([]string{dir + "/aura", "desktop"}, os.Environ(), say); s != "" {
		fatal(s)
	}
}
