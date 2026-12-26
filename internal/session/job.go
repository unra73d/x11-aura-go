package session

import (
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
	ready   func() bool // wait for this before the first start; may be nil
	maxWait time.Duration

	mu      sync.Mutex
	stopped bool
}

// runner is the keeper, or a stand-in for tests.
type runner interface {
	Run(mode, name, dir string, longest time.Duration, args ...string) error
	Stop(name string) error
}

func (j *job) same(o *job) bool { return j.name == o.name && slices.Equal(j.args, o.args) }

func (j *job) start(r runner) {
	mode := j.mode
	if mode == "" {
		mode = keeper.Keep
	}
	run := func() {
		j.mu.Lock()
		defer j.mu.Unlock()
		if j.stopped {
			return
		}
		if err := r.Run(mode, j.name, "", j.maxWait, j.args...); err != nil {
			log.Printf("%s: %v", j.name, err)
		}
	}
	if j.ready == nil || j.ready() {
		run()
		return
	}
	go func() {
		for !j.ready() {
			time.Sleep(time.Second)
			j.mu.Lock()
			stopped := j.stopped
			j.mu.Unlock()
			if stopped {
				return
			}
		}
		run()
	}()
}

func (j *job) stop(r runner) {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.stopped = true
	if err := r.Stop(j.name); err != nil {
		log.Printf("%s: %v", j.name, err)
	}
}

// change stops the jobs that are not wanted any more, starts the new ones, and returns what runs then.
func change(r runner, have, want []*job, stays func(*job) bool) (list []*job) {
	want = slices.Clone(want)
	for _, j := range have {
		i := slices.IndexFunc(want, j.same)
		if i >= 0 {
			want = slices.Delete(want, i, i+1)
		}
		if i >= 0 || stays(j) {
			list = append(list, j)
		} else {
			j.stop(r)
		}
	}
	for _, j := range want {
		j.start(r)
	}
	return append(list, want...)
}

// command runs args in a process group of its own.
func command(args []string) *exec.Cmd {
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}
