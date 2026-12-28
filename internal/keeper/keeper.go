// Package keeper starts programs and starts them again when they fall. It is the process that the
// login screen takes for the session: when it ends, all windows close. So it does nothing else, and
// imports little, to be small in memory. What should run is decided by "aura desktop", its first
// program, which tells it over a socket and may fall and come back.
package keeper

import (
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Ways to run a job.
const (
	Keep = "keep" // start it again whenever it ends
	Ask  = "ask"  // the same, but tell when it has ended well
	Once = "once" // never start it again
)

// Lost is the exit code of "aura desktop" for: there is nothing to come back to.
const Lost = 3

// SocketEnv holds the number of the open socket for "aura desktop".
const SocketEnv = "AURA_KEEPER"

const (
	firstWait = 500 * time.Millisecond
	longWait  = time.Minute
	steady    = 30 * time.Second // a job that ran this long is fine
	graceful  = 3 * time.Second
	maxFalls  = 5
	maxSize   = 16 << 10 // of a message
)

// LastJob ends after all others.
const LastJob = "window manager"

type job struct {
	name, mode, dir string
	args            []string
	longest         time.Duration // between two starts

	pid      int // 0 while it does not run
	began    time.Time
	wait     time.Duration
	at       time.Time // of the next start, or of the kill
	falls    int       // in a row
	stopping bool
}

type keeper struct {
	jobs  []*job // the first one is the desktop
	notes []string
	env   []string
	sock  int
	msgs  chan message
	exits chan exit
	born  chan struct{}
	over  bool
	fail  string
	log   func(string)
}

type message struct {
	sock   int
	fields []string // nil: the other side is gone
}

type exit struct {
	pid    int
	status syscall.WaitStatus
}

// Run keeps the desktop running until it says finish, or a signal comes. The result says what went wrong.
func Run(desktop, env []string, log func(string)) string {
	k := &keeper{env: env, sock: -1, msgs: make(chan message), exits: make(chan exit), born: make(chan struct{}, 1), log: log}
	k.jobs = []*job{{name: "desktop", mode: Keep, args: desktop, longest: longWait, wait: firstWait, at: time.Now()}}
	sig := make(chan os.Signal, 4)
	signal.Notify(sig, syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	defer signal.Stop(sig)
	go k.reap()
	timer := time.NewTimer(0)
	for {
		select {
		case <-timer.C:
		case <-sig:
			k.finish()
		case e := <-k.exits:
			k.ended(e)
		case m := <-k.msgs:
			if m.sock == k.sock {
				k.told(m.fields)
			}
		}
		if k.over && k.empty() {
			return k.fail
		}
		timer.Reset(k.due())
	}
}

// reap waits for all children in one goroutine, since each one that waits costs a thread.
func (k *keeper) reap() {
	for {
		var st syscall.WaitStatus
		pid, err := syscall.Wait4(-1, &st, 0, nil)
		switch {
		case err == syscall.ECHILD:
			<-k.born
		case err == nil:
			k.exits <- exit{pid, st}
		}
	}
}

// due does what has to be done by now, and returns the time until the next thing.
func (k *keeper) due() time.Duration {
	now, next := time.Now(), time.Hour
	for _, j := range k.jobs {
		if j.at.IsZero() {
			continue
		}
		if d := j.at.Sub(now); d > 0 {
			next = min(next, d)
			continue
		}
		switch {
		case j.pid != 0: // it did not stop
			syscall.Kill(-j.pid, syscall.SIGKILL)
			j.at = time.Time{}
		case k.busy(j):
			j.at = now.Add(50 * time.Millisecond)
			next = min(next, 50*time.Millisecond)
		default:
			k.start(j)
			if k.over { // it has given up: look again at once
				return time.Millisecond
			}
			if !j.at.IsZero() {
				next = min(next, j.at.Sub(now))
			}
		}
	}
	return max(next, time.Millisecond)
}

// busy reports whether an older job with this name is still on its way out.
func (k *keeper) busy(j *job) bool {
	for _, o := range k.jobs {
		if o != j && o.name == j.name && o.stopping {
			return true
		}
	}
	return false
}

func (k *keeper) start(j *job) {
	files, env, other := []uintptr{0, 1, 2}, k.env, -1
	if j == k.jobs[0] {
		p, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_SEQPACKET|syscall.SOCK_CLOEXEC, 0)
		if err != nil {
			k.log("desktop: " + err.Error())
			j.at = time.Now().Add(j.longest)
			return
		}
		k.sock, other = p[0], p[1]
		files = append(files, uintptr(other))
		env = append(env[:len(env):len(env)], SocketEnv+"=3")
	}
	j.at = time.Time{}
	path, err := look(j.args[0], env)
	if err == nil {
		j.pid, err = syscall.ForkExec(path, j.args, &syscall.ProcAttr{Dir: j.dir, Env: env, Files: files, Sys: &syscall.SysProcAttr{Setpgid: true}})
	}
	if other >= 0 {
		syscall.Close(other)
		if err != nil { // nobody to talk to
			syscall.Close(k.sock)
			k.sock = -1
		} else {
			go k.listen(k.sock)
			k.greet()
		}
	}
	if err != nil {
		j.pid = 0
		k.log(j.name + " cannot start: " + j.args[0] + ": " + err.Error())
		switch {
		case j == k.jobs[0] && j.began.IsZero(): // without it there is only a black screen
			k.fail = "the desktop cannot start"
			k.finish()
		case j.mode != Once && !j.stopping: // there may be no memory just now
			k.later(j)
		}
		return
	}
	j.began = time.Now()
	select {
	case k.born <- struct{}{}:
	default:
	}
}

// look finds a program in the PATH.
func look(name string, env []string) (string, error) {
	if strings.Contains(name, "/") {
		return name, nil
	}
	for _, e := range env {
		if dirs, ok := strings.CutPrefix(e, "PATH="); ok {
			for _, d := range strings.Split(dirs, ":") {
				p := d + "/" + name
				if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() && st.Mode()&0o111 != 0 {
					return p, nil
				}
			}
		}
	}
	return "", syscall.ENOENT
}

// listen passes on what one run of the desktop says.
func (k *keeper) listen(sock int) {
	buf := make([]byte, maxSize)
	for {
		n, err := syscall.Read(sock, buf)
		if err == syscall.EINTR {
			continue
		}
		if err != nil || n <= 0 {
			k.msgs <- message{sock, nil}
			return
		}
		k.msgs <- message{sock, strings.Split(string(buf[:n]), "\x00")}
	}
}

func (k *keeper) say(fields ...string) {
	syscall.SendmsgN(k.sock, []byte(strings.Join(fields, "\x00")), nil, nil, syscall.MSG_NOSIGNAL|syscall.MSG_DONTWAIT)
}

// greet tells a new desktop what runs already.
func (k *keeper) greet() {
	for _, j := range k.jobs[1:] {
		if !j.stopping && j.mode != Once {
			k.say(append([]string{"have", j.name}, j.args...)...)
		}
	}
	for _, n := range k.notes {
		k.say("note", n)
	}
	k.say("go")
}

func (k *keeper) told(f []string) {
	switch {
	case f == nil:
		syscall.Close(k.sock)
		k.sock = -1
	case k.over:
	case f[0] == "run" && len(f) > 5: // mode, name, folder, longest wait in ms, args
		ms, _ := strconv.Atoi(f[4])
		k.jobs = append(k.jobs, &job{mode: f[1], name: f[2], dir: f[3], longest: time.Duration(ms) * time.Millisecond,
			args: f[5:], wait: firstWait, at: time.Now()})
	case f[0] == "stop" && len(f) == 2:
		for _, j := range k.jobs[1:] {
			if j.name == f[1] {
				k.stop(j)
			}
		}
		k.sweep()
	case f[0] == "note" && len(f) == 2:
		k.notes = append(k.notes, f[1])
	case f[0] == "finish":
		k.finish()
	}
}

func (k *keeper) stop(j *job) {
	if j.stopping {
		return
	}
	j.stopping, j.at = true, time.Time{}
	if j.pid != 0 {
		syscall.Kill(-j.pid, syscall.SIGTERM)
		j.at = time.Now().Add(graceful)
	}
}

// sweep forgets the jobs that have stopped. The desktop keeps its place.
func (k *keeper) sweep() {
	list := k.jobs[:1]
	for _, j := range k.jobs[1:] {
		if !j.stopping || j.pid != 0 {
			list = append(list, j)
		}
	}
	clear(k.jobs[len(list):])
	k.jobs = list
}

func (k *keeper) finish() {
	k.over = true
	for _, j := range k.jobs {
		if j.name != LastJob {
			k.stop(j)
		}
	}
	k.sweep()
	k.empty()
}

// empty reports whether nothing runs any more. It stops the last job when it is alone.
func (k *keeper) empty() bool {
	var last *job
	for _, j := range k.jobs {
		switch {
		case j.name == LastJob:
			last = j
		case j.pid != 0:
			return false
		}
	}
	if last == nil {
		return true
	}
	k.stop(last)
	return last.pid == 0
}

func (k *keeper) ended(e exit) {
	for i, j := range k.jobs {
		if j.pid != e.pid {
			continue
		}
		j.pid, j.at = 0, time.Time{}
		well := e.status.Exited() && e.status.ExitStatus() == 0
		switch {
		case j.stopping || k.over:
			j.stopping = true
			k.sweep()
			return
		case i == 0 && e.status.Exited() && e.status.ExitStatus() == Lost:
			k.fail = "the desktop has given up"
			k.finish()
			return
		case j.mode == Once, j.mode == Ask && well:
			j.stopping = true
			k.sweep()
			k.say("ended", j.name)
			return
		}
		if time.Since(j.began) > steady {
			j.wait, j.falls = firstWait, 0
		}
		if j.falls++; i == 0 && len(k.jobs) == 1 && j.falls == maxFalls { // before it has started anything
			k.fail = "the desktop does not start"
			k.finish()
			return
		}
		k.log(j.name + " has ended (" + describe(e.status) + "), starting it again in " + j.wait.String())
		k.later(j)
		return
	}
}

// later plans the next start of a job, after a wait that grows.
func (k *keeper) later(j *job) {
	j.at = time.Now().Add(j.wait)
	j.wait = min(j.wait*2, j.longest)
}

func describe(s syscall.WaitStatus) string {
	if s.Signaled() {
		return "signal: " + s.Signal().String()
	}
	return "exit status " + strconv.Itoa(s.ExitStatus())
}
