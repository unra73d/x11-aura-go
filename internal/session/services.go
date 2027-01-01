package session

import (
	"context"
	"errors"
	"log"
	"os"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/jezek/xgb"
	"github.com/jezek/xgb/randr"
	"github.com/unra73d/x11-aura-go/internal/screens"
	"github.com/unra73d/x11-aura-go/internal/sound"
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

func (r remote) powerWorker() (*powerWorker, *dbus.Error) {
	if r.s.power == nil {
		return nil, dbus.MakeFailedError(errors.New("Aura is starting"))
	}
	return r.s.power, nil
}

func dbusError(err error) *dbus.Error {
	if err == nil {
		return nil
	}
	return dbus.MakeFailedError(err)
}

func (r remote) StepVolume(dir int) (sound.Level, *dbus.Error) {
	w, err := r.powerWorker()
	if err != nil {
		return sound.Level{}, err
	}
	l, err2 := w.volumeStep(dir)
	return l, dbusError(err2)
}

func (r remote) SetVolume(percent int) (sound.Level, *dbus.Error) {
	w, err := r.powerWorker()
	if err != nil {
		return sound.Level{}, err
	}
	l, err2 := w.volumeSet(percent)
	return l, dbusError(err2)
}

func (r remote) ToggleMute() (sound.Level, *dbus.Error) {
	w, err := r.powerWorker()
	if err != nil {
		return sound.Level{}, err
	}
	l, err2 := w.muteToggle()
	return l, dbusError(err2)
}

func (r remote) SetMute(on bool) (sound.Level, *dbus.Error) {
	w, err := r.powerWorker()
	if err != nil {
		return sound.Level{}, err
	}
	l, err2 := w.muteSet(on)
	return l, dbusError(err2)
}

func (r remote) StepBrightness(dir int) (int, *dbus.Error) {
	w, err := r.powerWorker()
	if err != nil {
		return 0, err
	}
	pct, err2 := w.brightnessStep(dir)
	return pct, dbusError(err2)
}

func (r remote) SetBrightness(percent int) (int, *dbus.Error) {
	w, err := r.powerWorker()
	if err != nil {
		return 0, err
	}
	pct, err2 := w.brightnessSet(percent)
	return pct, dbusError(err2)
}

func (s *Session) serve() (*dbus.Conn, error) {
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	if err := bus.Export(remote{s}, busPath, busName); err != nil {
		bus.Close()
		return nil, err
	}
	r, err := bus.RequestName(busName, dbus.NameFlagDoNotQueue)
	if err != nil {
		bus.Close()
		return nil, err
	}
	if r != dbus.RequestNameReplyPrimaryOwner {
		bus.Close()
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
	missed := false // the screen could not be covered before the sleep
	for sig := range signals {
		if sig.Name != loginFace+".PrepareForSleep" || len(sig.Body) == 0 {
			continue
		}
		if sleep, _ := sig.Body[0].(bool); !sleep {
			if fd, err = hold(); err != nil {
				log.Print(err)
				fd = -1
			}
			// Not before the sleep: the login screen would start while everything stops.
			c := s.config()
			if c.LockOnSleep {
				err := afterSleep(missed, locked, func() error { return lock(c) }, func() error { return showGreeter(c) })
				if err != nil {
					log.Print("lock: ", err)
				}
			}
			continue
		}
		missed = s.config().LockOnSleep && s.cover() != nil
		if fd >= 0 {
			syscall.Close(int(fd))
		}
	}
}

// afterSleep shows the login screen over the locked session, or tries to lock again if that failed before.
func afterSleep(missed bool, locked func() bool, lock, greet func() error) error {
	switch {
	case missed:
		return lock()
	case locked():
		return greet()
	}
	return nil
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
			if !ok { // a new start finds out whether the X server is gone too
				log.Fatal("lost the X connection")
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
