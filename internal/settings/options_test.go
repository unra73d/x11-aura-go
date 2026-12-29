package settings

import (
	"errors"
	"image"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

func TestDefaultsAreValid(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, p := range pages(&trial{}) {
		for _, o := range p.options {
			if o.kind == heading || o.kind == list || o.kind == button || o.kind == presets || o.kind == monitors {
				continue
			}
			if err := o.valid(o.get()); err != nil {
				t.Errorf("%s %s: %v", o.file, o.key, err)
			}
			if o.kind == pick && !slices.ContainsFunc(o.choices, func(c string) bool { id, _, _ := strings.Cut(c, "|"); return id == o.value }) {
				t.Errorf("%s: the default is not a choice", o.key)
			}
		}
	}
}

// The other files are compared in the tests of their programs.
func TestThemeDefaults(t *testing.T) {
	want := conf.DefaultTheme()
	Each("theme", func(k, v string, _, _ int) {
		got := want
		if known, err := got.Set(k, v); !known || err != nil || got != want {
			t.Errorf("%s: the default is not %s", k, v)
		}
	})
}

func TestSetList(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	o := option{kind: list, file: "nothing", key: "item"}
	if err := o.set("b", "a"); err != nil {
		t.Fatal(err)
	}
	if got := o.all(); !slices.Equal(got, []string{"b", "a"}) {
		t.Errorf("got %v from %s", got, conf.Path("nothing"))
	}
}

func TestValid(t *testing.T) {
	n := option{kind: number, low: 1, high: 5}
	c := option{kind: colour}
	f := option{kind: chooser, check: fileOrNothing}
	for _, bad := range []error{n.valid("0"), n.valid("x"), n.valid("6"), c.valid("red"), f.valid("/no/such"), f.valid("/tmp"), dockItem("no-such-app")} {
		if bad == nil {
			t.Error("a bad value was accepted")
		}
	}
	for _, err := range []error{n.valid("5"), c.valid("#fff000"), f.valid(""), dockItem("clock")} {
		if err != nil {
			t.Error(err)
		}
	}
}

func newTimer() *time.Timer { t := time.NewTimer(time.Hour); t.Stop(); return t }

func TestSlider(t *testing.T) {
	size := option{kind: number, low: 16, high: 256, step: 4, from: 24, to: 128}
	lock := option{kind: number, high: 480, stops: minuteStops}
	speed := option{kind: number, low: -100, high: 100, step: 5}
	for _, c := range []struct {
		o     option
		share float64
		want  int
	}{{size, 0, 24}, {size, 1, 128}, {size, 0.5, 76}, {size, -3, 24}, {lock, 0, 0}, {lock, 1, 480}, {speed, 0, -100}, {speed, 0.5, 0}, {speed, 1, 100}} {
		if got := c.o.at(c.share); got != c.want {
			t.Errorf("at %v: %d, want %d", c.share, got, c.want)
		}
	}
	for _, o := range []option{size, lock, speed} {
		for i := range 101 {
			n := o.at(float64(i) / 100)
			if back := o.at(o.share(n)); back != n {
				t.Errorf("%d comes back as %d", n, back)
			}
			if err := o.valid(o.text()); o.key != "" && err != nil {
				t.Error(err)
			}
		}
	}
	for _, c := range []struct{ n, by, want int }{{15, 1, 20}, {15, -1, 10}, {16, 1, 20}, {16, -1, 15}, {0, -1, 0}, {480, 1, 480}} {
		if got := lock.after(c.n, c.by); got != c.want {
			t.Errorf("after %d by %d: %d, want %d", c.n, c.by, got, c.want)
		}
	}
}

func TestGlow(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "-split": "-split", "--split -strength 0.3": "-split -strength 0.3", "-edge=top -depth 90": "-edge top -depth 90",
		"-mic -fps 30": "-mic -fps 30", "-edge bottom -strength 0.5": "", "-split=false": "",
	} {
		if got := parseGlow(in).String(); got != want {
			t.Errorf("%q became %q, want %q", in, got, want)
		}
	}
}

func TestColours(t *testing.T) {
	for _, s := range append([]string{"#181a20b0", "#8fc7ff", "#12345678"}, swatches...) {
		c, err := conf.ParseColor(s)
		if err != nil {
			t.Fatal(err)
		}
		back := fromHSV(toHSV(c))
		back.A = c.A
		if hexColour(back) != s {
			t.Errorf("%s became %s", s, hexColour(back))
		}
	}
	for _, p := range themes {
		for _, v := range p.values() {
			if _, err := conf.ParseColor(v[1]); err != nil {
				t.Errorf("%s: %v", p.name, err)
			}
		}
	}
	if !themes[0].inUse(conf.DefaultTheme()) {
		t.Error("the first theme must be the one without a config")
	}
}

func TestHotkeys(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("PATH", "")
	w := &window{pages: []page{{}}, saidEnd: newTimer(), thumbs: &thumbs{}}
	w.setKey("", "super+t", "xterm")
	w.setKey("super+l", "super+k", "aura-session lock")
	if k := sessionKeys(); k["super+t"] != "xterm" || k["super+l"] != "" || k["super+k"] != "aura-session lock" || k["print"] != "aura-shot" {
		t.Error(k)
	}
	w.setKey("", "alt+tab", "xterm")
	if sessionKeys()["alt+tab"] != "" || !w.bad {
		t.Error("a hotkey of another program was taken")
	}
	o := hotkeyList()
	o.store(slices.DeleteFunc(o.lines(), func(s string) bool { return s == "print" }))
	if k := sessionKeys(); k["print"] != "" || k["super+t"] != "xterm" {
		t.Error(k)
	}
	if s := keysText("super+shift+f1"); s != "Super + Shift + F1" {
		t.Error(s)
	}
}

func TestXkb(t *testing.T) {
	const data = "! model\n  pc101  Generic\n\n! layout\n  us              English (US)\n  ua              Ukrainian\n\n! option\n  grp:toggle   Right Alt\n"
	l := parseXkb(data, "layout")
	if len(l) != 2 || l[1].id != "ua" || l[1].label != "Ukrainian" {
		t.Error(l)
	}
}

func TestGTKFont(t *testing.T) {
	for in, want := range map[string][2]string{"Noto Sans 11": {"Noto Sans", "11"}, "Sans": {"Sans", "11"}, "": {"", "11"}, "A 3 9.5": {"A 3", "10"}} {
		if f, s := splitGTKFont(in); f != want[0] || s != want[1] {
			t.Errorf("%q: %q %q", in, f, s)
		}
	}
}

func TestSide(t *testing.T) {
	r := image.Rect(100, 100, 200, 150)
	for want, p := range map[string]image.Point{"right": {260, 130}, "left": {20, 120}, "below": {150, 220}, "above": {160, 20}} {
		if got := side(p, r); got != want {
			t.Errorf("%v is %s, want %s", p, got, want)
		}
	}
}

func TestInFrontOfWidgets(t *testing.T) {
	if got := inFrontOfWidgets([]string{"firefox", "clock", "mpv", "battery", "wifi"}, "gimp"); !slices.Equal(got, []string{"firefox", "clock", "mpv", "gimp", "battery", "wifi"}) {
		t.Error(got)
	}
}

func TestMenuSearch(t *testing.T) {
	m := newMenu("", []choice{{id: "us", label: "English (US)"}, {id: "gb", label: "English (UK)"}, {id: "ua", label: "Ukrainian"}}, nil)
	for q, want := range map[string]string{"ukr": "ua", "uk": "ua", "gb": "gb", "english": "us"} {
		m.field.Text = []rune(q)
		m.search()
		if len(m.found) == 0 || m.found[0].id != want {
			t.Errorf("%q found %v", q, m.found)
		}
	}
	m.field.Text = nil
	m.search()
	if len(m.found) != 3 {
		t.Error("an empty search must show everything")
	}
}

func TestLook(t *testing.T) {
	d := t.TempDir()
	for _, n := range []string{"a.PNG", "b.jpg", ".c.png", "d.txt"} {
		os.WriteFile(d+"/"+n, nil, 0o600)
	}
	os.Mkdir(d+"/e", 0o700)
	if p, f := look(d); len(p) != 2 || len(f) != 1 {
		t.Error(p, f)
	}
}

func TestDictate(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	f := func(label string) *option {
		for _, o := range listenOptions() {
			if o.label == label {
				return &o
			}
		}
		t.Fatal("no option ", label)
		return nil
	}
	file := func(key string) string { return (&option{file: "listen", key: key}).get() }
	f("Mark as dictated").set("true")
	f("Microphone level").set("250")
	if file("tag") != "dictated" || file("level") != "2.50" || f("Mark as dictated").get() != "true" || f("Microphone level").get() != "250" {
		t.Errorf("tag %q, level %q", file("tag"), file("level"))
	}
	f("Mark as dictated").set("false")
	f("Microphone level").set("0")
	if file("tag") != "" || file("level") != "" {
		t.Errorf("not cleared: tag %q, level %q", file("tag"), file("level"))
	}
	for _, o := range listenOptions() {
		if err := o.valid(o.get()); err != nil {
			t.Error(o.label, err)
		}
	}
}

func TestTurnOnDictation(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", "unix:path=/nowhere")
	f, _ := conf.Open(conf.Path("session"))
	f.Set("autostart", "~/a/dictate/start.sh", "other")
	if err := f.Save(); err != nil {
		t.Fatal(err)
	}
	o := partSwitch("listen", "", "")
	if o.get() != "true" {
		t.Error("the old way to start it is not seen")
	}
	o.set("true")
	f, _ = conf.Open(conf.Path("session"))
	if f.Get("listen", "") != "true" || !slices.Equal(f.All("autostart"), []string{"other"}) {
		t.Error(f.Get("listen", ""), f.All("autostart"))
	}
	o.set("false")
	if o.get() != "false" {
		t.Error("it does not turn off")
	}
}

func TestAuraColours(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if err := auraColours()[0].set("own"); err != nil {
		t.Fatal(err)
	}
	l := auraColours()
	if len(l) != 5 {
		t.Fatal("two colours and a switch are missing:", len(l))
	}
	if err := errors.Join(l[3].set("#00ff00"), l[4].set("true")); err != nil {
		t.Fatal(err)
	}
	th, err := conf.LoadTheme()
	if err != nil || th.Aura != "own" || th.AuraColors[1].G != 255 || th.AuraColors[2].A != 255 || len(auraColours()) != 6 {
		t.Fatal(th, err)
	}
}

func TestSaveLeavesTheSessionAlone(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	d := t.TempDir()
	os.WriteFile(d+"/aura-session", []byte("#!/bin/sh\necho called; exit 1\n"), 0o700)
	t.Setenv("PATH", d)
	if err := (&option{file: "session", key: "dark"}).set("true"); err != nil {
		t.Error("a test reached aura-session:", err)
	}
}
