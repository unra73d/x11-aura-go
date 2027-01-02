package conf

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// programs are those that read their config again on SIGHUP. Only those may be here: the signal ends the others.
var programs = []struct {
	name    string
	desktop bool // is a part of "aura desktop"
	theme   bool // reads the theme
}{
	{"aura-desktop", true, false}, // passes it on to its parts
	{"aura-dock", true, true},
	{"aura-notify", true, true},
	{"aura-run", true, true},
	{"aura-switch", true, true},
	{"aura-ring", true, true},
	{"aura-clip", true, true},
	{"aura-glow", true, true},
	{"aura-listen", true, false},
	{"aura-deskwidget", true, true},
	{"aura-files", false, true},
	{"aura-auth", false, true},
	{"aura-shot", false, true},
	{"aura-view", false, true},
	{"aura-notes", false, true},
	{"aura-calc", false, true},
	{"aura-wm", false, true},
}

// Programs lists the names of all that can be reloaded.
func Programs() (list []string) {
	for _, p := range programs {
		list = append(list, p.name)
	}
	return list
}

// ThemeUsers are the programs to reload when the theme changes.
func ThemeUsers() (list []string) {
	for _, p := range programs {
		if p.theme {
			list = append(list, p.name)
		}
	}
	return list
}

// Reload makes running programs with these names, such as aura-files, read their config again.
// Most parts of the desktop share one process, which reads all of it.
func Reload(names ...string) {
	dirs, _ := filepath.Glob("/proc/[0-9]*")
	for _, d := range dirs {
		st, err := os.Stat(d)
		if err != nil || int(st.Sys().(*syscall.Stat_t).Uid) != os.Getuid() {
			continue
		}
		if comm, _ := os.ReadFile(d + "/comm"); concerns(strings.TrimSpace(string(comm)), d+"/cmdline", names) {
			pid, _ := strconv.Atoi(filepath.Base(d))
			syscall.Kill(pid, syscall.SIGHUP)
		}
	}
}

func concerns(comm, cmdline string, names []string) bool {
	if comm != "aura" {
		return slices.Contains(names, comm)
	}
	// Other programs may have this name too, so look for "aura desktop" and the like.
	b, _ := os.ReadFile(cmdline)
	args := strings.Split(string(b), "\x00")
	if len(args) < 2 {
		return false
	}
	if slices.Contains(names, filepath.Base(args[0])) {
		return true // started as aura-auth -ask, for one
	}
	return args[1] == "desktop" && slices.ContainsFunc(names, shared) || slices.Contains(names, "aura-"+args[1])
}

func shared(name string) bool {
	for _, p := range programs {
		if p.name == name {
			return p.desktop
		}
	}
	return false
}
