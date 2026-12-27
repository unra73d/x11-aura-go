package wm

import (
	"testing"

	"github.com/jezek/xgb/xproto"
)

func TestWithdrawn(t *testing.T) {
	const root, frame = 1, 2
	for _, c := range []struct {
		name string
		c    client
		at   xproto.Window
		seq  uint16
		want bool
	}{
		{"unmapped by the program", client{shown: true}, frame, 7, true},
		{"hidden by us", client{hideSeq: 7}, frame, 7, false},
		{"withdrawn while hidden", client{hideSeq: 7}, root, 9, true},
		{"the root hears of a shown window", client{shown: true}, root, 9, false},
		{"a mapped window goes into its frame", client{wasMapped: true, reparentSeq: 5}, root, 5, false},
		{"withdrawn later", client{wasMapped: true, reparentSeq: 5}, root, 9, true},
		{"new window, never mapped", client{reparentSeq: 5}, root, 5, true},
	} {
		c.c.frame = frame
		if got := c.c.withdrawn(c.at, root, c.seq); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}
