// Package part runs the parts of the desktop: many of them in one process, or one alone.
//
// A part that panics or fails is cleaned up and started again, and the others do not notice. What Go
// cannot recover from, such as a fatal error, ends the process: then the session starts it again.
package part

import (
	"errors"
	"fmt"
	"log"
	"os"
	"os/signal"
	"runtime"
	"runtime/debug"
	"sync"
	"syscall"
	"time"

	"github.com/jezek/xgb"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// Run is the main loop of a part. It returns p.Err() soon after p.Done() is closed.
type Run func(p *Part) error

var errStopped = errors.New("stopped")

// Part is one run of a part.
type Part struct {
	Reload chan struct{} // the config has changed

	done  chan struct{}
	mu    sync.Mutex
	err   error
	clean []func()
	over  bool // the cleaning has begun
}

// New is for tests: Main and Watcher make their own.
func New() *Part { return &Part{Reload: make(chan struct{}, 1), done: make(chan struct{})} }

// Done is closed when the part has to end.
func (p *Part) Done() <-chan struct{} { return p.done }

// Err is why it has to end.
func (p *Part) Err() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err
}

// Fail ends the part.
func (p *Part) Fail(err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err == nil {
		p.err = err
		close(p.done)
	}
}

// Catch turns a panic into the end of the part. It has to be deferred in every goroutine that a library starts.
func (p *Part) Catch() {
	if r := recover(); r != nil {
		p.Fail(crash(r))
	}
}

func crash(r any) error { return fmt.Errorf("panic: %v\n%s", r, debug.Stack()) }

// Go runs f beside the main loop.
func (p *Part) Go(f func()) {
	go func() {
		defer p.Catch()
		f()
	}()
}

// After runs f later, unless the part has ended.
func (p *Part) After(d time.Duration, f func()) {
	p.Go(func() {
		select {
		case <-time.After(d):
			f()
		case <-p.done:
		}
	})
}

// Defer runs f when the part ends, the last one first, or now if that has happened.
func (p *Part) Defer(f func()) {
	p.mu.Lock()
	over := p.over
	if !over {
		p.clean = append(p.clean, f)
	}
	p.mu.Unlock()
	if over {
		f()
	}
}

// Post sends v to the main loop, unless the part has ended.
func Post[T any](p *Part, ch chan<- T, v T) {
	select {
	case ch <- v:
	case <-p.done:
	}
}

// Open connects to the X server. The server removes the windows and the hotkeys when the part ends.
func (p *Part) Open() (*ui.X, error) {
	x, err := ui.Open()
	if err == nil {
		p.Defer(x.Close)
	}
	return x, err
}

// Events are those of a connection from Open.
func (p *Part) Events(x *ui.X) <-chan xgb.Event {
	events := x.Events()
	p.Defer(func() {
		go func() { // or its reader would wait for ever
			for range events {
			}
		}()
	})
	return events
}

// run runs f once, and cleans up.
func (p *Part) run(f Run) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = crash(r)
		}
		p.Fail(errStopped) // for its goroutines
		p.mu.Lock()
		clean := p.clean
		p.clean, p.over = nil, true
		p.mu.Unlock()
		for i := len(clean) - 1; i >= 0; i-- {
			tidy(clean[i])
		}
	}()
	return f(p)
}

func tidy(f func()) {
	defer func() {
		if r := recover(); r != nil {
			log.Print("cleaning up: ", crash(r))
		}
	}()
	f()
}

// Main runs a part alone in its process.
func Main(f Run) {
	Frugal(1)
	p := New()
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	go func() {
		for range hup {
			p.reload()
		}
	}()
	if err := p.run(f); err != nil {
		log.Fatal(err)
	}
}

func (p *Part) reload() {
	select {
	case p.Reload <- struct{}{}:
	default:
	}
}

// Frugal is for programs that sleep nearly all the time: it trades a little CPU for memory.
func Frugal(cpus int) {
	runtime.GOMAXPROCS(cpus)
	debug.SetGCPercent(25)
}
