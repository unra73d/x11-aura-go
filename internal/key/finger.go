package key

import (
	"context"
	"errors"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	fprint  = "net.reactivated.Fprint"
	tries   = 3
	patient = 30 * time.Second
)

// finger waits until fprintd recognises one of the user. It calls again after a wrong one.
func finger(ctx context.Context, again func()) error {
	ctx, cancel := context.WithTimeout(ctx, patient)
	defer cancel()
	bus, err := dbus.ConnectSystemBus()
	if err != nil {
		return err
	}
	defer bus.Close()
	var path dbus.ObjectPath
	if err := bus.Object(fprint, "/net/reactivated/Fprint/Manager").CallWithContext(ctx, fprint+".Manager.GetDefaultDevice", 0).Store(&path); err != nil {
		return err
	}
	// Any program can send a signal to this connection. Only those of the service count.
	var owner string
	if err := bus.BusObject().CallWithContext(ctx, "org.freedesktop.DBus.GetNameOwner", 0, fprint).Store(&owner); err != nil {
		return err
	}
	if err := bus.AddMatchSignal(dbus.WithMatchSender(fprint), dbus.WithMatchObjectPath(path),
		dbus.WithMatchInterface(fprint+".Device"), dbus.WithMatchMember("VerifyStatus")); err != nil {
		return err
	}
	signals := make(chan *dbus.Signal, 16)
	bus.Signal(signals)
	device := bus.Object(fprint, path)
	call := func(name string, args ...any) error {
		return device.CallWithContext(ctx, fprint+".Device."+name, 0, args...).Err
	}
	if err := call("Claim", ""); err != nil {
		return err
	}
	stop := func(name string) { // also after the time is over
		c, done := context.WithTimeout(context.Background(), 2*time.Second)
		defer done()
		device.CallWithContext(c, fprint+".Device."+name, 0)
	}
	defer stop("Release")
	for try := 1; ; try++ {
		for len(signals) > 0 { // left from the try before
			<-signals
		}
		if err := call("VerifyStart", "any"); err != nil {
			return err
		}
		result, err := verdict(ctx, signals, owner, path)
		stop("VerifyStop")
		switch {
		case err != nil:
			return err
		case result == "verify-match":
			return nil
		case result != "verify-no-match":
			return errors.New("the fingerprint reader: " + result)
		case try == tries:
			return errNoMatch
		}
		again()
	}
}

func verdict(ctx context.Context, signals <-chan *dbus.Signal, owner string, path dbus.ObjectPath) (string, error) {
	for {
		select {
		case <-ctx.Done():
			if errors.Is(ctx.Err(), context.DeadlineExceeded) {
				return "", errTimeout
			}
			return "", errCancelled
		case s, ok := <-signals:
			if !ok {
				return "", errors.New("lost the system bus")
			}
			if s.Sender != owner || s.Path != path || s.Name != fprint+".Device.VerifyStatus" || len(s.Body) != 2 {
				continue
			}
			result, _ := s.Body[0].(string)
			if done, _ := s.Body[1].(bool); done {
				return result, nil
			}
		}
	}
}
