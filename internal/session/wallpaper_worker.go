package session

import (
	"context"
	"log"
)

// wallpaperWorker draws the wallpaper one process at a time. A signal while it draws schedules one more
// drawing with the latest config; more signals are folded into that one.
type wallpaperWorker struct {
	ctx  context.Context
	wake chan struct{}
	done chan struct{}
}

func newWallpaperWorker(ctx context.Context) *wallpaperWorker {
	return &wallpaperWorker{ctx: ctx, wake: make(chan struct{}, 1), done: make(chan struct{})}
}

func (w *wallpaperWorker) loop() {
	defer close(w.done)
	for {
		select {
		case <-w.ctx.Done():
			return
		case <-w.wake:
			if err := commandContext(w.ctx, []string{program("aura"), "session", "wallpaper"}).Run(); err != nil && w.ctx.Err() == nil {
				log.Print("wallpaper: ", err)
			}
		}
	}
}

// signal asks for a drawing. It does not wait for it.
func (w *wallpaperWorker) signal() {
	select {
	case w.wake <- struct{}{}:
	default:
	}
}

func (w *wallpaperWorker) stop() { <-w.done }
