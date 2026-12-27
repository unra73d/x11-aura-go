package files

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"time"

	"github.com/unra73d/x11-aura-go/internal/fileops"
)

// work is a copy or a move that runs in the background.
type work struct {
	title  string
	job    *fileops.Job
	cancel context.CancelFunc
	began  time.Time
	done   chan struct{} // closed when it has ended
}

// undo is the last thing that can be put back.
type undo struct {
	label string
	back  func() []error
}

// transfer copies or moves files into a folder.
func (w *window) transfer(paths []string, folder string, move bool) {
	if len(paths) == 0 || folder == trashPath {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	ask := func(c fileops.Conflict) (fileops.Answer, bool) {
		type reply struct {
			a   fileops.Answer
			all bool
		}
		got := make(chan reply, 1)
		w.posts <- func() {
			w.askConflict(c, func(a fileops.Answer, all bool) { got <- reply{a, all} })
		}
		select {
		case r := <-got:
			return r.a, r.all
		case <-ctx.Done():
			return fileops.Stop, false
		}
	}
	verb := "Copying"
	if move {
		verb = "Moving"
	}
	k := &work{title: verb, job: fileops.New(ctx, ask), cancel: cancel, began: time.Now(), done: make(chan struct{})}
	w.works = append(w.works, k)
	go func() {
		k.job.Run(paths, folder, move)
		cancel()
		close(k.done)
		w.posts <- func() { w.finished(k, folder, move) }
	}()
	w.pulse()
}

// stop ends what still runs and waits, but not for long, until it has cleaned up:
// a copy that is cut off would leave its half made file.
func (w *window) stop(limit time.Duration) {
	for _, k := range w.works {
		k.cancel()
	}
	end := time.After(limit)
	for _, k := range w.works {
		for running := true; running; {
			select {
			case <-k.done:
				running = false
			case <-w.posts: // nobody will act on it, but its sender must not wait for room
			case <-end:
				return
			}
		}
	}
}

func (w *window) finished(k *work, folder string, move bool) {
	for i, o := range w.works {
		if o == k {
			w.works = append(w.works[:i], w.works[i+1:]...)
			break
		}
	}
	if move && len(k.job.Moved) > 0 {
		moved := k.job.Moved
		w.undo = &undo{fmt.Sprintf("move of %s", things(len(moved))), func() []error { return fileops.PutBack(moved) }}
	}
	w.showErrors(k.job.Errors)
	if folder == w.dir {
		w.choose = nil
		for _, m := range k.job.Made {
			w.choose = append(w.choose, filepath.Base(m))
		}
	}
	w.reload()
}

func things(n int) string {
	if n == 1 {
		return "1 item"
	}
	return fmt.Sprintf("%d items", n)
}

func (w *window) showErrors(errs []error) {
	if len(errs) == 0 {
		return
	}
	text := ""
	for i, e := range errs {
		if i == 6 {
			text += fmt.Sprintf("\nand %d more", len(errs)-i)
			break
		}
		if i > 0 {
			text += "\n"
		}
		text += plainError(e)
	}
	w.ask(&dialog{title: "Not everything went well", text: text, buttons: []button{{"OK", false, nil}}})
}

func plainError(e error) string { return e.Error() }

func (w *window) runUndo() {
	u := w.undo
	if u == nil {
		w.note("There is nothing to undo")
		return
	}
	w.undo = nil
	go func() {
		errs := u.back()
		w.posts <- func() {
			w.showErrors(errs)
			if len(errs) == 0 {
				w.note("Undone: " + u.label)
			}
			w.reload()
		}
	}()
}

func (w *window) trash(paths []string) {
	if len(paths) == 0 {
		return
	}
	go func() {
		var gone []*fileops.Trashed
		var errs []error
		var none []string // on disks without a trash
		for _, p := range paths {
			t, err := fileops.Trash(p)
			switch {
			case errors.Is(err, fileops.ErrNoTrash):
				none = append(none, p)
			case err != nil:
				errs = append(errs, err)
			default:
				gone = append(gone, t)
			}
		}
		w.posts <- func() {
			if len(gone) > 0 {
				w.undo = &undo{things(len(gone)) + " put in the trash", func() (errs []error) {
					for _, t := range gone {
						if err := t.Restore(); err != nil {
							errs = append(errs, err)
						}
					}
					return errs
				}}
				w.note(things(len(gone)) + " put in the trash. Ctrl+Z brings them back")
			}
			w.showErrors(errs)
			if len(none) > 0 {
				w.askDelete(none, "This disk has no trash. ")
			}
			w.reload()
		}
	}()
}

func (w *window) askDelete(paths []string, why string) {
	name := things(len(paths))
	if len(paths) == 1 {
		name = "“" + filepath.Base(paths[0]) + "”"
	}
	w.ask(&dialog{title: "Delete for good?", text: why + name + " cannot be brought back.", buttons: []button{
		{"Cancel", false, nil}, {"Delete", true, func() {
			w.background("Deleting", func(ctx context.Context) []error { return fileops.Delete(ctx, paths) })
		}}}})
}

// background runs something slow, with a line that tells about it and can stop it.
func (w *window) background(title string, do func(context.Context) []error) {
	ctx, cancel := context.WithCancel(context.Background())
	k := &work{title: title, cancel: cancel, began: time.Now(), done: make(chan struct{})}
	w.works = append(w.works, k)
	go func() {
		errs := do(ctx)
		cancel()
		close(k.done)
		w.posts <- func() {
			for i, o := range w.works {
				if o == k {
					w.works = append(w.works[:i], w.works[i+1:]...)
					break
				}
			}
			w.showErrors(errs)
			w.reload()
		}
	}()
	w.pulse()
}

func (w *window) emptyTrash() {
	list := fileops.ListTrash()
	if len(list) == 0 {
		return
	}
	w.ask(&dialog{title: "Empty the trash?", text: things(len(list)) + " will be gone for good.", buttons: []button{
		{"Cancel", false, nil}, {"Empty", true, func() { w.deleteTrashed(list) }}}})
}

func (w *window) deleteTrashed(list []*fileops.Trashed) {
	w.background("Deleting", func(ctx context.Context) (errs []error) {
		for _, t := range list {
			if ctx.Err() != nil {
				break
			}
			if err := t.Delete(); err != nil {
				errs = append(errs, err)
			}
		}
		return errs
	})
}

func (w *window) restore(list []*entry) {
	var errs []error
	for _, e := range list {
		if e.trash != nil {
			if err := e.trash.Restore(); err != nil {
				errs = append(errs, err)
			}
		}
	}
	w.showErrors(errs)
	w.reload()
}

func (w *window) askConflict(c fileops.Conflict, reply func(fileops.Answer, bool)) {
	name := filepath.Base(c.To)
	d := &dialog{title: "“" + name + "” exists already", check: "Do this for all others too"}
	d.text = fmt.Sprintf("In %s\nThere: %s, %s\nNew: %s, %s", short(filepath.Dir(c.To)), sizeText(c.ToInfo.Size()), timeText(c.ToInfo.ModTime()),
		sizeText(c.FromInfo.Size()), timeText(c.FromInfo.ModTime()))
	if c.Merge {
		d.text = "In " + short(filepath.Dir(c.To)) + "\nMerging keeps the files of both folders, and asks again about those with the same name."
	}
	answer := func(a fileops.Answer) func() { return func() { reply(a, d.checked) } }
	d.buttons = []button{{"Stop", false, answer(fileops.Stop)}, {"Skip", false, answer(fileops.Skip)}, {"Keep both", false, answer(fileops.KeepBoth)}}
	if c.CanReplace {
		label := "Replace"
		if c.Merge {
			label = "Merge"
		}
		d.buttons = append(d.buttons, button{label, !c.Merge, answer(fileops.Replace)})
	}
	w.ask(d)
}

func (k *work) line() (text string, part float64) {
	if k.job == nil {
		return k.title + "…", -1
	}
	p := k.job.Progress()
	switch {
	case p.Counting:
		return fmt.Sprintf("%s: %s so far", k.title, things(int(p.Files))), -1
	case p.Current == "" && p.FilesDone > 0:
		return k.title + ": writing the last parts to the disk", -1
	case p.Bytes > 0:
		name := ""
		if p.Current != "" {
			name = " " + printable(filepath.Base(p.Current))
		}
		text = fmt.Sprintf("%s%s: %s of %s", k.title, name, sizeText(p.BytesDone), sizeText(p.Bytes))
		if t := time.Since(k.began).Seconds(); t > 2 && p.BytesDone > 0 {
			speed := float64(p.BytesDone) / t
			text += fmt.Sprintf(", %s/s, %s left", sizeText(int64(speed)), leftText(float64(p.Bytes-p.BytesDone)/speed))
		}
		return text, float64(p.BytesDone) / float64(p.Bytes)
	case p.Files > 0:
		return fmt.Sprintf("%s: %d of %d", k.title, p.FilesDone, p.Files), float64(p.FilesDone) / float64(p.Files)
	}
	return k.title + "…", -1
}

func leftText(s float64) string {
	switch {
	case s < 60:
		return fmt.Sprintf("%.0f s", s)
	case s < 3600:
		return fmt.Sprintf("%.0f min", s/60)
	}
	return fmt.Sprintf("%.1f h", s/3600)
}

func sizeText(n int64) string {
	if n < 1000 {
		return fmt.Sprintf("%d B", n)
	}
	v := float64(n)
	for _, u := range []string{"kB", "MB", "GB", "TB", "PB"} {
		v /= 1000
		if v < 9.95 {
			return fmt.Sprintf("%.1f %s", v, u)
		}
		if v < 999.5 {
			return fmt.Sprintf("%.0f %s", v, u)
		}
	}
	return "a lot"
}

func timeText(t time.Time) string {
	now := time.Now()
	day := func(t time.Time) string { return t.Format("2006-01-02") }
	switch {
	case t.IsZero():
		return ""
	case day(t) == day(now):
		return "Today " + t.Format("15:04")
	case day(t) == day(now.AddDate(0, 0, -1)):
		return "Yesterday " + t.Format("15:04")
	case t.Year() == now.Year():
		return t.Format("2 Jan 15:04")
	}
	return t.Format("2 Jan 2006")
}

func (w *window) trashOf(list []*entry) (l []*fileops.Trashed) {
	for _, e := range list {
		if e.trash != nil {
			l = append(l, e.trash)
		}
	}
	return l
}
