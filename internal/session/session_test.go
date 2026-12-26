package session

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"maps"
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
		got.Autostart != nil || got.LockAfter != want.LockAfter || got.ScreenOff != want.ScreenOff || got.Dark != want.Dark ||
		!maps.Equal(got.Keys, want.Keys) || got.Auth != want.Auth || got.Clip != want.Clip || got.Switch != want.Switch || got.MediaKeys != want.MediaKeys ||
		got.BatteryWarning != want.BatteryWarning || got.DPI != 0 || got.XDGAutostart != want.XDGAutostart || got.Locker != want.Locker {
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

func TestWarner(t *testing.T) {
	w := &warner{}
	for i, c := range []struct {
		pct  int
		down bool
		want int
	}{{50, true, 0}, {20, true, 20}, {19, true, 0}, {9, true, 10}, {8, true, 0}, {5, true, 5}, {4, true, 0}, {4, false, 0}, {4, true, 5}} {
		if got := w.check(c.pct, c.down); got != c.want {
			t.Errorf("step %d: got %d, want %d", i, got, c.want)
		}
	}
}

func TestBrightness(t *testing.T) {
	for _, top := range []int{7, 100, 1515, 96000} {
		v := top
		for range 200 {
			next := brighterBy(v, top, -1)
			if next < 1 || next > v {
				t.Fatalf("of %d: %d became %d", top, v, next)
			}
			v = next
		}
		low := v
		for range 200 {
			v = brighterBy(v, top, 1)
		}
		if low < 1 || low > top/50+1 || v != top {
			t.Errorf("of %d: from %d to %d", top, low, v)
		}
	}
}

func TestXSettings(t *testing.T) {
	b := xsettings(7, map[string]any{"Xft/DPI": int32(98304), "Net/ThemeName": "Abcde"})
	want := []byte{0, 0, 0, 0, 7, 0, 0, 0, 2, 0, 0, 0,
		1, 0, 13, 0, 'N', 'e', 't', '/', 'T', 'h', 'e', 'm', 'e', 'N', 'a', 'm', 'e', 0, 0, 0, 7, 0, 0, 0, 5, 0, 0, 0, 'A', 'b', 'c', 'd', 'e', 0, 0, 0,
		0, 0, 7, 0, 'X', 'f', 't', '/', 'D', 'P', 'I', 0, 7, 0, 0, 0}
	want = binary.LittleEndian.AppendUint32(want, 98304)
	if !bytes.Equal(b, want) {
		t.Errorf("got\n%v\nwant\n%v", b, want)
	}
}

func TestBattery(t *testing.T) {
	d := t.TempDir()
	if _, _, ok := battery(d); ok {
		t.Error("found a battery in an empty folder")
	}
	for f, s := range map[string]string{"BAT0/capacity": "40\n", "BAT0/status": "Discharging\n", "BAT1/capacity": "20\n", "BAT1/status": "Unknown\n"} {
		os.MkdirAll(filepath.Join(d, filepath.Dir(f)), 0o700)
		os.WriteFile(filepath.Join(d, f), []byte(s), 0o600)
	}
	if p, down, ok := battery(d); p != 30 || !down || !ok {
		t.Error(p, down, ok)
	}
}
