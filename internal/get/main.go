// Aura-get downloads the speech models when dictation or the voice is turned on. The session starts it.
package get

import (
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/speech"
)

const usage = `aura-get downloads what dictation or the voice needs, into ~/.local/share/aura.
What is there already is not downloaded again.

  aura-get listen
  aura-get frieren
`

var errOff = errors.New("turned off")

func Main() {
	log.SetFlags(0)
	log.SetPrefix("aura-get: ")
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	always := flag.Bool("always", false, "do not stop when it is turned off in the settings")
	flag.Parse()
	part := flag.Arg(0)
	p, ok := parts[part]
	if !ok {
		flag.Usage()
		os.Exit(2)
	}
	dir := speech.Dir(part)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Fatal(err)
	}
	lock, err := os.OpenFile(filepath.Join(filepath.Dir(dir), "."+part+".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		log.Fatal(err)
	}
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		return // another one is at it
	}
	if speech.Ready(part) {
		return
	}
	card := newCard(p.name)
	g := &getter{dir: dir, tmp: filepath.Join(filepath.Dir(dir), "."+part+".new"), total: p.size,
		tell: card.progress, off: func() bool { return !*always && !wanted(part) }}
	err = g.get(p)
	switch {
	case err == nil:
		os.RemoveAll(g.tmp)
		card.last(p.name+" is ready", p.ready)
	case errors.Is(err, errOff):
		card.close()
	default:
		log.Print(err)
		card.last(p.name+" was not downloaded", err.Error()+". It will go on at the next login, or when you turn it off and on again.")
		os.Exit(1)
	}
}

func wanted(part string) bool {
	f, err := conf.Open(conf.Path("session"))
	return err == nil && f.Get(part, "false") == "true"
}

// card is a notification with a bar.
type card struct {
	name string
	bus  *dbus.Conn
	id   uint32
	seen int
	at   time.Time
}

func newCard(name string) *card {
	c := &card{name: name, seen: -1}
	c.bus, _ = dbus.ConnectSessionBus()
	return c
}

func (c *card) show(title, body string, hints map[string]dbus.Variant, timeout int32) {
	if c.bus == nil {
		return
	}
	c.bus.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications").Call("org.freedesktop.Notifications.Notify", 0,
		"Aura", c.id, "aura-settings", title, body, []string{}, hints, timeout).Store(&c.id)
}

// progress shows the bar for some seconds at the start and at every tenth, so that it is not in the way.
func (c *card) progress(doing string, percent int) {
	if percent/10 == c.seen && time.Since(c.at) > 8*time.Second {
		return
	}
	if percent/10 != c.seen {
		c.seen, c.at = percent/10, time.Now()
	}
	c.show("Getting ready: "+c.name, doing, map[string]dbus.Variant{"value": dbus.MakeVariant(int32(percent)), "urgency": dbus.MakeVariant(byte(1))}, 5000)
}

func (c *card) last(title, body string) { c.show(title, body, map[string]dbus.Variant{}, 10000) }

func (c *card) close() {
	if c.bus != nil && c.id != 0 {
		c.bus.Object("org.freedesktop.Notifications", "/org/freedesktop/Notifications").Call("org.freedesktop.Notifications.CloseNotification", 0, c.id)
	}
}
