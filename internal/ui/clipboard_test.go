package ui

import (
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
)

// A transfer in pieces that the receiver has left must not stay.
func TestTransfers(t *testing.T) {
	now := time.Now()
	list := func() []*transfer {
		return []*transfer{{to: 1, prop: 1, moved: now}, {to: 1, prop: 2, moved: now.Add(-2 * stalled)}, {to: 2, prop: 1, moved: now}}
	}
	if l := without(list(), 1, 1); len(l) != 2 || l[0].prop != 2 || l[1].to != 2 {
		t.Error("asked again", l)
	}
	if l := alive(list(), now); len(l) != 2 || l[0].prop != 1 || l[1].to != 2 {
		t.Error("given up", l)
	}
	c := &Clipboard{sending: list()}
	if c.Handle(xproto.DestroyNotifyEvent{Window: 3}) || len(c.sending) != 3 {
		t.Error("another window")
	}
	if !c.Handle(xproto.DestroyNotifyEvent{Window: 1}) || len(c.sending) != 1 || !c.Busy() {
		t.Error("window gone", c.sending)
	}
	if c.Handle(xproto.DestroyNotifyEvent{Window: 2}); c.Busy() {
		t.Error("still busy")
	}
}
