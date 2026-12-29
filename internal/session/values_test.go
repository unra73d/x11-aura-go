package session

import (
	"reflect"
	"strings"
	"testing"
)

func TestBadValuesChangeNothing(t *testing.T) {
	c := newConfig()
	want := *newConfig()
	for _, bad := range []string{"dock = maybe", "panel = x", "auth = x", "key = x", "clip = x", "ring = x", "switch = x", "media_keys = x",
		"layout_note = x", "battery_warning = x", "lock_after = 481", "screen_off = x", "dark = x", "dpi = 5", "dpi = x", "listen = x",
		"frieren = x", "notify = x", "run = x", "glow = x", "wallpaper_color = red", "lock_on_sleep = x", "xdg_autostart = x",
		"mouse_speed = 101", "mouse_speed = x", "touchpad_speed = -101",
		"mouse_natural_scroll = maybe", "mouse_left_handed = x", "touchpad_tap = x", "touchpad_natural_scroll = yes", "touchpad_typing_off = x"} {
		k, v, _ := strings.Cut(bad, " = ")
		if c.set(k, v) == nil || !reflect.DeepEqual(*c, want) {
			t.Errorf("%q was accepted or changed the config", bad)
			*c = *newConfig()
		}
	}
}
