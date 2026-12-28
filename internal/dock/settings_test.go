package dock_test

import (
	"reflect"
	"strconv"
	"testing"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/dock"
	"github.com/unra73d/x11-aura-go/internal/settings"
)

// The settings page shows the defaults and limits of the dock and the panel.
func TestSettingsPage(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for file, load := range map[string]func(string) (*dock.Config, error){"dock": dock.LoadConfig, "panel": dock.LoadPanel} {
		settings.Each(file, func(k, v string, low, high int) {
			c, _ := load(conf.Path(file))
			want := *c
			if dock.Set(c, k, v) != nil || !reflect.DeepEqual(*c, want) {
				t.Errorf("%s %s: Settings says the default is %s", file, k, v)
			}
			bad := func(n int) bool { return dock.Set(c, k, strconv.Itoa(n)) != nil }
			// The delays have no upper limit: there the page only ends its slider.
			if high > 0 && (bad(low) || bad(high) || !bad(low-1) || k != "show_delay" && k != "hide_delay" && !bad(high+1)) {
				t.Errorf("%s %s: Settings says %d..%d", file, k, low, high)
			}
		})
	}
}
