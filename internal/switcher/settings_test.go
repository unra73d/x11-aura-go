package switcher

import (
	"reflect"
	"testing"

	"github.com/unra73d/x11-aura-go/internal/settings"
)

// The settings page shows the defaults of this program.
func TestSettingsPage(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	settings.Each("switch", func(k, v string, _, _ int) {
		c, _ := loadConfig()
		want := *c
		if c.set(k, v) != nil || !reflect.DeepEqual(*c, want) {
			t.Errorf("%s: Settings says the default is %s", k, v)
		}
	})
}
