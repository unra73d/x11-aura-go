package session

import (
	"strings"
	"testing"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

func TestWithFrames(t *testing.T) {
	rc := "<theme>\n<name>Clearlooks</name><titleLayout>C</titleLayout><font><name>sans</name><size>8</size></font></theme><name>x</name>"
	want := "<theme>\n<name>A&amp;B</name><titleLayout>C</titleLayout><font><name>sans</name><size>8</size></font></theme><name>x</name>"
	if got := withFrames(rc, "A&B", false); got != want {
		t.Error(got)
	}
	if got := withFrames(rc, "/a", true); !strings.Contains(got, "<name>/a</name><titleLayout>NLIMC<") || !strings.Contains(got, "<size>10<") {
		t.Error(got)
	}
}

func TestFrameTheme(t *testing.T) {
	got := frameTheme(conf.DefaultTheme())
	for _, line := range strings.Split(got, "\n") {
		if k, v, ok := strings.Cut(line, ": "); ok && strings.HasSuffix(k, "color") && (len(v) != 7 || v[0] != '#') {
			t.Error(line)
		}
	}
	for name, rows := range frameSigns {
		if len(rows) != 10 {
			t.Error(name, "has", len(rows), "rows")
		}
		for _, r := range rows {
			if len(r) != 10 {
				t.Error(name, r)
			}
		}
	}
	if got := xbm([]string{"#.......#."}); !strings.Contains(got, " 0x01, 0x01,") {
		t.Error(got)
	}
}
