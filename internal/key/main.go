// Package key makes this computer a security key for websites. Browsers see a USB device. The TPM keeps the
// keys, and the fingerprint reader asks the user. It is based on linux-id by Matej Smycka and tpm-fido by Peter
// Sanford; see LICENSE in this folder.
package key

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/notice"
	"github.com/unra73d/x11-aura-go/internal/part"
)

func file() *store { return &store{path: filepath.Join(conf.DataDir(), "aura", "passkeys.json")} }

func socketPath() string { return filepath.Join(conf.DataDir(), "aura", "key.sock") }

// Run is the security key while this session has the screen. Otherwise the browser of another user would see it too.
func Run(p *part.Part, locked, onScreen func() bool) error {
	ctx, cancel := context.WithCancel(context.Background())
	p.Defer(cancel)
	owner := newStoreOwner(file())
	p.Defer(owner.stop)
	a := &authenticator{chip: &tpm{}, store: owner, now: time.Now, finger: func(ctx context.Context, site string, create bool) error {
		if locked() || !onScreen() {
			return errors.New("a site asked for a passkey behind the lock")
		}
		return ask(ctx, site, create)
	}}
	var out func()
	gone := make(chan error)
	remove := func() {
		if out != nil {
			out()
			out = nil
		}
	}
	p.Defer(remove)
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	last := ""
	for {
		if seen := onScreen(); !seen {
			remove()
		} else if out == nil {
			d, err := connect()
			if err != nil {
				if s := explain(err); s != last {
					log.Print("passkeys: ", s)
					last = s
				}
			} else {
				last = ""
				ctx, stop := context.WithCancel(ctx)
				out = func() { stop(); d.unplug() }
				l := &link{write: d.write, answer: a.answer}
				p.Go(func() {
					if err := d.read(func(b []byte) { l.report(ctx, b) }); err != nil {
						part.Post(p, gone, err)
					}
				})
			}
		}
		select {
		case <-p.Done():
			return p.Err()
		case err := <-gone:
			return err
		case <-p.Reload:
		case <-tick.C:
		}
	}
}

func connect() (*device, error) {
	f, err := os.OpenFile(tpmPath, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	f.Close()
	return plug()
}

func explain(err error) string {
	switch {
	case errors.Is(err, fs.ErrPermission):
		return err.Error() + "; to allow it, run once: sudo aura-key setup"
	case errors.Is(err, fs.ErrNotExist):
		return err.Error() + "; this needs a TPM 2.0, which may be off in the BIOS, and: sudo aura-key setup"
	}
	return err.Error()
}

// ask shows which site wants a finger, and waits for it.
func ask(ctx context.Context, site string, create bool) error {
	title := "Sign in to " + site
	if create {
		title = "New passkey for " + site
	}
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		return err
	}
	defer bus.Close()
	var id uint32
	show := func(body string) error { // critical, so it stays, also with "do not disturb"
		id, err = notice.Send(bus, notice.Note{ID: id, Icon: "fingerprint", Title: title, Body: body,
			Hints: map[string]dbus.Variant{"urgency": dbus.MakeVariant(byte(2)), "transient": dbus.MakeVariant(true)}})
		return err
	}
	if err := show("Touch the fingerprint reader"); err != nil {
		return fmt.Errorf("the user would not see which site asks: %w", err)
	}
	defer func() { notice.Close(bus, id) }()
	return finger(ctx, func() { show("Not recognised. Touch the reader again") })
}

const usage = `aura-key turns the TPM and the fingerprint reader into a security key for passkeys.
The desktop runs it when it is on in the settings.

  sudo aura-key setup        let the user at the screen use the TPM and play a USB device
  sudo aura-key setup undo   take that back
  aura-key list              the passkeys that are kept here
  aura-key remove NUMBER     forget one, which cannot be undone
`

// Main is the command.
func Main() {
	log.SetFlags(0)
	log.SetPrefix("aura-key: ")
	var err error
	switch args := os.Args[1:]; {
	case len(args) == 1 && args[0] == "list":
		err = list()
	case len(args) == 2 && args[0] == "remove":
		err = forget(args[1])
	case len(args) == 1 && args[0] == "setup":
		err = setup(false)
	case len(args) == 2 && args[0] == "setup" && args[1] == "undo":
		err = setup(true)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		log.Fatal(err)
	}
}

func list() error {
	all, err := allPasskeys()
	if err != nil {
		return err
	}
	if len(all) == 0 {
		fmt.Println("No passkeys yet.")
		return nil
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	for i, k := range all {
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\n", i+1, k.Site, clean(k.Name), k.Made.Format(time.DateOnly))
	}
	return w.Flush()
}

// clean keeps names of a site from controlling the terminal.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r < ' ' || r >= 0x7f && r < 0xa0 {
			return -1
		}
		return r
	}, s)
}

func forget(number string) error {
	site, err := removePasskey(number)
	if err == nil && site == "" {
		return fmt.Errorf("there is no passkey %s; see aura-key list", number)
	}
	if err == nil {
		fmt.Println("Forgotten:", site)
	}
	return err
}

func allPasskeys() ([]passkey, error) {
	if reply, ok, err := askOwner(keyCall{Op: "list"}); ok {
		if err != nil {
			return nil, err
		}
		return reply.List, nil
	}
	return file().load()
}

func removePasskey(number string) (string, error) {
	if reply, ok, err := askOwner(keyCall{Op: "remove", Number: number}); ok {
		if err != nil {
			return "", err
		}
		return reply.Site, nil
	}
	return file().removeNumber(number)
}

const (
	rulePath   = "/etc/udev/rules.d/60-aura-key.rules"
	modulePath = "/etc/modules-load.d/aura-key.conf"
	rule       = `# For passkeys in Aura: the user at the screen may use the TPM, and play a USB device.
# Written by "aura-key setup". "aura-key setup undo" removes it.
KERNEL=="uhid", SUBSYSTEM=="misc", TAG+="uaccess"
KERNEL=="tpmrm0", SUBSYSTEM=="tpmrm", TAG+="uaccess"
`
)

func setup(undo bool) error {
	if os.Geteuid() != 0 {
		return errors.New("this needs an administrator: sudo aura-key setup")
	}
	if undo {
		for _, p := range []string{rulePath, modulePath} {
			if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	} else {
		if _, err := os.Stat("/sys/class/tpm/tpm0"); err != nil {
			return errors.New("this computer has no TPM, or it is off in the BIOS")
		}
		if err := errors.Join(os.WriteFile(rulePath, []byte(rule), 0o644), os.WriteFile(modulePath, []byte("uhid\n"), 0o644)); err != nil {
			return err
		}
	}
	for _, c := range [][]string{{"modprobe", "uhid"}, {"udevadm", "control", "--reload"},
		{"udevadm", "trigger", "--action=add", "/sys/class/tpmrm/tpmrm0", "/sys/class/misc/uhid"}, {"udevadm", "settle", "--timeout=5"}} {
		cmd := exec.Command(c[0], c[1:]...)
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("%s: %w", strings.Join(c, " "), err)
		}
	}
	if undo {
		fmt.Println("Taken back. Restart the computer to be sure that no program still has access.")
	} else {
		fmt.Println("Done. Turn passkeys on in the settings of Aura, on the page Login.")
	}
	return nil
}
