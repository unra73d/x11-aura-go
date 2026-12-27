package clip

import (
	"slices"
	"strings"
	"testing"

	"github.com/unra73d/x11-aura-go/internal/ui"
)

// copied lets the history take what a program offers.
func copied(h *history, offers map[string]string) (asked []string) {
	var types []string
	for k := range offers {
		types = append(types, k)
	}
	h.take(h.serial, types, func(target string, then func([]byte)) {
		asked = append(asked, target)
		then([]byte(offers[target]))
	})
	return asked
}

func texts(h *history) (l []string) {
	for _, t := range h.things {
		l = append(l, string(t.data["UTF8_STRING"]))
	}
	return l
}

// What a password manager marks is not read, not remembered and not offered again.
func TestSecret(t *testing.T) {
	for _, mark := range secret {
		h := &history{max: 10}
		copied(h, map[string]string{"UTF8_STRING": "before"})
		asked := copied(h, map[string]string{"UTF8_STRING": "password", mark: "secret"})
		if len(asked) != 0 || !h.hidden || h.holds != nil || !slices.Equal(texts(h), []string{"before"}) {
			t.Error(mark, asked, texts(h))
		}
		copied(h, map[string]string{"UTF8_STRING": "after"})
		if h.hidden || !slices.Equal(texts(h), []string{"after", "before"}) {
			t.Error(mark, "stays hidden", texts(h))
		}
	}
}

func TestTake(t *testing.T) {
	h := &history{max: 10}
	asked := copied(h, map[string]string{"UTF8_STRING": "a", "text/html": "<b>a</b>", "TIMESTAMP": "", ui.Brief: "1"})
	if !slices.Equal(asked, []string{"UTF8_STRING", "text/html"}) || !h.brief || len(h.holds.data) != 2 {
		t.Error(asked, h.brief)
	}
	copied(h, map[string]string{"UTF8_STRING": strings.Repeat("x", maxText+1)})
	if len(h.things) != 1 {
		t.Error("a too long text was kept")
	}
	copied(h, map[string]string{"image/png": strings.Repeat("x", maxImage)})
	if len(h.things) != 2 || h.brief {
		t.Error("a picture was not kept")
	}
	h.serial++ // something else was copied meanwhile
	h.take(h.serial-1, []string{"UTF8_STRING"}, func(string, func([]byte)) { t.Error("an old answer was used") })
}

func TestDoubles(t *testing.T) {
	h := &history{max: 10}
	for _, s := range []string{"a", "b", "a"} {
		copied(h, map[string]string{"UTF8_STRING": s})
	}
	if !slices.Equal(texts(h), []string{"a", "b"}) {
		t.Error(texts(h))
	}
}

func TestLimits(t *testing.T) {
	h := &history{max: 3}
	for _, s := range []string{"a", "b", "c", "d"} {
		copied(h, map[string]string{"UTF8_STRING": s})
	}
	if !slices.Equal(texts(h), []string{"d", "c", "b"}) {
		t.Error("number", texts(h))
	}
	h = &history{max: 10}
	for _, s := range []string{"1", "2", "3"} {
		copied(h, map[string]string{"image/png": strings.Repeat(s, maxTotal/2)})
	}
	if len(h.things) != 2 || h.things[0].data["image/png"][0] != '3' {
		t.Error("size", len(h.things))
	}
}

// A program that ends leaves its copy to be offered again. What has nothing to show must not
// appear in the list then.
func TestNothingToShow(t *testing.T) {
	h := &history{max: 10}
	copied(h, map[string]string{"text/uri-list": "file:///a"})
	if h.holds == nil {
		t.Fatal("not kept for the program's end")
	}
	h.remember(h.holds) // as offer does
	if len(h.things) != 0 {
		t.Error("a blank entry")
	}
}

func TestForget(t *testing.T) {
	h := &history{max: 10}
	copied(h, map[string]string{"UTF8_STRING": "a"})
	copied(h, map[string]string{"UTF8_STRING": "b"})
	h.forget(h.things[1])
	if h.holds == nil || !slices.Equal(texts(h), []string{"b"}) {
		t.Error("an old one", texts(h))
	}
	h.forget(h.holds)
	if h.holds != nil || len(h.things) != 0 {
		t.Error("it would come back")
	}
}
