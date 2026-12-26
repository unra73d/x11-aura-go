// Package auth asks for the password when a program wants to do something as an administrator. The agent, which
// polkit calls, is a part of the desktop. The dialog is a process of its own that is there only while it asks,
// so the password is never in the memory of the desktop.
package auth

import (
	"encoding/json"
	"flag"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/part"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

func Main() {
	asks := flag.Bool("ask", false, "show one question, which comes from the standard input; the agent uses this")
	forPID := flag.Int("process", 0, "be the agent only for this process and not for the whole session, to test")
	flag.Parse()
	log.SetFlags(0)
	log.SetPrefix("aura-auth: ")
	if !*asks {
		part.Main(func(p *part.Part) error { return serve(p, *forPID) })
		return
	}
	signal.Ignore(syscall.SIGHUP)
	part.Frugal(1)
	if err := ask(); err == errCancelled {
		os.Exit(1)
	} else if err != nil {
		log.Fatal(err)
	}
}

// ask shows the dialog for one request, and returns nil when polkit has accepted the answer.
func ask() error {
	var r request
	in := json.NewDecoder(os.Stdin)
	if err := in.Decode(&r); err != nil {
		return err
	}
	if len(r.Users) == 0 {
		return errCancelled
	}
	go func() { // the input stays open as long as the agent waits
		io.Copy(io.Discard, os.Stdin)
		os.Exit(1)
	}()
	theme, err := conf.LoadTheme()
	if err != nil {
		theme = conf.DefaultTheme()
	}
	x, err := ui.Open()
	if err != nil {
		return err
	}
	d := newDialog(x, theme, &r)
	events := x.Events()
	d.show()
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				return errCancelled
			}
			d.handle(ev)
		case do := <-d.posts:
			do(d)
		case err := <-d.done:
			return err
		}
	}
}
