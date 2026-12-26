package live

import (
	"math"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
)

func TestPatternGoesOn(t *testing.T) {
	p := pattern(rand.New(rand.NewPCG(1, 2)), 61, 2)
	for y := range high {
		for x := range wide {
			if v := p[y*wide+x]; v < 0 || v > 1 {
				t.Fatal(v)
			}
		}
		if d := math.Abs(p[y*wide] - p[y*wide+wide-1]); d > .25 {
			t.Fatal("the sides do not meet:", d)
		}
	}
	for x := range wide {
		if d := math.Abs(p[x] - p[(high-1)*wide+x]); d > .05 {
			t.Fatal("above and below do not meet:", d)
		}
	}
}

func TestOnBattery(t *testing.T) {
	d := t.TempDir()
	if onBattery(d) {
		t.Error("a computer without a battery")
	}
	os.Mkdir(filepath.Join(d, "AC"), 0o700)
	for s, want := range map[string]bool{"0\n": true, "1\n": false} {
		os.WriteFile(filepath.Join(d, "AC", "online"), []byte(s), 0o600)
		if onBattery(d) != want {
			t.Error(s)
		}
	}
}
