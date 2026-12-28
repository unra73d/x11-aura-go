package view

import (
	"os"
	"testing"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

// A bad line is reported; the others count, and it changes nothing.
func TestBadConfig(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	os.MkdirAll(conf.Dir(), 0o700)
	os.WriteFile(conf.Path("theme"), []byte("text = red\n"), 0o600)
	os.WriteFile(conf.Path("view"), []byte("junk\naccent = #010203\n"), 0o600)
	c, err := loadConfig()
	if c == nil || err == nil {
		t.Fatal(c, err)
	}
	if c.Accent.B != 3 {
		t.Errorf("the good lines are lost: %+v", c)
	}
}
