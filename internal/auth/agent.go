package auth

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/godbus/dbus/v5"
)

const (
	polkit     = "org.freedesktop.PolicyKit1"
	authority  = polkit + ".Authority"
	agentFace  = polkit + ".AuthenticationAgent"
	agentPath  = dbus.ObjectPath("/org/aura/AuthenticationAgent")
	cancelName = polkit + ".Error.Cancelled"
)

// agent is what polkit calls.
type agent struct {
	conn  *dbus.Conn
	posts chan<- func(*dialog)
}

// identity is a user or a group, as polkit writes it.
type identity struct {
	Kind    string
	Details map[string]dbus.Variant
}

// request is one question. It ends with one value in done.
type request struct {
	message, action string
	cookie          string
	users           []string // who may answer, the best choice first
	done            chan error
}

var errCancelled = errors.New("cancelled")

func register(posts chan<- func(*dialog), pid int) (*agent, error) {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return nil, err
	}
	a := &agent{conn, posts}
	if err := conn.Export(a, agentPath, agentFace); err != nil {
		return nil, err
	}
	subject := identity{"unix-session", map[string]dbus.Variant{}}
	if pid != 0 {
		start, err := startTime(pid)
		if err != nil {
			return nil, err
		}
		subject = identity{"unix-process", map[string]dbus.Variant{"pid": dbus.MakeVariant(uint32(pid)),
			"start-time": dbus.MakeVariant(start), "uid": dbus.MakeVariant(int32(os.Getuid()))}}
	} else {
		id, err := sessionID(conn)
		if err != nil {
			return nil, fmt.Errorf("which session is this: %w", err)
		}
		subject.Details["session-id"] = dbus.MakeVariant(id)
	}
	lang := os.Getenv("LANG")
	err = conn.Object(polkit, "/org/freedesktop/PolicyKit1/Authority").
		Call(authority+".RegisterAuthenticationAgent", 0, subject, lang, string(agentPath)).Err
	if err != nil {
		return nil, fmt.Errorf("polkit: %w", err)
	}
	return a, nil
}

func sessionID(conn *dbus.Conn) (id string, err error) {
	if id = os.Getenv("XDG_SESSION_ID"); id != "" {
		return id, nil
	}
	login := conn.Object("org.freedesktop.login1", "/org/freedesktop/login1")
	var path dbus.ObjectPath
	if err = login.Call("org.freedesktop.login1.Manager.GetSessionByPID", 0, uint32(os.Getpid())).Store(&path); err != nil {
		return "", err
	}
	err = conn.Object("org.freedesktop.login1", path).StoreProperty("org.freedesktop.login1.Session.Id", &id)
	return id, err
}

// startTime is when a process started, which tells it from a later one with the same number.
func startTime(pid int) (uint64, error) {
	b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return 0, err
	}
	s := string(b)
	f := strings.Fields(s[strings.LastIndexByte(s, ')')+1:]) // the name before it may have spaces
	if len(f) < 20 {
		return 0, errors.New("bad stat file")
	}
	return strconv.ParseUint(f[19], 10, 64)
}

// fromPolkit makes sure that nobody else on the system bus shows our dialog.
func (a *agent) fromPolkit(s dbus.Sender) bool {
	var owner string
	err := a.conn.BusObject().Call("org.freedesktop.DBus.GetNameOwner", 0, polkit).Store(&owner)
	return err == nil && owner == string(s)
}

func (a *agent) BeginAuthentication(sender dbus.Sender, action, message, icon string, details map[string]string,
	cookie string, ids []identity) *dbus.Error {
	if !a.fromPolkit(sender) {
		return dbus.MakeFailedError(errors.New("only polkit may ask"))
	}
	r := &request{message: message, action: action, cookie: cookie, users: users(ids), done: make(chan error, 1)}
	if len(r.users) == 0 {
		return dbus.MakeFailedError(errors.New("no user can answer"))
	}
	a.posts <- func(d *dialog) { d.add(r) }
	if err := <-r.done; err != nil {
		return dbus.NewError(cancelName, []any{err.Error()})
	}
	return nil
}

func (a *agent) CancelAuthentication(sender dbus.Sender, cookie string) *dbus.Error {
	if !a.fromPolkit(sender) {
		return dbus.MakeFailedError(errors.New("only polkit may ask"))
	}
	a.posts <- func(d *dialog) { d.cancel(cookie) }
	return nil
}

// users lists the names of those who may answer: ourselves first, root last.
func users(ids []identity) (list []string) {
	me := strconv.Itoa(os.Getuid())
	var root []string
	for _, id := range ids {
		uid, ok := id.Details["uid"].Value().(uint32)
		if id.Kind != "unix-user" || !ok {
			continue
		}
		u, err := user.LookupId(strconv.Itoa(int(uid)))
		switch {
		case err != nil:
		case u.Uid == me:
			list = slices.Insert(list, 0, u.Username)
		case uid == 0:
			root = append(root, u.Username)
		default:
			list = append(list, u.Username)
		}
	}
	return append(list, root...)
}
