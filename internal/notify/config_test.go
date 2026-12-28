package notify

import (
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

// A bad line is reported; the others count, and it changes nothing.
func TestBadConfig(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	os.MkdirAll(conf.Dir(), 0o700)
	os.WriteFile(conf.Path("theme"), []byte("text = red\n"), 0o600)
	os.WriteFile(conf.Path("notify"), []byte("junk\ntimeout = 3\nmax = 2\n"), 0o600)
	c, err := loadConfig()
	if c == nil || err == nil {
		t.Fatal(c, err)
	}
	if c.Timeout != 3*time.Second || c.Max != 2 {
		t.Errorf("the good lines are lost: %+v", c)
	}
	want := *c
	for _, bad := range []string{"corner = middle", "timeout = 0", "timeout = 601", "timeout = x", "max = 0", "max = x", "quiet = maybe", "aura = maybe", "text = red"} {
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
