package session

import (
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/notice"
)

// leave ends the session in one of these ways, after the programs had a chance to ask about unsaved files.
var leaveWays = map[string]struct{ question, button, logind string }{
	"logout":   {"Cannot log out yet", "Log out anyway", ""},
	"reboot":   {"Cannot restart yet", "Restart anyway", "Reboot"},
	"poweroff": {"Cannot shut down yet", "Shut down anyway", "PowerOff"},
}

const closeTime = 8 * time.Second

func (s *Session) leave(way string, now bool) {
	if !s.leaving.CompareAndSwap(false, true) {
		return
	}
	defer s.leaving.Store(false)
	w := leaveWays[way]
	if !now {
		for _, win := range s.openWindows() {
			s.xmu.Lock()
			s.x.Ask(win, "_NET_CLOSE_WINDOW", 0, 2)
			s.xmu.Unlock()
		}
		for end := time.Now().Add(closeTime); len(s.openWindows()) > 0; time.Sleep(100 * time.Millisecond) {
			if time.Now().After(end) {
				if !s.askAnyway(w.question, w.button) {
					return
				}
				break
			}
		}
	}
	if w.logind != "" {
		if err := logind(w.logind); err != nil {
			log.Print(err)
			notice.Show(notice.Note{Title: "Aura", Body: err.Error(), Icon: "dialog-error"})
			return
		}
	}
	s.finish()
}

// openWindows lists the windows of programs that the user works with.
func (s *Session) openWindows() (list []xproto.Window) {
	s.xmu.Lock()
	defer s.xmu.Unlock()
	for _, v := range s.x.Prop32(s.x.Root, "_NET_CLIENT_LIST") {
		if w := xproto.Window(v); !s.x.Skip(w) {
			list = append(list, w)
		}
	}
	return list
}

func (s *Session) windowNames() string {
	var names []string
	for _, w := range s.openWindows() {
		s.xmu.Lock()
		_, class := s.x.Class(w)
		s.xmu.Unlock()
		if class != "" && !slices.Contains(names, class) {
			names = append(names, class)
		}
	}
	return strings.Join(names, ", ")
}

// askAnyway shows which programs are still open. It returns true if the user wants to end them.
func (s *Session) askAnyway(question, button string) bool {
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		return false
	}
	defer bus.Close()
	signals := notice.Watch(bus)
	id, err := notice.Send(bus, notice.Note{Title: question, Body: fmt.Sprintf("Still open: %s. Unsaved work there will be lost.", s.windowNames()),
		Icon: "dialog-warning", Actions: []string{"now", button, "stay", "Stay"}, Hints: map[string]dbus.Variant{"urgency": dbus.MakeVariant(byte(2))}})
	if err != nil {
		log.Print("nobody can be asked about the open programs: ", err)
		return false
	}
	return notice.Answer(signals, id) == "now"
}
