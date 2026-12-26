package auth

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// With pam_fprintd PAM first waits for a finger and only then takes a password. So the dialog starts two checks: the
// first one holds the reader, and the second one, which cannot get it, goes on to the password at once.

const (
	pamPath   = "/etc/pam.d/polkit-1"
	pamMark   = "# Written by \"aura-auth finger\"."
	fingerBad = 3 // wrong fingers, and then only the password counts
	rounds    = 6 // of ten seconds
)

// fingerOn reports whether polkit takes a finger.
func fingerOn() bool {
	b, err := os.ReadFile(pamPath)
	return err == nil && bytes.Contains(b, []byte("pam_fprintd.so"))
}

// pamConfig puts the finger before the configuration of the system. Ten seconds is the least that the module knows:
// after a cancelled question the reader stays busy for the rest of them.
func pamConfig(system string) []byte {
	return []byte(`#%PAM-1.0
` + pamMark + ` "aura-auth finger undo" removes it.
-auth	[success=done default=ignore]	pam_fprintd.so max-tries=3 timeout=10
@include ` + system + "\n")
}

func setFinger(undo bool) error {
	if os.Geteuid() != 0 {
		return errors.New("this needs an administrator: sudo aura-auth finger")
	}
	old, err := os.ReadFile(pamPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err == nil && !bytes.Contains(old, []byte(pamMark)) {
		return fmt.Errorf("%s is not from Aura, so it stays as it is", pamPath)
	}
	if undo {
		if err == nil {
			if err := os.Remove(pamPath); err != nil {
				return err
			}
		}
		fmt.Println("Taken back: only the password counts.")
		return nil
	}
	const system = "/usr/lib/pam.d/polkit-1"
	if _, err := os.Stat(system); err != nil {
		return fmt.Errorf("this works only where polkit has its configuration in /usr: %w", err)
	}
	found := false
	for _, p := range []string{"/usr/lib/*/security/pam_fprintd.so", "/usr/lib/security/pam_fprintd.so", "/usr/lib64/security/pam_fprintd.so"} {
		m, _ := filepath.Glob(p)
		found = found || len(m) > 0
	}
	if !found {
		return errors.New("pam_fprintd is missing: sudo apt install libpam-fprintd")
	}
	t := pamPath + ".new"
	if err := os.WriteFile(t, pamConfig(system), 0o644); err != nil {
		return err
	}
	if err := os.Rename(t, pamPath); err != nil {
		return err
	}
	fmt.Println("Done. The password dialog of Aura now also takes a finger. Sudo and the login do not change.")
	return nil
}

// watchFinger makes h the check that waits for a finger, and asks for the password beside it.
func (d *dialog) watchFinger(h *helper) {
	d.finger, d.fingerSaid = h, true
	d.h = nil
	d.start()
}

// heardFinger gets what the check of the finger says.
func (d *dialog) heardFinger(kind sayKind, text string) {
	switch kind {
	case sayInfo:
		d.fingerSaid = true
	case sayError:
		d.wrong++
		d.note, d.bad = "Finger not recognised", true
	case sayYes:
		d.finish(nil)
		return
	default: // the time is over, and it wants a password like the other one
		again := kind != sayNo && d.fingerSaid && d.wrong < fingerBad && d.round < rounds
		d.stopFinger()
		if again {
			d.round++
			if h, err := d.open(); err == nil {
				d.finger = h
			}
		}
	}
	d.draw()
}

func (d *dialog) stopFinger() {
	if d.finger != nil {
		d.finger.stop()
	}
	d.finger, d.fingerSaid = nil, false
}
