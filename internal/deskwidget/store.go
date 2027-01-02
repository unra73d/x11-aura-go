package deskwidget

import (
	"log"
	"sync"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/desk"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"github.com/unra73d/x11-aura-go/internal/widget"
)

type jobKind int

const (
	jobSet jobKind = iota
	jobRemove
	jobReload
)

// storeJob is one value job of the store worker: a placement write, a removal or a full reload.
type storeJob struct {
	kind  jobKind
	place desk.Placement
	id    string
}

// storeResult is one answer of the worker that the main loop applies.
type storeResult struct {
	reload bool // a full reload, carrying the theme, paint and placements
	theme  conf.Theme
	paint  *ui.Paint
	places []desk.Placement
}

// store is the in-memory FIFO of file work. Its mutex guards only the slice, never disk work.
type store struct {
	mu   sync.Mutex
	jobs []storeJob
	wake chan struct{}
	stop chan struct{} // closed by the main loop when it stops sending jobs
	done chan struct{} // closed by the worker after the queue is drained
}

func newStore() *store {
	return &store{wake: make(chan struct{}, 1), stop: make(chan struct{}), done: make(chan struct{})}
}

func (s *store) push(j storeJob) {
	s.mu.Lock()
	s.jobs = append(s.jobs, j)
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// next waits for the next job, or returns false when the main loop has stopped and the
// queue is empty.
func (s *store) next() (storeJob, bool) {
	for {
		s.mu.Lock()
		if len(s.jobs) > 0 {
			j := s.jobs[0]
			s.jobs[0] = storeJob{}
			s.jobs = s.jobs[1:]
			s.mu.Unlock()
			return j, true
		}
		s.mu.Unlock()
		select {
		case <-s.wake:
		case <-s.stop:
			s.mu.Lock()
			if len(s.jobs) > 0 {
				j := s.jobs[0]
				s.jobs[0] = storeJob{}
				s.jobs = s.jobs[1:]
				s.mu.Unlock()
				return j, true
			}
			s.mu.Unlock()
			return storeJob{}, false
		}
	}
}

// run does one job. A successful write needs no reply; a failed write is logged and the file is
// read again so the main loop can show what it actually holds.
func (s *store) run(j storeJob) (res *storeResult) {
	switch j.kind {
	case jobSet:
		if err := desk.Set(j.place); err != nil {
			log.Print("desktop widgets: ", err)
			return readAgain()
		}
	case jobRemove:
		if err := desk.Remove(j.id); err != nil {
			log.Print("desktop widgets: ", err)
			return readAgain()
		}
	case jobReload:
		theme := conf.Logged(conf.LoadTheme())
		widget.Shared().Reload()
		places, err := desk.Read()
		if err != nil {
			log.Print("desktop widgets: ", err)
			return nil
		}
		return &storeResult{reload: true, theme: theme, paint: ui.NewPaint(theme), places: places}
	}
	return nil
}

// readAgain reads the placement file after a failed write.
func readAgain() *storeResult {
	places, err := desk.Read()
	if err != nil {
		log.Print("desktop widgets: ", err)
		return nil
	}
	return &storeResult{places: places}
}

// serveStore runs the file jobs of the part in order and returns their results to the main loop.
// On stop it finishes the jobs already queued before closing done.
func (v *view) serveStore() {
	defer close(v.store.done)
	for {
		j, ok := v.store.next()
		if !ok {
			return
		}
		if res := v.store.run(j); res != nil {
			v.postStore(func() { v.storeDone(*res) })
		}
	}
}

// postStore sends a result to the main loop, or gives up when the part is stopping.
func (v *view) postStore(f func()) {
	select {
	case v.posts <- f:
	case <-v.p.Done():
	case <-v.store.stop:
	}
}

// stopStore tells the worker to finish the queued jobs and waits for it.
func (v *view) stopStore() {
	close(v.store.stop)
	<-v.store.done
}

func (v *view) queueReload() {
	v.store.push(storeJob{kind: jobReload})
}

func (v *view) storeDone(res storeResult) {
	if res.reload {
		v.applyTheme(res.theme, res.paint)
		v.composited = v.x.Composited()
		v.readMonitors(true)
		v.places = res.places
		v.apply(true)
		return
	}
	v.places = res.places
	v.apply(false)
}

func (v *view) applyTheme(theme conf.Theme, paint *ui.Paint) {
	v.theme = widget.ThemeOf(theme)
	v.font = theme.Font
	v.paint = paint
	widget.Shared().SetFont(theme.Font)
}
