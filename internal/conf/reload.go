package conf

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// Reload makes running programs with these names, such as aura-files, read their config again.
// Most parts of the desktop share one process, which reads all of it.
func Reload(names ...string) {
	if strings.HasSuffix(os.Args[0], ".test") {
		return // a test must not reach the programs of the user
	}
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
	return args[1] == "desktop" && slices.ContainsFunc(names, shared) || slices.Contains(names, "aura-"+args[1])
}

func shared(name string) bool {
	switch name {
	case "aura-desktop", "aura-dock", "aura-notify", "aura-run", "aura-switch", "aura-ring", "aura-clip", "aura-listen":
		return true
	}
	return false
}
