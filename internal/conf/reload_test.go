package conf

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConcerns(t *testing.T) {
	for _, c := range []struct {
		comm, cmdline, name string
		want                bool
	}{
		{"aura-files", "", "aura-files", true},
		{"aura-files", "", "aura-dock", false},
		{"aura", "/usr/bin/aura\x00desktop\x00", "aura-dock", true},
		{"aura", "/usr/bin/aura\x00desktop\x00", "aura-files", false},
		{"aura", "/usr/bin/aura\x00files\x00", "aura-files", true},
		{"aura", "/home/me/aura\x00-split\x00", "aura-dock", false}, // the old glow
		{"aura", "/home/me/aura\x00", "aura-dock", false},
	} {
		p := filepath.Join(t.TempDir(), "cmdline")
		os.WriteFile(p, []byte(c.cmdline), 0o600)
		if got := concerns(c.comm, p, []string{c.name}); got != c.want {
			t.Errorf("%q %q %q: %v", c.comm, c.cmdline, c.name, got)
		}
	}
}
