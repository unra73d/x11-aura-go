package session

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// The screen is locked in two layers. A locker covers the session itself. Where LightDM
// runs, its login screen is shown over that, and logging in there takes the cover away.
// The login screen alone would not do: Ctrl+Alt+F7 leads back from it.

const (
	greeter     = "greeter" // the value of the locker setting
	sessionFace = "org.freedesktop.login1.Session"
)

var (
	errNoLocker = errors.New("no screen locker found: install one, such as i3lock")
	lockers     = []string{"xsecurelock", "i3lock", "slock", "xlock", "light-locker-command"}
)

// hasGreeter reports whether LightDM started this session and can show its login screen.
func hasGreeter() bool {
	_, err := exec.LookPath("dm-tool")
	return err == nil && os.Getenv("XDG_SEAT_PATH") != ""
}

func usesGreeter(c *Config) bool {
	return (c.Locker == greeter || c.Locker == "auto" || c.Locker == "") && hasGreeter()
}

func lockerCommand(c *Config) []string {
	setting := c.Locker
	if setting == greeter {
		setting = "auto"
	}
	args := find(setting, lockers)
	if len(args) == 1 {
		switch args[0] {
		case "i3lock": // it is white by itself
			args = append(args, "--color=000000", "--show-keyboard-layout")
		case "light-locker-command":
			args = append(args, "-l")
		}
	}
	return args
}

// lock covers the session and shows the login screen, if there is one.
func lock(c *Config) error {
	return coverThenGreet(func() error { return coverScreen(c) }, func() error { return showGreeter(c) })
}

// coverThenGreet goes to the login screen even when no locker could start: it needs no keyboard grab, which a
// game or a virtual machine may hold.
func coverThenGreet(cover, greet func() error) error {
	return errors.Join(cover(), greet())
}

// showGreeter does nothing in a session that is in the background: the login screen would take the screen from
// the user who is working in another one.
func showGreeter(c *Config) error {
	if !usesGreeter(c) || !onScreen() {
		return nil
	}
	return switchToGreeter()
}

// onScreen reports whether this session has the screen now.
func onScreen() bool {
	bus, err := dbus.ConnectSystemBus()
	if err != nil {
		return true
	}
	defer bus.Close()
	var path dbus.ObjectPath
	if err := bus.Object(loginName, loginPath).Call(loginFace+".GetSession", 0, os.Getenv("XDG_SESSION_ID")).Store(&path); err != nil {
		return true
	}
	v, err := bus.Object(loginName, path).GetProperty(sessionFace + ".Active")
	return err != nil || v.Value() != false
}

// switchUser goes to the login screen whatever locks the screen otherwise. This session stays open, covered.
func switchUser(c *Config) error {
	if !hasGreeter() {
		return errors.New("only LightDM can switch to another user")
	}
	return coverThenGreet(func() error { return coverScreen(c) }, switchToGreeter)
}

func switchToGreeter() error {
	if out, err := exec.Command("dm-tool", "switch-to-greeter").CombinedOutput(); err != nil {
		return fmt.Errorf("dm-tool: %w: %s", err, bytes.TrimSpace(out))
	}
	return nil
}

// coverScreen starts the locker, unless one is there already.
func coverScreen(c *Config) error {
	args := lockerCommand(c)
	if args == nil {
		return errNoLocker
	}
	defer oneAtATime()()
	return tryToCover(locked, freeInput, func() error { return startLocker(args) })
}

// tryToCover starts a locker until the screen is locked, by it or by one that something else has started.
// Two lockers must not compete: the loser would draw over the winner, and lock again after the password.
func tryToCover(locked func() bool, freeInput func(), start func() error) (err error) {
	for range 5 {
		if locked() {
			return nil
		}
		freeInput()
		if locked() {
			return nil
		}
		if err = start(); err == nil {
			return nil
		}
	}
	return err
}

// oneAtATime waits while another process of Aura locks the screen. The result ends its own turn.
func oneAtATime() func() {
	f, err := os.OpenFile(filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), "aura-lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return func() {}
	}
	for range 100 {
		if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) == nil {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	return func() { f.Close() }
}

// freeInput closes a menu or a popup that holds the keyboard or the pointer, since no locker
// can start then. Escape goes to the program that holds them.
func freeInput() {
	x, err := ui.Open()
	if err != nil {
		return
	}
	defer x.Close()
	if ui.Extension(x.Conn, "XTEST") != nil {
		return
	}
	escape := byte(x.Code(ui.KeyEscape))
	// First only wait: the hotkey for the lock may still be held.
	for try := range 20 {
		if x.InputFree() {
			return
		}
		if try >= 8 && try%3 == 2 {
			xtest.FakeInput(x.Conn, xproto.KeyPress, escape, 0, x.Root, 0, 0, 0)
			xtest.FakeInput(x.Conn, xproto.KeyRelease, escape, 0, x.Root, 0, 0, 0)
			x.Sync()
		}
		time.Sleep(60 * time.Millisecond)
	}
}

func startLocker(args []string) error {
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // it must outlive this program
	if err := cmd.Start(); err != nil {
		return err
	}
	// I3lock goes to the background when the screen is locked. Others may stay until it is open again.
	background := args[0] == "i3lock"
	wait := time.Second
	if background {
		wait = 3 * time.Second
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	select {
	case err := <-ended:
		if err != nil {
			return fmt.Errorf("%s: %w", args[0], err)
		}
	case <-time.After(wait):
		if background {
			cmd.Process.Kill()
			return fmt.Errorf("%s cannot take the keyboard", args[0])
		}
	}
	return nil
}

// runningLockers finds the lockers of this user on this display.
func runningLockers() (pids []int) { return processes(lockers[:4]) }

func processes(comms []string) (pids []int) {
	display := func(s string) string { return strings.TrimSuffix(s, ".0") }
	names, _ := filepath.Glob("/proc/[0-9]*/comm")
	for _, p := range names {
		b, err := os.ReadFile(p)
		if err != nil || !slices.Contains(comms, strings.TrimSpace(string(b))) {
			continue
		}
		dir := filepath.Dir(p)
		env, err := os.ReadFile(filepath.Join(dir, "environ")) // only those of the user can be read
		if err != nil || !slices.ContainsFunc(strings.Split(string(env), "\x00"), func(e string) bool {
			v, ok := strings.CutPrefix(e, "DISPLAY=")
			return ok && display(v) == display(os.Getenv("DISPLAY"))
		}) {
			continue
		}
		if pid, err := strconv.Atoi(filepath.Base(dir)); err == nil {
			pids = append(pids, pid)
		}
	}
	return pids
}

func locked() bool { return len(runningLockers()) > 0 }

// Locked reports whether somebody else than the user may be looking: a locker runs, also one of the user's
// own, or this session is not on the screen.
func Locked() bool {
	names := slices.Clone(lockers[:4])
	cfg, _ := loadConfig()
	if f := strings.Fields(cfg.Locker); len(f) > 0 && f[0] != "auto" && f[0] != "none" && f[0] != greeter {
		name := filepath.Base(f[0])
		names = append(names, name[:min(len(name), 15)]) // as the kernel shortens it
	}
	return len(processes(names)) > 0 || !onScreen()
}

func (s *Session) cover() error {
	err := coverScreen(s.config())
	if err != nil {
		log.Print("lock: ", err)
	}
	return err
}

// watchLogin covers the session when another one takes the screen or "loginctl lock-session"
// asks for it, and takes the cover away after a login on the login screen.
func (s *Session) watchLogin() {
	bus, err := dbus.ConnectSystemBus()
	if err != nil {
		log.Print("the login screen cannot unlock this session: ", err)
		return
	}
	defer bus.Close()
	var path dbus.ObjectPath
	if err := bus.Object(loginName, loginPath).Call(loginFace+".GetSession", 0, os.Getenv("XDG_SESSION_ID")).Store(&path); err != nil {
		log.Print("the login screen cannot unlock this session: ", err)
		return
	}
	if err := bus.AddMatchSignal(dbus.WithMatchSender(loginName), dbus.WithMatchObjectPath(path)); err != nil {
		log.Print("the login screen cannot unlock this session: ", err)
		return
	}
	signals := make(chan *dbus.Signal, 16)
	bus.Signal(signals)
	// The screen may have been given away while this program was not there.
	if v, err := bus.Object(loginName, path).GetProperty(sessionFace + ".Active"); err == nil && v.Value() == false {
		s.cover()
	}
	back := &comeback{pause: time.Second, locked: locked, greet: func() {
		s.mu.Lock()
		c := s.cfg
		s.mu.Unlock()
		if err := showGreeter(c); err != nil {
			log.Print("lock: ", err)
		}
	}}
	for sig := range signals {
		if sig.Path != path {
			continue
		}
		switch sig.Name {
		case sessionFace + ".Lock":
			// Only the cover: LightDM sends this too, on the way to its login screen.
			s.cover()
		case sessionFace + ".Unlock":
			for _, pid := range runningLockers() {
				syscall.Kill(pid, syscall.SIGTERM)
			}
		case "org.freedesktop.DBus.Properties.PropertiesChanged":
			if len(sig.Body) < 2 {
				continue
			}
			changed, _ := sig.Body[1].(map[string]dbus.Variant)
			if on, ok := changed["Active"].Value().(bool); ok && !on {
				s.cover()
			} else if ok {
				go back.arrived(time.Now())
			}
		}
	}
}

// comeback shows the login screen when somebody returns to the locked session with Ctrl+Alt+F7
// and not through a login. The locker below would ask for the password too, but in another way.
type comeback struct {
	pause  time.Duration
	locked func() bool
	greet  func()

	mu   sync.Mutex
	last time.Time
}

func (b *comeback) arrived(now time.Time) {
	time.Sleep(b.pause) // after a login the cover goes away at about the same time
	if !b.locked() {
		return
	}
	b.mu.Lock()
	// When the login screen does not work, it leads back here at once: then the locker has to do.
	again := !b.last.IsZero() && now.Sub(b.last) < 15*time.Second
	if !again {
		b.last = now
	}
	b.mu.Unlock()
	if !again {
		b.greet()
	}
}
