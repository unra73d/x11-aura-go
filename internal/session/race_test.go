package session

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// config puts a session file where loadConfig looks for it.
func config(t *testing.T, text string) {
	d := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", d)
	os.MkdirAll(filepath.Join(d, "aura"), 0o700)
	os.WriteFile(filepath.Join(d, "aura/session"), []byte(text), 0o600)
}

// D-Bus runs every Reload in a goroutine of its own.
func TestReloadsTakeTurns(t *testing.T) {
	config(t, "battery_warning = false\ncompositor = none\nwm = none\n")
	t.Setenv("PATH", "") // nothing is started
	s := &Session{cfg: newConfig(), changed: make(chan struct{}, 1), battery: make(chan struct{})}
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if err := s.reload(); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
}

func TestBadLine(t *testing.T) {
	for _, line := range []string{"lock_after = ten", "lock_after = 1000", "lock_on_sleep = ys", "wallpaper_color = red", "dpi = 5"} {
		config(t, line+"\n")
		c, err := loadConfig()
		want := newConfig()
		if err == nil || c == nil || c.LockAfter != want.LockAfter || c.LockOnSleep != want.LockOnSleep || c.Color != want.Color || c.DPI != want.DPI {
			t.Errorf("%s: %v, %+v", line, err, c)
		}
	}
	config(t, "wm = none\ncompositor = none\nbattery_warning = false\nnonsense = 1\n")
	t.Setenv("PATH", "")
	s := &Session{cfg: newConfig(), changed: make(chan struct{}, 1)}
	if err := s.reload(); err == nil || s.cfg.WM != "none" {
		t.Error("the good lines must be applied and the bad one told:", err, s.cfg.WM)
	}
}
