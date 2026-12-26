package speech

import (
	"os"
	"path/filepath"
	"testing"
)

func TestReady(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	for part, files := range needed {
		for _, f := range files {
			if Ready(part) {
				t.Error(part, "is ready without", f)
			}
			p := filepath.Join(Dir(part), f)
			os.MkdirAll(filepath.Dir(p), 0o755)
			os.WriteFile(p, nil, 0o600)
		}
		if !Ready(part) {
			t.Error(part, "is not ready")
		}
	}
}
