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
	"github.com/unra73d/x11-aura-go/internal/notice"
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
	mine, err := claim(filepath.Join(filepath.Dir(dir), "."+part+".lock"))
	if err != nil {
		log.Fatal(err)
	}
	if !mine {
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

// held keeps the locked file for as long as the process lives: a file that nothing
// refers to is closed by the garbage collector, and that ends the lock.
var held *os.File

// claim takes the lock. It reports false if another process has it.
func claim(path string) (bool, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return false, err
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		f.Close()
		return false, nil
	}
	held = f
	return true, nil
}

func wanted(part string) bool {
	f, err := conf.Open(conf.Path("session"))
	return err == nil && f.Get(part, "false") == "true"
}

// card is a notification with a bar.
type card struct {
	name string
	id   uint32
	seen int
	at   time.Time
}

func newCard(name string) *card { return &card{name: name, seen: -1} }

func (c *card) show(title, body string, hints map[string]dbus.Variant, timeout time.Duration) {
	c.id, _ = notice.Show(notice.Note{ID: c.id, Icon: "aura-settings", Title: title, Body: body, Hints: hints, Timeout: timeout})
}

// progress shows the bar for some seconds at the start and at every tenth, so that it is not in the way.
func (c *card) progress(doing string, percent int) {
	if percent/10 == c.seen && time.Since(c.at) > 8*time.Second {
		return
	}
	if percent/10 != c.seen {
		c.seen, c.at = percent/10, time.Now()
	}
	c.show("Getting ready: "+c.name, doing, map[string]dbus.Variant{"value": dbus.MakeVariant(int32(percent)), "urgency": dbus.MakeVariant(byte(1))}, 5*time.Second)
}

func (c *card) last(title, body string) { c.show(title, body, nil, 10*time.Second) }

func (c *card) close() {
	if bus, err := dbus.SessionBus(); err == nil && c.id != 0 {
		notice.Close(bus, c.id)
	}
}
