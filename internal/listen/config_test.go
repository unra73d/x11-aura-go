package listen

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfig(t *testing.T) {
	p := filepath.Join(t.TempDir(), "aura", "listen")
	c, err := ReadConfig(p) // makes the file
	if err != nil || c.Key != "Control_R" || c.Model != "live" || c.Tag != "" || c.Level != "" {
		t.Fatalf("%+v %v", c, err)
	}
	os.WriteFile(p, []byte("tag =\nlevel =\nmodel = ~/m\nidle = 10\n"), 0o600)
	if c, err := ReadConfig(p); err != nil || c.Tag != "" || c.Level != "" || c.Idle.Minutes() != 10 {
		t.Errorf("%+v %v", c, err)
	}
	for _, bad := range []string{"key = F1", "tag = <b>", "level = loud", "idle = 0", "model =", "x = 1"} {
		os.WriteFile(p, []byte(bad), 0o600)
		if _, err := ReadConfig(p); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}
