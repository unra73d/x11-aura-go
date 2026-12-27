package dock

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

// A bad line is reported; the others count, and it changes nothing.
func TestBadConfig(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	os.MkdirAll(conf.Dir(), 0o700)
	os.WriteFile(conf.Path("theme"), []byte("text = red\n"), 0o600)
	os.WriteFile(conf.Path("dock"), []byte("junk\nposition = top\nicon_size = 64\n"), 0o600)
	c, err := loadConfig(conf.Path("dock"))
	if c == nil || err == nil {
		t.Fatal(c, err)
	}
	if c.Position != "top" || c.IconSize != 64 {
		t.Errorf("the good lines are lost: %+v", c)
	}
	want := *c
	for _, bad := range []string{"position = up", "icon_size = 5", "icon_size = x", "autohide = maybe", "fill = maybe", "tooltips = maybe", "previews = maybe", "tray = maybe", "show_delay = -1", "hide_delay = x", "animation = x", "menu.a = x", "text = red"} {
		k, v, _ := strings.Cut(bad, " = ")
		if c.set(k, v) == nil {
			t.Errorf("%q was accepted", bad)
		}
		if !reflect.DeepEqual(*c, want) {
			t.Errorf("%q changed the config", bad)
			*c = want
		}
	}
}

func TestBadPanelConfig(t *testing.T) {
	p := t.TempDir() + "/panel"
	os.WriteFile(p, []byte("junk\nheight = 40\nitem = clock\n"), 0o600)
	c, err := loadPanel(p)
	if c == nil || err == nil || c.Height != 40 || c.IconSize != 40 {
		t.Fatal(c, err)
	}
	for _, bad := range []string{"position = left", "height = 5", "height = x", "menu = maybe", "title = maybe", "clock_center = maybe", "item = firefox"} {
		k, v, _ := strings.Cut(bad, " = ")
		if c.set(k, v) == nil || c.Position != "top" || c.Height != 40 || !c.MenuButton || !c.Title || !c.ClockCenter || len(c.Items) != 1 {
			t.Errorf("%q: %+v", bad, c)
		}
	}
}
