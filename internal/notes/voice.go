package notes

import (
	"bytes"
	"errors"
	"image"
	"os/exec"
	"strings"
	"syscall"

	"github.com/unra73d/x11-aura-go/internal/speech"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// voice is a running aura-frieren that reads a text aloud.
type voice struct {
	cmd     *exec.Cmd
	stopped bool
}

// readAloud reads the selection, or everything. While it reads, it stops.
func (w *window) readAloud() {
	if w.voice != nil {
		w.hush()
		return
	}
	s := w.tab().selected()
	if strings.TrimSpace(s) == "" {
		s = w.tab().String()
	}
	if strings.TrimSpace(s) == "" {
		return
	}
	v := &voice{cmd: exec.Command(w.reader)}
	var errs bytes.Buffer
	v.cmd.Stdin, v.cmd.Stderr = strings.NewReader(s), &errs
	v.cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // to stop the player too
	if err := v.cmd.Start(); err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			err = errors.New("the voice is not installed")
		}
		w.fail(err)
		return
	}
	w.voice = v
	w.say("", false)
	go func() {
		err := v.cmd.Wait()
		w.posts <- func() {
			if w.voice == v {
				w.voice = nil
			}
			w.dirty = true
			if err != nil && !v.stopped {
				lines := strings.Split(strings.TrimSpace(errs.String()), "\n")
				if s := strings.TrimPrefix(lines[len(lines)-1], "Error: "); s != "" {
					err = errors.New(s)
				}
				w.fail(err)
			}
		}
	}()
}

func (w *window) hush() {
	if v := w.voice; v != nil {
		v.stopped = true
		syscall.Kill(-v.cmd.Process.Pid, syscall.SIGTERM)
		w.voice, w.dirty = nil, true
	}
}

// findReader gives the program of the package or of the source tree.
func findReader() string { return speech.Program(speech.Frieren, "aura-frieren") }

const (
	iconPlay = `<path d="M8 5.5l10 6.5-10 6.5z"/>`
	iconStop = `<rect x="6.5" y="6.5" width="11" height="11" rx="1.5"/>`
)

// drawPlay is a triangle, or a square while it reads.
func (w *window) drawPlay(img *image.RGBA, r image.Rectangle) {
	path, st := iconPlay, ui.IconButtonStyle{}
	if w.voice != nil {
		path, st.Color = iconStop, w.Accent
	}
	w.IconButton(img, r, path, st, w.readAloud)
}
