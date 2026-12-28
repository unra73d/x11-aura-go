package session

import (
	"os"
	"slices"
	"testing"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/part"
)

// The server for AI agents runs only with a port.
func TestAgentsPart(t *testing.T) {
	old := Agents
	defer func() { Agents = old }()
	Agents = func(*part.Part) error { return nil }
	for text, want := range map[string]bool{"": false, "access = full\n": false, "port = 0\n": false, "port = 8765\n": true} {
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		os.MkdirAll(conf.Dir(), 0o700)
		os.WriteFile(conf.Path("mcp"), []byte(text), 0o600)
		c, _ := loadConfig()
		_, rest := c.parts(func() bool { return true })
		if has := slices.ContainsFunc(rest, func(s part.Spec) bool { return s.Name == "mcp" }); has != want {
			t.Errorf("%q: the server runs: %v", text, has)
		}
	}
}
