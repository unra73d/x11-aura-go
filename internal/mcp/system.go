package mcp

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

func env(name string) string { return os.Getenv(name) }

func battery(root string) []map[string]any {
	var list []map[string]any
	dirs, _ := filepath.Glob(filepath.Join(root, "BAT*"))
	for _, d := range dirs {
		read := func(f string) string {
			b, _ := os.ReadFile(filepath.Join(d, f))
			return strings.TrimSpace(string(b))
		}
		if n, err := strconv.Atoi(read("capacity")); err == nil {
			list = append(list, map[string]any{"percent": n, "state": read("status")})
		}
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
