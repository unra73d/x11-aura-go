package conf

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
)

// Reload makes running programs with these names read their config again.
func Reload(names ...string) {
	dirs, _ := filepath.Glob("/proc/[0-9]*")
	for _, d := range dirs {
		st, err := os.Stat(d)
		if err != nil || int(st.Sys().(*syscall.Stat_t).Uid) != os.Getuid() {
			continue
		}
		comm, _ := os.ReadFile(d + "/comm")
		if slices.Contains(names, strings.TrimSpace(string(comm))) {
			pid, _ := strconv.Atoi(filepath.Base(d))
			syscall.Kill(pid, syscall.SIGHUP)
		}
	}
}
