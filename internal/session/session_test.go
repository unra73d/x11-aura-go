package session

import (
	"bytes"
	"encoding/binary"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"image"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/unra73d/x11-aura-go/internal/keeper"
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
		!maps.Equal(got.Keys, want.Keys) || got.Auth != want.Auth || got.Clip != want.Clip || got.Switch != want.Switch || got.Ring != want.Ring || got.MediaKeys != want.MediaKeys || got.LayoutNote != want.LayoutNote ||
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
		if got := ui.Cover(c.b, c.size); got != c.want {
			t.Errorf("Cover(%v, %v) = %v, want %v", c.b, c.size, got, c.want)
		}
	}
}

type fakeRunner struct{ log []string }

func (f *fakeRunner) Run(mode, name, dir string, longest time.Duration, args ...string) error {
	f.log = append(f.log, "run "+name+" "+mode)
	return nil
}

func (f *fakeRunner) Stop(name string) error { f.log = append(f.log, "stop "+name); return nil }

func TestChange(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var ready atomic.Bool
		wm, a, b := &job{name: keeper.LastJob, args: []string{"wm"}}, &job{name: "a", args: []string{"1"}}, &job{name: "b", args: []string{"1"}}
		r := &fakeRunner{}
		list := change(r, []*job{wm, a, b}, []*job{{name: "a", args: []string{"1"}}, {name: "b", args: []string{"2"}},
			{name: "slow", args: []string{"x"}, ready: ready.Load}, {name: "never", args: []string{"x"}, ready: func() bool { return false }}}, isWM)
		if want := []string{"stop b", "run b keep"}; !slices.Equal(r.log, want) || len(list) != 5 {
			t.Fatal(r.log, len(list))
		}
		time.Sleep(3 * time.Second)
		ready.Store(true)
		time.Sleep(2 * time.Second)
		synctest.Wait()
		if len(r.log) != 3 || r.log[2] != "run slow keep" {
			t.Error(r.log)
		}
		if list = change(r, list, nil, isWM); len(list) != 1 || list[0] != wm {
			t.Error("the window manager must stay")
		}
		time.Sleep(2 * time.Second) // the one that never got ready gives up
	})
}

func TestAutostartApps(t *testing.T) {
	d := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(d, "u"))
	t.Setenv("XDG_CONFIG_DIRS", filepath.Join(d, "s"))
	t.Setenv("XDG_CURRENT_DESKTOP", "Aura")
	for p, s := range map[string]string{
		"s/a.desktop": "Exec=sh", "s/b.desktop": "Exec=b", "u/b.desktop": "Hidden=true",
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

func TestLayoutTitle(t *testing.T) {
	l := []string{"us", "ua", "xx"}
	for i, want := range []string{"English", "Українська", "XX", ""} {
		if got := layoutTitle(l, i); got != want {
			t.Errorf("layout %d is %q, want %q", i, got, want)
		}
	}
	if layoutTitle(l[:1], 0) != "" {
		t.Error("one layout cannot change")
	}
}

func TestCompositorPicom(t *testing.T) {
	d := t.TempDir()
	t.Setenv("HOME", d)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(d, "u"))
	t.Setenv("XDG_CONFIG_DIRS", filepath.Join(d, "s"))
	t.Setenv("PATH", d)
	os.WriteFile(filepath.Join(d, "picom"), nil, 0o700)
	bare := []string{"picom", "--backend", "glx", "--vsync"}
	for _, setting := range []string{"auto", "picom"} {
		if got := compositor(setting); !slices.Equal(got, bare) {
			t.Errorf("%s without a config: %q", setting, got)
		}
	}
	if got := compositor("picom --backend xrender"); slices.Equal(got, bare) {
		t.Errorf("a command with options was replaced: %q", got)
	}
	os.MkdirAll(filepath.Join(d, "s/picom"), 0o700)
	os.WriteFile(filepath.Join(d, "s/picom/picom.conf"), nil, 0o600)
	if got := compositor("auto"); !slices.Equal(got, []string{"picom"}) {
		t.Errorf("with a config: %q", got)
	}
}
