package session

import (
	"errors"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"slices"
	"syscall"
	"time"
)

// job is a program that is started again when it ends.
type job struct {
	name    string
	args    []string
	ready   func() bool // wait for this before a start; may be nil
	maxWait time.Duration
	exited  func(error) bool // reports that the job should not start again; may be nil

	quit chan struct{}
	done chan struct{}
}

const (
	firstWait = 500 * time.Millisecond
	steady    = 30 * time.Second // a job that ran this long is fine
	graceful  = 3 * time.Second
)

func (j *job) same(o *job) bool { return j.name == o.name && slices.Equal(j.args, o.args) }

func (j *job) start() {
	j.quit, j.done = make(chan struct{}), make(chan struct{})
	go j.loop()
}

func (j *job) stop() {
	close(j.quit)
	<-j.done
}

// pause waits, and reports false if the job was stopped.
func (j *job) pause(d time.Duration) bool {
	select {
	case <-j.quit:
		return false
	case <-time.After(d):
		return true
	}
}

func (j *job) loop() {
	defer close(j.done)
	wait := firstWait
	for {
		for j.ready != nil && !j.ready() {
			if !j.pause(time.Second) {
				return
			}
		}
		began := time.Now()
		cmd := command(j.args)
		err := cmd.Start()
		if err == nil {
			ended := make(chan error, 1)
			go func() { ended <- cmd.Wait() }()
			select {
			case err = <-ended:
			case <-j.quit:
				end(cmd, ended)
				return
			}
		}
		select {
		case <-j.quit:
			return
		default:
		}
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
			log.Printf("%s is not installed: %v", j.name, err)
			<-j.quit
			return
		}
		if j.exited != nil && j.exited(err) {
			return
		}
		if time.Since(began) > steady {
			wait = firstWait
		}
		log.Printf("%s has ended (%v), starting it again in %v", j.name, err, wait)
		if !j.pause(wait) {
			return
		}
		wait = min(wait*2, j.maxWait)
	}
}

// command runs args in a process group of its own, so that stopping it reaches its children too.
func command(args []string) *exec.Cmd {
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}

// end asks the process group to stop, and insists after a while.
func end(cmd *exec.Cmd, ended <-chan error) {
	syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
	select {
	case <-ended:
	case <-time.After(graceful):
		syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-ended
	}
}
