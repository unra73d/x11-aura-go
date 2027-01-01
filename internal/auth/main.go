// Package auth asks for the password when a program wants to do something as an administrator. The agent, which
// polkit calls, is a part of the desktop. The dialog is a process of its own that is there only while it asks,
// so the password is never in the memory of the desktop.
package auth

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/part"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

func Main() {
	asks := flag.Bool("ask", false, "show one question, which comes from the standard input; the agent uses this")
	forPID := flag.Int("process", 0, "be the agent only for this process and not for the whole session, to test")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "sudo aura-auth finger        take a finger as well as the password\nsudo aura-auth finger undo   take that back\n\nThe desktop does the rest. Options for tests:")
		flag.PrintDefaults()
	}
	flag.Parse()
	log.SetFlags(0)
	log.SetPrefix("aura-auth: ")
	signal.Ignore(syscall.SIGHUP) // the modes that read it again install their own handler
	if a := flag.Args(); len(a) > 0 {
		if a[0] != "finger" || len(a) > 2 || len(a) == 2 && a[1] != "undo" {
			flag.Usage()
			os.Exit(2)
		}
		if err := setFinger(len(a) == 2); err != nil {
			log.Fatal(err)
		}
		return
	}
	if !*asks {
		part.Main(func(p *part.Part) error { return serve(p, *forPID) })
		return
	}
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP) // early, as the default is to end
	part.Frugal(1)
	if err := ask(hup); err == errCancelled {
		os.Exit(1)
	} else if err != nil {
		log.Fatal(err)
	}
}

// ask shows the dialog for one request, and returns nil when polkit has accepted the answer.
func ask(hup <-chan os.Signal) error {
	if err := ui.Prepare(); err != nil {
		return err
	}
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
	theme := conf.Logged(conf.LoadTheme())
	x, err := ui.Open()
	if err != nil {
		return err
	}
	d := newDialog(x, theme, &r)
	events := x.Events()
	d.show()
	var beat <-chan time.Time
	var timer *time.Timer
	if d.light != nil {
		timer = time.NewTimer(d.next)
		defer timer.Stop()
		beat = timer.C
	}
	for {
		select {
		case <-beat:
			next, moves := d.shine()
			if moves {
				timer.Reset(next)
			}
		case ev, ok := <-events:
			if !ok {
				return errCancelled
			}
			d.handle(ev)
		case do := <-d.posts:
			do(d)
		case <-hup:
			d.setTheme(conf.Logged(conf.LoadTheme()))
			d.draw()
		case err := <-d.done:
			return err
		}
	}
}
