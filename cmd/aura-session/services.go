package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/jezek/xgb"
	"github.com/jezek/xgb/randr"
	"github.com/unra73d/x11-aura-go/internal/screens"
)

const (
	busName = "org.aura.Session"
	busPath = dbus.ObjectPath("/org/aura/Session")

	loginName = "org.freedesktop.login1"
	loginPath = dbus.ObjectPath("/org/freedesktop/login1")
	loginFace = "org.freedesktop.login1.Manager"
)

// remote is what other programs can call.
type remote struct{ s *Session }

func (r remote) Leave(way string, now bool) *dbus.Error {
	if _, ok := leaveWays[way]; !ok {
		return dbus.MakeFailedError(errors.New("no such way to leave"))
	}
	go r.s.leave(way, now)
	return nil
}

func (r remote) Reload() *dbus.Error {
	if err := r.s.reload(); err != nil {
		return dbus.MakeFailedError(err)
	}
	return nil
}

func (s *Session) serve() (*dbus.Conn, error) {
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	if err := bus.Export(remote{s}, busPath, busName); err != nil {
		return nil, err
	}
	r, err := bus.RequestName(busName, dbus.NameFlagDoNotQueue)
	if err != nil {
		return nil, err
	}
	if r != dbus.RequestNameReplyPrimaryOwner {
		return nil, errors.New("Aura is already running")
	}
	return bus, nil
}

var errNotRunning = errors.New("Aura is not running")

// askSession calls a method of the running session.
func askSession(method string, args ...any) error {
	if !knownBus() {
		return errNotRunning
	}
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		return err
	}
	defer bus.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	err = bus.Object(busName, busPath).CallWithContext(ctx, busName+"."+method, dbus.FlagNoAutoStart, args...).Err
	var e dbus.Error
	if errors.As(err, &e) && (e.Name == "org.freedesktop.DBus.Error.ServiceUnknown" || e.Name == "org.freedesktop.DBus.Error.NameHasNoOwner") {
		return errNotRunning
	}
	return err
}

// logind asks the system to sleep, restart or turn off.
func logind(method string) error {
	bus, err := dbus.ConnectSystemBus()
	if err != nil {
		return err
	}
	defer bus.Close()
	return bus.Object(loginName, loginPath).Call(loginFace+"."+method, 0, true).Err
}

// shareEnvironment tells the display to programs that D-Bus and systemd start for us.
func shareEnvironment(bus *dbus.Conn) {
	env, list := map[string]string{}, []string{}
	for _, k := range []string{"DISPLAY", "XAUTHORITY", "XDG_CURRENT_DESKTOP", "XDG_SESSION_DESKTOP", "DESKTOP_SESSION",
		"XDG_SESSION_TYPE", "XDG_SESSION_ID", "DBUS_SESSION_BUS_ADDRESS", "PATH"} {
		if v := os.Getenv(k); v != "" {
			env[k] = v
			list = append(list, k+"="+v)
		}
	}
	bus.BusObject().Call("org.freedesktop.DBus.UpdateActivationEnvironment", 0, env)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	bus.Object("org.freedesktop.systemd1", "/org/freedesktop/systemd1").
		CallWithContext(ctx, "org.freedesktop.systemd1.Manager.SetEnvironment", dbus.FlagNoAutoStart, list)
}

// --- lock ---

var errNoLocker = errors.New("no screen locker found: install one, such as i3lock")

func lock(c *Config) error {
	args := find(c.Locker, []string{"xsecurelock", "i3lock", "slock", "xlock", "light-locker-command"})
	if args == nil {
		return errNoLocker
	}
	if args[0] == "light-locker-command" {
		args = append(args, "-l")
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // it must outlive this program
	if err := cmd.Start(); err != nil {
		return err
	}
	// Some lockers go to the background when the screen is locked, others stay until it is open again.
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	select {
	case err := <-ended:
		if err != nil {
			return fmt.Errorf("%s: %w", args[0], err)
		}
	case <-time.After(time.Second):
	}
	return nil
}

// watchSleep locks the screen before the computer sleeps, also when the lid closes.
func (s *Session) watchSleep() {
	bus, err := dbus.ConnectSystemBus()
	if err != nil {
		log.Print("the screen will not lock on sleep: ", err)
		return
	}
	defer bus.Close()
	// While we hold this file, sleep waits for us, but not longer than logind allows.
	hold := func() (fd dbus.UnixFD, err error) {
		err = bus.Object(loginName, loginPath).
			Call(loginFace+".Inhibit", 0, "sleep", "Aura", "Lock the screen", "delay").Store(&fd)
		return
	}
	if err := bus.AddMatchSignal(dbus.WithMatchInterface(loginFace), dbus.WithMatchMember("PrepareForSleep")); err != nil {
		log.Print("the screen will not lock on sleep: ", err)
		return
	}
	signals := make(chan *dbus.Signal, 4)
	bus.Signal(signals)
	fd, err := hold()
	if err != nil {
		log.Print("the screen will not lock on sleep: ", err)
		return
	}
	for sig := range signals {
		if sig.Name != loginFace+".PrepareForSleep" || len(sig.Body) == 0 {
			continue
		}
		if sleep, _ := sig.Body[0].(bool); !sleep {
			if fd, err = hold(); err != nil {
				log.Print(err)
				fd = -1
			}
			continue
		}
		s.mu.Lock()
		on := s.cfg.LockOnSleep
		s.mu.Unlock()
		if on {
			s.lockNow()
		}
		if fd >= 0 {
			syscall.Close(int(fd))
		}
	}
}

// watchScreen draws the wallpaper again when the size of the screen changes, and ends with the X server.
func (s *Session) watchScreen(events <-chan xgb.Event) {
	settle := time.NewTimer(time.Hour)
	settle.Stop()
	plugged := time.NewTimer(time.Hour)
	plugged.Stop()
	for {
		select {
		case ev, ok := <-events:
			if !ok {
				s.finish()
				return
			}
			switch ev.(type) {
			case randr.ScreenChangeNotifyEvent:
				settle.Reset(500 * time.Millisecond)
			case randr.NotifyEvent: // a monitor was plugged in or out
				plugged.Reset(time.Second)
			}
		case <-plugged.C:
			s.arrangeScreens()
		case <-settle.C:
			s.wallpaper()
		}
	}
}

// arrangeScreens puts the monitors into their saved places when the set of monitors is a new one.
func (s *Session) arrangeScreens() {
	s.xmu.Lock()
	defer s.xmu.Unlock()
	if s.screens == "" {
		screens.Probe(s.x)
	}
	list, stale, err := screens.Read(s.x)
	if err != nil {
		return
	}
	set := screens.SetName(list)
	if set == s.screens && !stale {
		return // someone has only changed the arrangement
	}
	s.screens = set
	if _, err := screens.Restore(s.x); err != nil {
		log.Print("monitors: ", err)
	}
}
