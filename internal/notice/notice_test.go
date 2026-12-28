package notice

import (
	"testing"

	"github.com/godbus/dbus/v5"
)

func TestAnswer(t *testing.T) {
	const face = name + "."
	owner := &dbus.Signal{Sender: "org.freedesktop.DBus", Name: "org.freedesktop.DBus.NameOwnerChanged",
		Body: []any{name, ":1.2", ""}}
	now := &dbus.Signal{Name: face + "ActionInvoked", Body: []any{uint32(7), "now"}}
	other := &dbus.Signal{Name: face + "ActionInvoked", Body: []any{uint32(8), "now"}}
	for i, c := range []struct {
		signals []*dbus.Signal
		want    string
	}{
		{[]*dbus.Signal{{}, other, now}, "now"},
		{[]*dbus.Signal{owner, now}, ""}, // the service is gone: nothing more will come
		{[]*dbus.Signal{{Name: face + "NotificationClosed", Body: []any{uint32(7), uint32(2)}}, now}, ""},
		{nil, ""}, // the connection is closed
	} {
		ch := make(chan *dbus.Signal, len(c.signals))
		for _, s := range c.signals {
			ch <- s
		}
		close(ch)
		if got := Answer(ch, 7); got != c.want {
			t.Error(i, got)
		}
	}
}
