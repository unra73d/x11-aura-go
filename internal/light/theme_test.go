package light

import (
	"testing"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

func TestOf(t *testing.T) {
	th := conf.DefaultTheme()
	if Of(th) != Spectrum {
		t.Error("the rainbow is the default")
	}
	th.Set("aura_look", "own")
	if _, err := th.Set("aura_colors", "#ff0000, #0000ff"); err != nil {
		t.Fatal(err)
	}
	for i, c := range Of(th) {
		if red := c[0] > c[2]; red != (i%2 == 0) {
			t.Error("wrong colour", i, c)
		}
	}
	for _, bad := range []string{"", "red", "#1,#2", "#ff0000,#ff0000,#ff0000,#ff0000"} {
		if _, err := th.Set("aura_colors", bad); err == nil {
			t.Error(bad, "was taken")
		}
	}
	if _, err := th.Set("aura_look", "neon"); err == nil {
		t.Error("neon was taken")
	}
}
