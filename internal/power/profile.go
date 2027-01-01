package power

import (
	"fmt"
	"log"
	"os"
	"os/exec"
	"slices"
	"syscall"
	"time"
)

const (
	profilePath        = "/sys/firmware/acpi/platform_profile"
	installedHelper    = "/usr/bin/aura-power"
	installedPolicy    = "/usr/share/polkit-1/actions/org.aura.power.policy"
	pkexecWait         = 2 * time.Second
	ProfileLowPower    = "low-power"
	ProfileBalanced    = "balanced"
	ProfilePerformance = "performance"
)

var profileNames = []string{ProfileLowPower, ProfileBalanced, ProfilePerformance}

// Profiles lists the profile names in the order the settings show them.
func Profiles() []string { return slices.Clone(profileNames) }

// DefaultProfile is the profile used when a source has none.
func DefaultProfile() string { return ProfileBalanced }

func validProfile(name string) error {
	if !slices.Contains(profileNames, name) {
		return fmt.Errorf("unknown performance profile %q", name)
	}
	return nil
}

func writeProfile(name string) error {
	f, err := os.OpenFile(profilePath, os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}
	_, err = f.WriteString(name)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// ProfileHelper is the entry point of the aura-power helper. It accepts exactly one of the profile
// names and writes it to the platform profile file.
func ProfileHelper(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("expected one profile name, got %d", len(args))
	}
	if err := validProfile(args[0]); err != nil {
		return err
	}
	return writeProfile(args[0])
}

// SetProfile changes the performance profile of the computer. It uses the installed helper through
// pkexec when the helper and the polkit policy are installed, and writes the profile file directly
// when they are missing or pkexec cannot do it. A failure is logged and never fatal.
func SetProfile(name string) error {
	if err := validProfile(name); err != nil {
		return err
	}
	if installed() {
		pkexec, err := exec.LookPath("pkexec")
		if err == nil {
			err = profileThroughPkexec(pkexec, name)
		}
		if err == nil {
			return nil
		}
		log.Printf("profile %s: %v; writing directly", name, err)
	}
	return writeProfile(name)
}

func installed() bool {
	_, helperErr := os.Stat(installedHelper)
	_, policyErr := os.Stat(installedPolicy)
	return helperErr == nil && policyErr == nil
}

func profileThroughPkexec(pkexec, name string) error {
	cmd := exec.Command(pkexec, installedHelper, name)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	timer := time.NewTimer(pkexecWait)
	defer timer.Stop()
	select {
	case err := <-done:
		return err
	case <-timer.C:
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		<-done // reap it
		return fmt.Errorf("pkexec did not finish in %s", pkexecWait)
	}
}
