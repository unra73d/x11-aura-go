package mcp

import (
	"os"
	"syscall"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/power"
)

func env(name string) string { return os.Getenv(name) }

func battery() []map[string]any {
	var list []map[string]any
	for _, b := range power.Batteries() {
		list = append(list, map[string]any{"percent": b.Percent, "state": b.State})
	}
	return list
}

func disks() (list []map[string]any) {
	seen := map[syscall.Fsid]bool{}
	for _, p := range []string{"/", conf.Home()} {
		var st syscall.Statfs_t
		if syscall.Statfs(p, &st) != nil || seen[st.Fsid] {
			continue
		}
		seen[st.Fsid] = true
		gb := func(blocks uint64) float64 { return float64(blocks*uint64(st.Bsize)/1e8) / 10 }
		list = append(list, map[string]any{"path": p, "total_gb": gb(st.Blocks), "free_gb": gb(st.Bavail)})
	}
	return list
}
