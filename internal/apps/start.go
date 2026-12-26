package apps

import (
	"os/exec"
	"syscall"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

// Start runs a program in its own session, so it outlives the caller.
func Start(dir string, args ...string) error {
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
