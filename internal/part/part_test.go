package part

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestRun(t *testing.T) {
	boom := func() { panic("boom") }
	for name, f := range map[string]Run{
		"in the main loop": func(*Part) error { boom(); return nil },
		"in a goroutine":   func(p *Part) error { p.Go(boom); <-p.Done(); return p.Err() },
		"in a callback":    func(p *Part) error { p.After(time.Millisecond, boom); <-p.Done(); return p.Err() },
		"in a library's goroutine": func(p *Part) error {
			go func() { defer p.Catch(); boom() }()
			<-p.Done()
			return p.Err()
		},
	} {
		p := New()
		var order []int
		err := p.run(func(p *Part) error {
			p.Defer(func() { order = append(order, 1) })
			p.Defer(boom)
			p.Defer(func() { order = append(order, 2) })
			return f(p)
		})
		if err == nil || !strings.Contains(err.Error(), "boom") {
			t.Error(name, err)
		}
		if len(order) != 2 || order[0] != 2 {
			t.Error(name, "cleaned up", order)
		}
		late := false
		p.Defer(func() { late = true })
		if !late {
			t.Error(name, "a late Defer has not run")
		}
		Post(p, make(chan int), 1) // does not wait for ever
	}
}

func TestWatcher(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var starts, stops, reloads, other atomic.Int32
		sound := func(starts *atomic.Int32) Run {
			return func(p *Part) error {
				starts.Add(1)
				p.Defer(func() { stops.Add(1) })
				for {
					select {
					case <-p.Done():
						return p.Err()
					case <-p.Reload:
						reloads.Add(1)
					}
				}
			}
		}
		var falls atomic.Int32
		weak := Spec{Name: "weak", Run: func(p *Part) error { falls.Add(1); panic("again") }}
		a, b := Spec{Name: "a", Run: sound(&starts)}, Spec{Name: "b", Args: []string{"1"}, Run: sound(&other)}
		w := &Watcher{Hung: func(n string) { t.Error(n, "hangs") }}
		w.Want(a, b, weak)
		time.Sleep(4 * time.Second) // it falls at 0, 0.5, 1.5 and 3.5 s
		if starts.Load() != 1 || falls.Load() != 4 {
			t.Errorf("a started %d times, weak %d", starts.Load(), falls.Load())
		}
		b.Args = []string{"2"}
		w.Want(a, b)
		time.Sleep(time.Second)
		if starts.Load() != 1 || other.Load() != 2 || stops.Load() != 1 || reloads.Load() != 1 {
			t.Error(starts.Load(), other.Load(), stops.Load(), reloads.Load())
		}
		w.Want()
		time.Sleep(time.Minute)
		if stops.Load() != 3 || falls.Load() != 4 {
			t.Error("not all have stopped: ", stops.Load(), falls.Load())
		}
	})
}

func TestWaitsUntilReady(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var ready, ran atomic.Bool
		w := &Watcher{}
		w.Want(Spec{Name: "a", Ready: ready.Load, Run: func(p *Part) error { ran.Store(true); <-p.Done(); return errors.New("x") }})
		time.Sleep(3 * time.Second)
		if ran.Load() {
			t.Error("too early")
		}
		ready.Store(true)
		time.Sleep(2 * time.Second)
		if !ran.Load() {
			t.Error("never")
		}
		w.Want()
	})
}
