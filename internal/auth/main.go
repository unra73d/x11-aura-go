// Aura-auth asks for the password when a program wants to do something as an administrator.
package auth

import (
	"flag"
	"log"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"syscall"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

func Main() {
	forPID := flag.Int("process", 0, "ask only for this process and not for the whole session, to test")
	flag.Parse()
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP) // early, as the default is to end
	log.SetFlags(0)
	log.SetPrefix("aura-auth: ")
	runtime.GOMAXPROCS(1)
	debug.SetGCPercent(25)

	theme, err := conf.LoadTheme()
	if err != nil {
		log.Fatal(err)
	}
	x, err := ui.Open()
	if err != nil {
		log.Fatal(err)
	}
	d := newDialog(x, theme)
	a, err := register(d.posts, *forPID)
	if err != nil {
		log.Fatal(err)
	}
	events := x.Events()
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				log.Fatal("lost the X connection")
			}
			d.handle(ev)
		case do := <-d.posts:
			do(d)
		case <-a.conn.Context().Done():
			log.Fatal("lost the D-Bus connection")
		case <-hup:
			if theme, err := conf.LoadTheme(); err == nil {
				d.setTheme(theme)
			}
		}
	}
}
