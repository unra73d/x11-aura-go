package session

import (
	"context"
	"log"
	"strings"
	"sync"

	kb "github.com/unra73d/x11-aura-go/internal/keyboard"
)

// applyWorker runs the external settings commands one at a time: setxkbmap, and the reconfigure of
// Openbox when the window manager is ours. Reloads that arrive together fold into the latest state.
type applyWorker struct {
	ctx     context.Context
	mu      sync.Mutex // pending only; no command runs under it
	pending []*applyRequest
	wake    chan struct{}
	done    chan struct{}
}

type applyRequest struct {
	keyboard kb.Settings
	openbox  bool
	frames   string
	done     chan struct{}
}

func newApplyWorker(ctx context.Context) *applyWorker {
	return &applyWorker{ctx: ctx, wake: make(chan struct{}, 1), done: make(chan struct{})}
}

// submit queues the state to apply and returns it to wait for.
func (w *applyWorker) submit(settings kb.Settings, openbox bool, frames string) *applyRequest {
	req := &applyRequest{keyboard: settings, openbox: openbox, frames: frames, done: make(chan struct{})}
	w.mu.Lock()
	w.pending = append(w.pending, req)
	w.mu.Unlock()
	select {
	case w.wake <- struct{}{}:
	default:
	}
	return req
}

// wait waits until the worker has applied this state or a newer one.
func (w *applyWorker) wait(req *applyRequest) {
	if req == nil {
		return
	}
	select {
	case <-req.done:
	case <-w.ctx.Done():
	}
}

func (w *applyWorker) loop() {
	defer close(w.done)
	for {
		select {
		case <-w.ctx.Done():
			return
		case <-w.wake:
		}
		for {
			w.mu.Lock()
			if len(w.pending) == 0 {
				w.mu.Unlock()
				break
			}
			batch := w.pending
			w.pending = nil
			w.mu.Unlock()
			if w.ctx.Err() != nil {
				for _, req := range batch {
					close(req.done)
				}
				return
			}
			last := batch[len(batch)-1]
			w.setKeyboard(last.keyboard)
			if last.openbox {
				w.reconfigureOpenbox(last.frames)
			}
			for _, req := range batch {
				close(req.done)
			}
		}
	}
}

func (w *applyWorker) setKeyboard(s kb.Settings) {
	if len(s.Main()) == 0 {
		return
	}
	args := []string{"setxkbmap", "-layout", strings.Join(s.Layouts(), ","), "-option", ""}
	if options := s.Options(); len(options) > 0 {
		args = append(args, "-option", strings.Join(options, ","))
	}
	out, err := quietCommandContext(w.ctx, args...).CombinedOutput()
	if err != nil && w.ctx.Err() == nil {
		log.Printf("keyboard: %v: %s", err, strings.TrimSpace(string(out)))
	}
}

func (w *applyWorker) reconfigureOpenbox(frames string) {
	if _, err := openboxConfig(frames); err != nil {
		log.Print("openbox: ", err)
		return
	}
	if err := quietCommandContext(w.ctx, "openbox", "--reconfigure").Run(); err != nil && w.ctx.Err() == nil {
		log.Print("openbox: ", err)
	}
}

func (w *applyWorker) stop() { <-w.done }
