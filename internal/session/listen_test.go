package session

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/unra73d/x11-aura-go/internal/speech"
)

func TestOldListenStart(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("XDG_DATA_HOME", "")
	write := func(p string, text string) {
		os.MkdirAll(filepath.Dir(p), 0o700)
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(home, ".config/aura/session"), "listen = false\nautostart = ~/a/listen/start.sh\nautostart = other\n")
	if c, err := loadConfig(); err != nil || c.Listen || len(c.Autostart) != 2 {
		t.Errorf("without models: %v %v %v", c.Listen, c.Autostart, err)
	}
	for _, f := range []string{"lib/libonnxruntime.so", "lib/libsherpa-onnx-c-api.so", "model-live/tokens.txt"} {
		write(filepath.Join(speech.Dir(speech.Listen), f), "")
	}
	if c, err := loadConfig(); err != nil || !c.Listen || len(c.Autostart) != 1 || c.Autostart[0] != "other" {
		t.Errorf("with models: %v %v %v", c.Listen, c.Autostart, err)
	}
}
