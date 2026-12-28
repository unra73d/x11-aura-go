// Package notice is the client side of desktop notifications. The service itself is package notify.
package notice

import (
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	name = "org.freedesktop.Notifications"
	path = "/org/freedesktop/Notifications"
)

// Default leaves it to the service how long a notification stays. With 0 it stays until it is closed.
const Default = -time.Millisecond

// Note is one notification.
type Note struct {
	App               string // "Aura" if empty
	ID                uint32 // the notification to replace
	Icon, Title, Body string
	Actions           []string // pairs of a key and its label
	Hints             map[string]dbus.Variant
	Timeout           time.Duration
}

// Send shows a notification and returns its id. If that fails, the id is the one that was to be replaced.
func Send(bus *dbus.Conn, n Note) (id uint32, err error) {
	if n.App == "" {
		n.App = "Aura"
	}
	id = n.ID
	err = bus.Object(name, path).Call(name+".Notify", 0, n.App, n.ID, n.Icon, n.Title, n.Body, n.Actions, n.Hints,
		int32(n.Timeout.Milliseconds())).Store(&id)
	return id, err
}

// Show is Send over the shared connection, for a caller that does not wait for an answer.
func Show(n Note) (uint32, error) {
	bus, err := dbus.SessionBus()
	if err != nil {
		return n.ID, err
	}
	return Send(bus, n)
}

// Close takes a notification away.
func Close(bus *dbus.Conn, id uint32) {
	bus.Object(name, path).Call(name+".CloseNotification", 0, id)
}

// Watch subscribes to what becomes of notifications. Call it before Send, so that a quick answer is not lost.
// The bus must be the caller's own connection.
func Watch(bus *dbus.Conn) <-chan *dbus.Signal {
	signals := make(chan *dbus.Signal, 16)
	bus.Signal(signals)
	bus.AddMatchSignal(dbus.WithMatchInterface(name), dbus.WithMatchObjectPath(path))
	bus.AddMatchSignal(dbus.WithMatchSender("org.freedesktop.DBus"), dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchArg(0, name))
	return signals
}

// Answer waits for the next action that the user takes on notification id. It returns "" when there will be
// none: the notification is closed, or the service or the connection is gone.
func Answer(signals <-chan *dbus.Signal, id uint32) string {
	for sig := range signals {
		b := sig.Body
		if sig.Name == "org.freedesktop.DBus.NameOwnerChanged" && sig.Sender == "org.freedesktop.DBus" && len(b) == 3 && b[0] == name && b[1] != "" {
			break
		}
		if len(b) < 2 || b[0] != any(id) {
			continue
		}
		switch sig.Name {
		case name + ".ActionInvoked":
			key, _ := b[1].(string)
			return key
		case name + ".NotificationClosed":
			return ""
		}
	}
	return ""
}
