package session

import (
	"reflect"
	"strconv"
	"testing"

	"github.com/unra73d/x11-aura-go/internal/settings"
)

// The settings page shows the defaults and limits of this program.
func TestSettingsPage(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	settings.Each("session", func(k, v string, low, high int) {
		if k == "dpi" || k == "mouse_speed" || k == "touchpad_speed" || k == "mouse_natural_scroll" || k == "mouse_left_handed" ||
			k == "touchpad_tap" || k == "touchpad_natural_scroll" || k == "touchpad_typing_off" { // unset means the device stays as it is
			return
		}
		c, _ := loadConfig()
		want := *c
		if c.set(k, v) != nil || !reflect.DeepEqual(*c, want) {
			t.Errorf("%s: Settings says the default is %s", k, v)
		}
		bad := func(n int) bool { return c.set(k, strconv.Itoa(n)) != nil }
		if high > 0 && (bad(low) || bad(high) || !bad(low-1) || !bad(high+1)) {
			t.Errorf("%s: Settings says %d..%d", k, low, high)
		}
	})
}
