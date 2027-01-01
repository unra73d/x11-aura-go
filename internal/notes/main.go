// Package notes is a notepad with tabs. It keeps every text by itself, also those that were never saved to a file.
package notes

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/part"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

func Main() {
	flag.Usage = func() { fmt.Fprintln(os.Stderr, "usage: aura-notes [file]...") }
	flag.Parse()
	log.SetFlags(0)
	log.SetPrefix("aura-notes: ")
	if err := run(flag.Args()); err != nil {
		log.Fatal(err)
	}
}

func run(args []string) error {
	paths := []string{}
	for _, a := range args {
		if p := ui.Paths([]byte(a)); len(p) == 1 {
			a = p[0]
		}
		p, err := filepath.Abs(a)
		if err != nil {
			return err
		}
		paths = append(paths, p)
	}
	s := &store{dir: filepath.Join(conf.DataDir(), "aura", "notes")}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	calls, err := alone(s.dir, paths)
	if calls == nil {
		return err
	}
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, syscall.SIGHUP, syscall.SIGTERM, syscall.SIGINT)
	part.Frugal(2)

	theme := conf.Logged(conf.LoadTheme())
	if err := ui.Prepare(); err != nil {
		return err
	}
	x, err := ui.Open()
	if err != nil {
		return err
	}
	w := newWindow(x, theme, s)
	defer w.hush()
	defer func() {
		if w.chooser != nil {
			w.chooser.Process.Kill()
		}
	}()
	w.say(s.load(), true)
	w.openAll(paths)
	w.draw()
	w.x.Raise(w.win)
	events := x.Events()
	for !w.closed {
		select {
		case ev, ok := <-events:
			if !ok { // the session ends
				return s.keep()
			}
			w.handle(ev)
		case p := <-calls:
			w.openAll(p)
			x.Ask(w.win, "_NET_ACTIVE_WINDOW", 2, 0)
		case f := <-w.posts:
			f()
		case <-w.saver.C:
			w.keep()
		case sig := <-signals:
			if sig != syscall.SIGHUP {
				return s.keep()
			}
			w.setTheme(conf.Logged(conf.LoadTheme()))
		}
		if len(events) == 0 {
			w.draw()
		}
	}
	return nil
}

// alone makes this the only copy for the store. If there is one, it gets the files, and calls is nil.
func alone(dir string, paths []string) (calls chan []string, err error) {
	lock, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	socket := filepath.Join(dir, "socket")
	for end := time.Now().Add(3 * time.Second); syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil; time.Sleep(50 * time.Millisecond) {
		if c, err := net.Dial("unix", socket); err == nil {
			c.SetDeadline(time.Now().Add(3 * time.Second))
			var ok bool
			err = errors.Join(json.NewEncoder(c).Encode(paths), json.NewDecoder(c).Decode(&ok))
			c.Close()
			lock.Close()
			return nil, err
		}
		if time.Now().After(end) {
			lock.Close()
			return nil, errors.New("another copy is running and does not answer")
		}
	}
	// The lock stays as long as this process: the file must not be closed.
	os.Remove(socket)
	l, err := net.Listen("unix", socket)
	if err != nil {
		lock.Close()
		return nil, err
	}
	calls = make(chan []string)
	go func() {
		defer lock.Close()
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			c.SetDeadline(time.Now().Add(3 * time.Second))
			var p []string
			if json.NewDecoder(c).Decode(&p) == nil {
				calls <- p
				json.NewEncoder(c).Encode(true)
			}
			c.Close()
		}
	}()
	return calls, nil
}
