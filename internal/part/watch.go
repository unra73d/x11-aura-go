package part

import (
	"errors"
	"log"
	"slices"
	"time"
)

// Spec says how to run a part.
type Spec struct {
	Name  string
	Args  []string // when they change, it starts again
	Run   Run
	Ready func() bool // wait for this before a start; may be nil
}

const (
	firstWait = 500 * time.Millisecond
	longWait  = time.Minute
	steady    = 30 * time.Second // a part that ran this long is fine
	graceful  = 3 * time.Second
)

// Watcher keeps parts running. Its methods are for one goroutine.
type Watcher struct {
	list []*watched
	Hung func(name string) // a part that does not stop
}

type watched struct {
	Spec
	quit, done, reload chan struct{}
}

// Want starts and stops parts, so that just these run, and lets those that stay read their config again.
func (w *Watcher) Want(list ...Spec) {
	list = slices.Clone(list)
	var keep, stop []*watched
	for _, r := range w.list {
		i := slices.IndexFunc(list, func(s Spec) bool { return s.Name == r.Name && slices.Equal(s.Args, r.Args) })
		if i < 0 {
			stop = append(stop, r)
			continue
		}
		list = slices.Delete(list, i, i+1)
		keep = append(keep, r)
	}
	for _, r := range stop {
		close(r.quit)
	}
	for _, r := range stop {
		select {
		case <-r.done:
		case <-time.After(graceful):
			if w.Hung != nil {
				w.Hung(r.Name)
			}
		}
	}
	for _, r := range keep {
		select {
		case r.reload <- struct{}{}:
		default:
		}
	}
	for _, s := range list {
		r := &watched{Spec: s, quit: make(chan struct{}), done: make(chan struct{}), reload: make(chan struct{}, 1)}
		keep = append(keep, r)
		go r.loop()
	}
	w.list = keep
}

func (r *watched) pause(d time.Duration) bool {
	select {
	case <-r.quit:
		return false
	case <-time.After(d):
		return true
	}
}

func (r *watched) loop() {
	defer close(r.done)
	wait := firstWait
	for {
		for r.Ready != nil && !r.Ready() {
			if !r.pause(time.Second) {
				return
			}
		}
		p := New()
		p.Reload = r.reload
		began := time.Now()
		ended := make(chan error, 1)
		go func() { ended <- p.run(r.Run) }()
		var err error
		select {
		case err = <-ended:
		case <-r.quit:
			p.Fail(errStopped)
			if err = <-ended; err != nil && !errors.Is(err, errStopped) {
				log.Printf("%s: %v", r.Name, err)
			}
			return
		}
		if time.Since(began) > steady {
			wait = firstWait
		}
		log.Printf("%s has ended (%v), starting it again in %v", r.Name, err, wait)
		if !r.pause(wait) {
			return
		}
		wait = min(wait*2, longWait)
	}
}
