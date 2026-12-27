package dock

import (
	"slices"
	"testing"
)

// Every widget that a new panel holds is known, and only widgets are.
func TestWidgets(t *testing.T) {
	var ids []string
	for _, w := range Widgets {
		ids = append(ids, w.ID)
		if w.draw == nil || w.small == nil || !slices.Contains(PanelItems, w.ID) {
			t.Error(w.ID)
		}
	}
	if !slices.Equal(ids, []string{"clock", "battery", "keyboard", "wifi", "volume"}) || len(PanelItems) != len(ids) {
		t.Error(ids, PanelItems) // as Settings offers them
	}
	if FindWidget("menu") != nil || FindWidget("title") != nil || FindWidget("firefox") != nil {
		t.Error("a config cannot name these")
	}
}
