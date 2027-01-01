// Package mcp lets AI agents use the Aura desktop through the Model Context Protocol. It only talks over its
// standard input and output, so only a program that the user runs can reach it.
//
// The page "AI agents" of the settings writes ~/.config/aura/mcp, which says how much: "access = basic", the usual, or "access = full". This limits
// what this server does. It is no sandbox: an agent that can write files or run commands can do more.
package mcp

import (
	"bytes"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const usage = `aura-mcp lets an AI agent use the desktop. The agent starts it, for example:

  claude mcp add aura -- aura mcp

It has basic access, which the page "AI agents" of the settings can change. There it can also listen on a
port, for agents that do not start programs.
`

func Main() {
	log.SetFlags(0)
	log.SetPrefix("aura-mcp: ")
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	flag.Parse()
	join()
	if os.Getenv("DISPLAY") != "" {
		if err := ui.Prepare(); err != nil {
			log.Fatal(err)
		}
	}
	s := newServer(fullAccess)
	if err := s.serve(os.Stdin, os.Stdout); err != nil {
		s.stopWorkers()
		log.Fatal(err)
	}
	s.stopWorkers()
}

// fullAccess is read every time, so that taking it back works at once.
func fullAccess() bool { return conf.LoadMCP().Full }

// process is one of the user's own with "aura desktop" as its command.
type process struct {
	pid int
	env []string
}

func desktops() (list []process) {
	dirs, _ := filepath.Glob("/proc/[0-9]*")
	for _, d := range dirs {
		st, err := os.Stat(d)
		if err != nil || int(st.Sys().(*syscall.Stat_t).Uid) != os.Getuid() {
			continue
		}
		cmd, _ := os.ReadFile(d + "/cmdline")
		args := strings.Split(string(bytes.TrimRight(cmd, "\x00")), "\x00")
		if len(args) != 2 || filepath.Base(args[0]) != "aura" || args[1] != "desktop" {
			continue
		}
		env, err := os.ReadFile(d + "/environ")
		if err != nil {
			continue
		}
		pid, _ := strconv.Atoi(filepath.Base(d))
		list = append(list, process{pid, strings.Split(string(env), "\x00")})
	}
	return list
}

var sessionEnv = []string{"DISPLAY", "XAUTHORITY", "DBUS_SESSION_BUS_ADDRESS", "XDG_RUNTIME_DIR", "XDG_SESSION_ID",
	"XDG_SEAT_PATH", "XDG_CURRENT_DESKTOP", "LANG"}

// join takes from the desktop what an agent may have left out of the environment, and finds the programs
// beside this one.
func join() {
	if d := desktops(); len(d) > 0 {
		for _, e := range d[0].env {
			if k, v, ok := strings.Cut(e, "="); ok && slices.Contains(sessionEnv, k) && os.Getenv(k) == "" {
				os.Setenv(k, v)
			}
		}
	}
	if exe, err := os.Executable(); err == nil {
		os.Setenv("PATH", filepath.Dir(exe)+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
}
