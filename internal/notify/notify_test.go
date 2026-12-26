package notify

import (
	"slices"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func TestPlain(t *testing.T) {
	for in, want := range map[string]string{
		"<b>Hi</b> &amp; <a href=\"x\">you</a>": "Hi & you",
		"a < b and c > d":                       "a < b and c > d",
		"if x<body then":                        "if x<body then",
	} {
		if got := plain(in); got != want {
			t.Errorf("plain(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNewNote(t *testing.T) {
	v := dbus.MakeVariant
	n := newNote("app", "file:///a%20b.png", "S\x01", "", []string{"default", "", "ok", "OK", "odd"},
		map[string]dbus.Variant{"urgency": v(byte(2))}, -1)
	if n.level != -1 || n.icon != "/a b.png" || n.summary != "S" || !n.fallback || !slices.Equal(n.actions, []action{{"ok", "OK"}}) ||
		!n.critical || n.timeout >= 0 {
		t.Errorf("%+v", n)
	}
	if n := newNote("app", "", "", "", nil, nil, 1500); n.timeout != 1500*time.Millisecond || n.summary != "app" || n.critical || n.low {
		t.Errorf("%+v", n)
	}
}

func TestRawImage(t *testing.T) {
	img := func(w, h, stride int32, alpha bool, n int) dbus.Variant {
		return dbus.MakeVariant([]any{w, h, stride, alpha, int32(8), int32(4), make([]byte, n)})
	}
	if rawImage(img(2, 2, 8, true, 16)) == nil || rawImage(img(1, 2, 4, false, 7)) == nil {
		t.Error("a good image was refused")
	}
	for _, v := range []dbus.Variant{img(2, 2, 8, true, 15), img(2, 2, 4, true, 16), img(-1, 2, 8, true, 16),
		img(4096, 4096, 2147483647, true, 16), {}, dbus.MakeVariant("x")} {
		if rawImage(v) != nil {
			t.Errorf("a bad image was accepted: %.60v", v)
		}
	}
}
