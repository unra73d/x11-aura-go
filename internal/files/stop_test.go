package files

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A job that waits for an answer, or for room to ask, must end and clean up without the window.
func TestStop(t *testing.T) {
	d := t.TempDir()
	os.Mkdir(filepath.Join(d, "t"), 0o700)
	for _, p := range []string{"x", "t/x"} {
		os.WriteFile(filepath.Join(d, p), []byte("1"), 0o600)
	}
	for _, full := range []bool{false, true} {
		w := &window{posts: make(chan func(), 1), beat: time.NewTimer(time.Hour)}
		if full {
			w.posts <- func() {}
		}
		w.transfer([]string{filepath.Join(d, "x")}, filepath.Join(d, "t"), false)
		k := w.works[0]
		time.Sleep(200 * time.Millisecond) // until it asks
		w.stop(10 * time.Second)
		select {
		case <-k.done:
		default:
			t.Error("the job still runs")
		}
	}
}

func TestStopDoesNotWaitForEver(t *testing.T) {
	w := &window{posts: make(chan func()), works: []*work{{cancel: func() {}, done: make(chan struct{})}}}
	began := time.Now()
	w.stop(100 * time.Millisecond)
	if time.Since(began) > 5*time.Second {
		t.Error("too long")
	}
}
