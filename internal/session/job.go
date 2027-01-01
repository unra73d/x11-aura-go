package session

import (
	"context"
	"log"
	"os"
	"os/exec"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/unra73d/x11-aura-go/internal/keeper"
)

// job is a program that the keeper runs for us, and starts again when it ends.
type job struct {
	name    string
	mode    string // keeper.Keep if empty
	args    []string
	maxWait time.Duration

	stopped bool // only the job queue changes it
}

type onceJob struct {
	args []string
	dir  string
}

type jobCommand struct {
	start *job
	stop  *job
	once  *onceJob
	note  string
}

// jobQueue is the one owner of the keeper start and stop calls. Commands are queued in order and run
// one by one without any lock; callers only append to the memory queue.
type jobQueue struct {
	keep    *keeper.Client
	mu      sync.Mutex // pending only
	pending []jobCommand
	wake    chan struct{}
	end     chan struct{}
	done    chan struct{}
}

func newJobQueue(k *keeper.Client) *jobQueue {
	return &jobQueue{keep: k, wake: make(chan struct{}, 1), end: make(chan struct{}), done: make(chan struct{})}
}

func (q *jobQueue) put(cmd jobCommand) {
	q.mu.Lock()
	select {
	case <-q.end:
		q.mu.Unlock()
		return
	default:
	}
	q.pending = append(q.pending, cmd)
	q.mu.Unlock()
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *jobQueue) loop() {
	defer close(q.done)
	for {
		select {
		case <-q.end:
			return
		case <-q.wake:
		}
		for {
			select {
			case <-q.end:
				return
			default:
			}
			q.mu.Lock()
			if len(q.pending) == 0 {
				q.mu.Unlock()
				break
			}
			cmd := q.pending[0]
			q.pending = q.pending[1:]
			q.mu.Unlock()
			q.run(cmd)
			select {
			case <-q.end:
				return
			default:
			}
		}
	}
}

func (q *jobQueue) run(cmd jobCommand) {
	switch {
	case cmd.stop != nil:
		j := cmd.stop
		j.stopped = true
		if err := q.keep.Stop(j.name); err != nil {
			log.Printf("%s: %v", j.name, err)
		}
	case cmd.start != nil:
		j := cmd.start
		if j.stopped {
			return
		}
		mode := j.mode
		if mode == "" {
			mode = keeper.Keep
		}
		if err := q.keep.Run(mode, j.name, "", j.maxWait, j.args...); err != nil {
			log.Printf("%s: %v", j.name, err)
		}
	case cmd.once != nil:
		o := cmd.once
		if err := q.keep.Run(keeper.Once, o.args[0], o.dir, 0, o.args...); err != nil {
			log.Printf("autostart %s: %v", o.args[0], err)
		}
	case cmd.note != "":
		if err := q.keep.Note(cmd.note); err != nil {
			log.Print("keeper: ", err)
		}
	}
}

func (q *jobQueue) stop() {
	close(q.end)
	<-q.done
}

func (q *jobQueue) once(args []string, dir string) { q.put(jobCommand{once: &onceJob{args, dir}}) }
func (q *jobQueue) note(s string)                  { q.put(jobCommand{note: s}) }

func (j *job) same(o *job) bool { return j.name == o.name && slices.Equal(j.args, o.args) }

func (j *job) start(q *jobQueue) { q.put(jobCommand{start: j}) }
func (j *job) stop(q *jobQueue)  { q.put(jobCommand{stop: j}) }

// change stops the jobs that are not wanted any more, starts the new ones, and returns what runs then.
func change(q *jobQueue, have, want []*job, stays func(*job) bool) (list []*job) {
	want = slices.Clone(want)
	for _, j := range have {
		i := slices.IndexFunc(want, j.same)
		if i >= 0 {
			want = slices.Delete(want, i, i+1)
		}
		if i >= 0 || stays(j) {
			list = append(list, j)
		} else {
			j.stop(q)
		}
	}
	for _, j := range want {
		j.start(q)
	}
	return append(list, want...)
}

// command runs args in a process group of its own.
func command(args []string) *exec.Cmd { return commandContext(context.Background(), args) }

func commandContext(ctx context.Context, args []string) *exec.Cmd {
	cmd := quietCommandContext(ctx, args...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return cmd
}

// quietCommandContext runs args with no output and stops the whole process group when ctx ends.
func quietCommandContext(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	groupProcess(cmd)
	return cmd
}

func groupProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = time.Second
}
