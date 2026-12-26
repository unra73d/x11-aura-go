package apps

import (
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

// Terminal is the usual one of Debian, a link to a real program.
const Terminal = "x-terminal-emulator"

// realTerminal follows the link: some terminals look for their settings under the name that they are started with.
func realTerminal() string {
	if p, err := exec.LookPath(Terminal); err == nil {
		if real, err := filepath.EvalSymlinks(p); err == nil {
			return real
		}
	}
	return Terminal
}

// Start runs a program in its own session, so it outlives the caller.
func Start(dir string, args ...string) error {
	if args[0] == Terminal {
		args = append([]string{realTerminal()}, args[1:]...)
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Dir = dir
	if dir == "" {
		cmd.Dir = conf.Home()
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
