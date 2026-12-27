package keeper

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// This program is also the desktop that the keeper of a test runs.
func TestMain(m *testing.M) {
	if os.Getenv(SocketEnv) != "" {
		desktop(os.Args[1], os.Args[2])
		return
	}
	os.Exit(m.Run())
}

func desktop(what, dir string) {
	c, err := Dial()
	if err != nil {
		panic(err)
	}
	note(dir, "starts", "x")
	if what == "bad" {
		os.Exit(1)
	}
	if what == "lost" {
		os.Exit(Lost)
	}
	sh := func(s string) []string { return []string{"sh", "-c", s} }
	if !c.Notes["seen"] {
		c.Note("seen")
		c.Run(Keep, "stays", "", time.Second, sh("echo $$ >> stays; trap 'echo end >> order' TERM; sleep 30 & wait")...)
		c.Run(Keep, "falls", dir, time.Second, sh("printf x >> falls; exit 1")...)
		c.Run(Once, "once", dir, 0, sh("printf x >> once; exit 1")...)
		c.Run(Keep, "family", dir, time.Second, sh("(while :; do printf x >> family; sleep 0.05; done) & wait")...)
		c.Run(Ask, LastJob, dir, time.Second, sh("trap 'echo last >> order; exit' TERM; sleep 30 & wait; wait")...)
		time.Sleep(1200 * time.Millisecond) // falls starts at 0 and 0.5 s, then at 1.5 s
		syscall.Kill(os.Getpid(), syscall.SIGKILL)
	}
	if len(c.Have) != 4 || c.Have["stays"][0] != "sh" || c.Have["once"] != nil {
		note(dir, "error", "have")
	}
	c.Stop("family")
	c.Run(Ask, "asked", "", time.Second, "true")
	if f, err := c.Next(); err != nil || !slices.Equal(f, []string{"ended", "asked"}) {
		note(dir, "error", "asked")
	}
	c.Finish()
	time.Sleep(10 * time.Second)
}

func note(dir, name, s string) {
	f, _ := os.OpenFile(filepath.Join(dir, name), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	f.WriteString(s)
	f.Close()
}

func run(t *testing.T, what, dir string) (string, string) {
	self, _ := os.Executable()
	t.Chdir(dir)
	var log []string
	res := Run([]string{self, what, dir}, os.Environ(), func(s string) { log = append(log, s) })
	return res, strings.Join(log, "\n")
}

func read(dir, name string) string {
	b, _ := os.ReadFile(filepath.Join(dir, name))
	return strings.TrimSpace(string(b))
}

func TestKeeper(t *testing.T) {
	d := t.TempDir()
	res, log := run(t, "good", d)
	if res != "" || read(d, "error") != "" {
		t.Error(res, read(d, "error"), log)
	}
	if read(d, "starts") != "xx" || read(d, "once") != "x" || len(read(d, "falls")) < 2 {
		t.Error("starts", read(d, "starts"), read(d, "once"), read(d, "falls"), log)
	}
	if pids := strings.Fields(read(d, "stays")); len(pids) != 1 {
		t.Error("a job was started again with the desktop")
	} else if pid, _ := strconv.Atoi(pids[0]); syscall.Kill(pid, 0) == nil {
		t.Error("a job is left")
	}
	if s := read(d, "order"); s != "end\nlast" {
		t.Error("the window manager has to end last: ", s)
	}
	n := len(read(d, "family"))
	time.Sleep(200 * time.Millisecond)
	if n == 0 || len(read(d, "family")) != n {
		t.Error("a child of a stopped job is still running")
	}
}

func TestGivesUp(t *testing.T) {
	for what, starts := range map[string]int{"bad": maxFalls, "lost": 1} {
		d := t.TempDir()
		if res, _ := run(t, what, d); res == "" || len(read(d, "starts")) != starts {
			t.Error(what, res, read(d, "starts"))
		}
	}
	if s := Run([]string{"/no/such/program"}, nil, func(string) {}); s == "" {
		t.Error("no error")
	}
}

func TestCannotStart(t *testing.T) {
	missing := func(mode string) *job {
		return &job{name: "x", mode: mode, args: []string{"/no/such/program"}, wait: firstWait, longest: longWait}
	}
	desktop, keep, ask, once, stopping := missing(Keep), missing(Keep), missing(Ask), missing(Once), missing(Keep)
	desktop.began = time.Now() // it has run before
	stopping.stopping = true
	k := &keeper{jobs: []*job{desktop, keep, ask, once, stopping}, sock: -1, born: make(chan struct{}, 1), log: func(string) {}}
	for _, j := range k.jobs {
		k.start(j)
	}
	if k.over || k.fail != "" || k.sock != -1 {
		t.Error("the session ends:", k.fail, k.sock)
	}
	for i, j := range []*job{desktop, keep, ask} {
		if j.at.IsZero() || j.wait != 2*firstWait {
			t.Error("not tried again:", i, j.wait)
		}
	}
	if !once.at.IsZero() || !stopping.at.IsZero() {
		t.Error("tried again")
	}
}
