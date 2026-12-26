package session

import (
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/jezek/xgb/dpms"
	"github.com/jezek/xgb/screensaver"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const saverName = "org.freedesktop.ScreenSaver"

// idle locks and turns off the screen when nobody is there. The X server does the
// waiting. Players and browsers can hold it off over D-Bus.
type idle struct {
	x    *ui.X
	bus  *dbus.Conn
	lock func()
	dpms bool

	mu         sync.Mutex
	after, off time.Duration
	last       uint32
	holds      map[uint32]string // the D-Bus names of those who hold it off
}

func newIdle(bus *dbus.Conn, lock func()) (*idle, error) {
	x, err := ui.Open()
	if err != nil {
		return nil, err
	}
	i := &idle{x: x, bus: bus, lock: lock, holds: map[uint32]string{}}
	if err := ui.Extension(x.Conn, "MIT-SCREEN-SAVER"); err != nil {
		return nil, err
	}
	if err := ui.Extension(x.Conn, "DPMS"); err != nil {
		log.Print("the screen will not turn off by itself: ", err)
	} else {
		i.dpms = true
	}
	screensaver.SelectInput(x.Conn, xproto.Drawable(x.Root), screensaver.EventNotifyMask)
	go func() {
		for ev := range x.Events() {
			if e, ok := ev.(screensaver.NotifyEvent); ok && e.State == screensaver.StateOn {
				i.mu.Lock()
				on := i.after > 0 && len(i.holds) == 0
				i.mu.Unlock()
				if on {
					i.lock()
				}
			}
		}
	}()
	for _, p := range []dbus.ObjectPath{"/org/freedesktop/ScreenSaver", "/ScreenSaver"} {
		bus.Export(holder{i}, p, saverName)
	}
	if r, err := bus.RequestName(saverName, dbus.NameFlagDoNotQueue); err != nil || r != dbus.RequestNameReplyPrimaryOwner {
		log.Print("another program already provides " + saverName)
	}
	gone := make(chan *dbus.Signal, 32)
	bus.Signal(gone)
	bus.AddMatchSignal(dbus.WithMatchInterface("org.freedesktop.DBus"), dbus.WithMatchMember("NameOwnerChanged"), dbus.WithMatchArg(2, ""))
	go func() {
		for s := range gone {
			if s.Name == "org.freedesktop.DBus.NameOwnerChanged" && len(s.Body) == 3 && s.Body[2] == "" {
				name, _ := s.Body[0].(string)
				i.release(func(_ uint32, owner string) bool { return owner == name })
			}
		}
	}()
	return i, nil
}

func (i *idle) set(after, off time.Duration) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.after, i.off = after, off
	i.apply()
}

// apply tells the X server how long to wait. It is called with the lock held.
func (i *idle) apply() {
	after, off := i.after, i.off
	if len(i.holds) > 0 {
		after, off = 0, 0
	}
	seconds := func(d time.Duration) uint16 { return uint16(min(d/time.Second, 30000)) }
	xproto.SetScreenSaver(i.x.Conn, int16(seconds(after)), 0, xproto.BlankingNotPreferred, xproto.ExposuresNotAllowed)
	if s := seconds(off); !i.dpms {
	} else if s > 0 {
		dpms.Enable(i.x.Conn)
		dpms.SetTimeouts(i.x.Conn, s, s, s)
	} else {
		dpms.SetTimeouts(i.x.Conn, 0, 0, 0)
	}
	i.x.Sync()
}

func (i *idle) release(which func(uint32, string) bool) {
	i.mu.Lock()
	defer i.mu.Unlock()
	n := len(i.holds)
	for id, owner := range i.holds {
		if which(id, owner) {
			delete(i.holds, id)
		}
	}
	if len(i.holds) != n {
		i.apply()
	}
}

// holder is what programs call to keep the screen on.
type holder struct{ i *idle }

func (h holder) Inhibit(sender dbus.Sender, app, reason string) (uint32, *dbus.Error) {
	h.i.mu.Lock()
	defer h.i.mu.Unlock()
	h.i.last++
	h.i.holds[h.i.last] = string(sender)
	h.i.apply()
	return h.i.last, nil
}

func (h holder) UnInhibit(sender dbus.Sender, id uint32) *dbus.Error {
	h.i.release(func(n uint32, owner string) bool { return n == id && owner == string(sender) })
	return nil
}

func (h holder) SimulateUserActivity() *dbus.Error {
	xproto.ForceScreenSaver(h.i.x.Conn, xproto.ScreenSaverReset)
	h.i.x.Sync()
	return nil
}

func (h holder) GetActive() (bool, *dbus.Error) {
	r, err := screensaver.QueryInfo(h.i.x.Conn, xproto.Drawable(h.i.x.Root)).Reply()
	return err == nil && r.State == screensaver.StateOn, nil
}

func (h holder) Lock() *dbus.Error { go h.i.lock(); return nil }

// --- battery ---

// watchBattery warns when the battery runs low. Without a battery it ends at once.
func watchBattery(stop <-chan struct{}) {
	warn := &warner{}
	for {
		pct, discharging, ok := battery("/sys/class/power_supply")
		if !ok {
			return
		}
		if at := warn.check(pct, discharging); at > 0 {
			urgency := byte(1)
			if at <= 5 {
				urgency = 2
			}
			announce(0, "Battery is low", strconv.Itoa(pct)+"% left", "battery-caution", nil,
				map[string]dbus.Variant{"urgency": dbus.MakeVariant(urgency)}, -1)
		}
		select {
		case <-stop:
			return
		case <-time.After(time.Minute):
		}
	}
}

// warner makes sure that every warning comes once per discharge.
type warner struct{ last int }

var warnAt = []int{5, 10, 20}

func (w *warner) check(pct int, discharging bool) int {
	if !discharging {
		w.last = 0
		return 0
	}
	i := slices.IndexFunc(warnAt, func(n int) bool { return pct <= n })
	if i < 0 || w.last != 0 && w.last <= warnAt[i] {
		return 0
	}
	w.last = warnAt[i]
	return w.last
}

// battery adds up the batteries of the computer; those of mice and the like do not count.
func battery(dir string) (pct int, discharging, ok bool) {
	dirs, _ := filepath.Glob(filepath.Join(dir, "BAT*"))
	sum, n := 0, 0
	for _, d := range dirs {
		c, err := readNumber(filepath.Join(d, "capacity"))
		if err != nil {
			continue
		}
		st, _ := os.ReadFile(filepath.Join(d, "status"))
		discharging = discharging || strings.TrimSpace(string(st)) == "Discharging"
		sum, n = sum+c, n+1
	}
	if n == 0 {
		return 0, false, false
	}
	return sum / n, discharging, true
}
