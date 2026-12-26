package dock

import (
	"testing"

	"github.com/unra73d/x11-aura-go/internal/apps"
)

func TestKeepEntry(t *testing.T) {
	d := &Dock{cfg: &Config{}}
	last := func(it *Item) string {
		list := d.menuEntries(it)
		if len(list) == 0 {
			return ""
		}
		return list[len(list)-1].label
	}
	for want, it := range map[string]*Item{
		"Keep in dock":     {app: &apps.App{ID: "a"}},
		"Remove from dock": {app: &apps.App{ID: "a"}, pinned: true},
		"":                 {widget: "clock", pinned: true},
	} {
		if got := last(it); got != want {
			t.Errorf("got %q, want %q", got, want)
		}
	}
}
