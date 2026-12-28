package dock

import (
	"testing"

	"github.com/godbus/dbus/v5"
)

func TestOwnerSignal(t *testing.T) {
	posted := 0
	tray := &Tray{post: func(func()) { posted++ }}
	const name = "org.freedesktop.DBus.NameOwnerChanged"
	signals := make(chan *dbus.Signal, 3)
	signals <- &dbus.Signal{Sender: "org.freedesktop.DBus", Name: name}
	signals <- &dbus.Signal{Sender: ":1.99", Name: name, Body: []any{":1.5", ":1.5", ""}}
	signals <- &dbus.Signal{Sender: "org.freedesktop.DBus", Name: name, Body: []any{":1.5", ":1.5", ""}}
	close(signals)
	tray.listen(signals)
	if posted != 2 { // the one from the bus, and the end of the bus
		t.Error(posted, "posted")
	}
}
