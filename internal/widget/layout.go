package widget

import (
	"sync"

	"github.com/unra73d/x11-aura-go/internal/keyboard"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// layoutService keeps its own connection to the X server, because the goroutines of the widgets
// must not use the connection of a bar.
type layoutService struct {
	mu        sync.Mutex
	x         *ui.X
	xkb       *ui.Xkb
	err       error
	callbacks map[uint64]func(int)
	next      uint64
	last      int
	started   bool
}

func newLayoutService() *layoutService {
	l := &layoutService{callbacks: map[uint64]func(int){}}
	x, err := ui.Open()
	if err != nil {
		l.err = err
		return l
	}
	l.x = x
	if xkb, err := ui.NewXkb(x.Conn); err == nil {
		l.xkb = xkb
	}
	l.last = l.layoutNow() - 1
	l.started = true
	events := x.Events()
	go func() {
		for ev := range events {
			e, ok := ev.(ui.XkbEvent)
			if !ok || e.Kind != ui.XkbStateNotify {
				continue
			}
			now := l.layoutNow() - 1
			l.mu.Lock()
			if now == l.last {
				l.mu.Unlock()
				continue
			}
			l.last = now
			list := make([]func(int), 0, len(l.callbacks))
			for _, f := range l.callbacks {
				list = append(list, f)
			}
			l.mu.Unlock()
			for _, f := range list {
				f(now + 1)
			}
		}
	}()
	return l
}

func (l *layoutService) layoutNow() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.xkb != nil {
		return l.xkb.Group() + 1
	}
	return 1
}

func (l *layoutService) layouts() []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.x == nil {
		return nil
	}
	raw := l.x.Layouts()
	if len(raw) == 0 {
		return nil
	}
	out := make([]string, len(raw))
	for i := range raw {
		out[i] = keyboard.ShortAt(raw, i)
	}
	return out
}

func (l *layoutService) layout() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.xkb != nil {
		return l.xkb.Group() + 1
	}
	return 1
}

func (l *layoutService) setLayout(n int) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.x == nil {
		return l.err
	}
	count := len(l.x.Layouts())
	if n < 1 || n > count || l.xkb == nil {
		return nil
	}
	l.xkb.Lock(n - 1)
	l.last = n - 1
	return nil
}

func (l *layoutService) onLayout(f func(int)) func() {
	l.mu.Lock()
	l.next++
	id := l.next
	l.callbacks[id] = f
	l.mu.Unlock()
	return func() {
		l.mu.Lock()
		delete(l.callbacks, id)
		l.mu.Unlock()
	}
}
