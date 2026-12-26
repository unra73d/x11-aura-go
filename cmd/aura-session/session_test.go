package main

import (
	"errors"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDefaultConfig(t *testing.T) {
	d := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", d)
	os.MkdirAll(filepath.Join(d, "aura"), 0o700)
	os.WriteFile(filepath.Join(d, "aura/session"), defaultConfig, 0o600)
	got, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	want := newConfig()
	if got.WM != want.WM || got.Color != want.Color || got.Glow != want.Glow || got.LockOnSleep != want.LockOnSleep ||
		got.Autostart != nil || got.XDGAutostart != want.XDGAutostart || got.Locker != want.Locker {
		t.Errorf("the file and newConfig differ: %+v and %+v", got, want)
	}
}

func TestCover(t *testing.T) {
	for _, c := range []struct {
		b    image.Rectangle
		size image.Point
		want image.Rectangle
	}{
		{image.Rect(0, 0, 200, 100), image.Pt(50, 50), image.Rect(50, 0, 150, 100)},
		{image.Rect(10, 10, 110, 210), image.Pt(10, 10), image.Rect(10, 60, 110, 160)},
		{image.Rect(0, 0, 16, 9), image.Pt(1600, 900), image.Rect(0, 0, 16, 9)},
	} {
		if got := cover(c.b, c.size); got != c.want {
			t.Errorf("cover(%v, %v) = %v, want %v", c.b, c.size, got, c.want)
		}
	}
}

func count(path string) int { b, _ := os.ReadFile(path); return len(b) }

func TestJobRestartsAndStops(t *testing.T) {
	p := filepath.Join(t.TempDir(), "log")
	j := &job{name: "test", args: []string{"/bin/sh", "-c", "printf x >> " + p + "; exit 1"}, maxWait: time.Second}
	j.start()
	time.Sleep(1200 * time.Millisecond) // starts at 0 and 0.5 s, then at 1.5 s
	j.stop()
	if n := count(p); n != 2 {
		t.Errorf("started %d times, want 2", n)
	}
	time.Sleep(time.Second)
	if n := count(p); n != 2 {
		t.Error("it was started after stop")
	}
}

func TestJobStopReachesChildren(t *testing.T) {
	p := filepath.Join(t.TempDir(), "log")
	j := &job{name: "test", args: []string{"/bin/sh", "-c", "(while :; do printf x >> " + p + "; sleep 0.05; done) & wait"}, maxWait: time.Second}
	j.start()
	time.Sleep(300 * time.Millisecond)
	j.stop()
	n := count(p)
	time.Sleep(300 * time.Millisecond)
	if n == 0 || count(p) != n {
		t.Error("a child is still running")
	}
}

func TestJobExited(t *testing.T) {
	var got error = errors.New("not called")
	j := &job{name: "test", args: []string{"/bin/true"}, maxWait: time.Second, exited: func(err error) bool { got = err; return true }}
	j.start()
	<-j.done
	if got != nil {
		t.Error(got)
	}
}

func TestAutostartApps(t *testing.T) {
	d := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(d, "u"))
	t.Setenv("XDG_CONFIG_DIRS", filepath.Join(d, "s"))
	t.Setenv("XDG_CURRENT_DESKTOP", "Aura")
	for p, s := range map[string]string{
		"s/a.desktop": "Exec=a", "s/b.desktop": "Exec=b", "u/b.desktop": "Hidden=true",
		"s/c.desktop": "Exec=c\nOnlyShowIn=GNOME;", "u/d.desktop": "Exec=d\nX-GNOME-Autostart-enabled=false",
	} {
		p = filepath.Join(d, filepath.Dir(p), "autostart", filepath.Base(p))
		os.MkdirAll(filepath.Dir(p), 0o700)
		os.WriteFile(p, []byte("[Desktop Entry]\nName=x\n"+s+"\n"), 0o600)
	}
	if l := autostartApps(); len(l) != 1 || l[0].ID != "a" {
		t.Errorf("got %d programs", len(l))
	}
}
