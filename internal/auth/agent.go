package auth

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/unra73d/x11-aura-go/internal/part"
)

const (
	polkit     = "org.freedesktop.PolicyKit1"
	authority  = polkit + ".Authority"
	agentFace  = polkit + ".AuthenticationAgent"
	agentPath  = dbus.ObjectPath("/org/aura/AuthenticationAgent")
	cancelName = polkit + ".Error.Cancelled"
	busDriver  = "org.freedesktop.DBus"
)

// agent is what polkit calls.
type agent struct {
	p    *part.Part
	conn *dbus.Conn
	show func(ctx context.Context, r *request) error // asks the user
	turn chan struct{}                               // one dialog at a time

	mu      sync.Mutex
	waiting map[string]context.CancelFunc // by cookie
}

// identity is a user or a group, as polkit writes it.
type identity struct {
	Kind    string
	Details map[string]dbus.Variant
}

// request is one question.
type request struct {
	Message, Action string
	Cookie          string
	Users           []string // who may answer, the best choice first
}

var errCancelled = errors.New("cancelled")

// Run is the agent as a part of the desktop.
func Run(p *part.Part) error { return serve(p, 0) }

func serve(p *part.Part, pid int) error {
	conn, err := dbus.ConnectSystemBus()
	if err != nil {
		return err
	}
	p.Defer(func() { conn.Close() }) // polkit then forgets the agent
	a := newAgent(p, conn, dialogProcess)
	p.Defer(a.cancelAll)
	signals := make(chan *dbus.Signal, 8)
	conn.Signal(signals)
	// Asked for before we register, so that no restart of polkit is missed.
	if err := conn.AddMatchSignal(dbus.WithMatchSender(busDriver), dbus.WithMatchMember("NameOwnerChanged"),
		dbus.WithMatchArg(0, polkit)); err != nil {
		return err
	}
	if err := a.register(pid); err != nil {
		return err
	}
	p.Go(func() { a.follow(signals, func() error { return a.register(pid) }) })
	for {
		select {
		case <-p.Done():
			return p.Err()
		case <-p.Reload: // the dialog reads the theme itself
		case <-conn.Context().Done():
			return errors.New("lost the D-Bus connection")
		}
	}
}

func newAgent(p *part.Part, conn *dbus.Conn, show func(context.Context, *request) error) *agent {
	return &agent{p: p, conn: conn, show: show, turn: make(chan struct{}, 1), waiting: map[string]context.CancelFunc{}}
}

// follow registers again when polkit has been restarted, as the new one knows nothing of us.
func (a *agent) follow(signals <-chan *dbus.Signal, register func() error) {
	var again <-chan time.Time
	var wait time.Duration
	for {
		select {
		case <-a.p.Done():
			return
		case s, ok := <-signals:
			if !ok {
				return
			}
			if s.Name != busDriver+".NameOwnerChanged" || s.Sender != busDriver || len(s.Body) != 3 || s.Body[0] != polkit {
				continue
			}
			again = nil
			if s.Body[1] != "" {
				a.cancelAll() // nobody waits for these answers any more
			}
			if s.Body[2] != "" {
				again, wait = time.After(0), time.Second
			}
		case <-again:
			again = nil
			if err := register(); err != nil {
				log.Print("auth: ", err) // it may not be ready yet
				again, wait = time.After(wait), min(2*wait, time.Minute)
			}
		}
	}
}

// dialogProcess runs "aura-auth -ask". The request goes through a pipe, as others can read arguments.
func dialogProcess(ctx context.Context, r *request) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, self)
	cmd.Args = []string{"aura-auth", "-ask"}
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	in.Write(b) // it stays open: the dialog ends when we do
	if cmd.Wait() != nil {
		return errCancelled
	}
	return nil
}

func (a *agent) register(pid int) error {
	conn := a.conn
	if err := conn.Export(a, agentPath, agentFace); err != nil {
		return err
	}
	subject := identity{"unix-session", map[string]dbus.Variant{}}
	if pid != 0 {
		start, err := startTime(pid)
		if err != nil {
			return err
		}
		subject = identity{"unix-process", map[string]dbus.Variant{"pid": dbus.MakeVariant(uint32(pid)),
			"start-time": dbus.MakeVariant(start), "uid": dbus.MakeVariant(int32(os.Getuid()))}}
	} else {
		id, err := sessionID(conn)
		if err != nil {
			return fmt.Errorf("which session is this: %w", err)
		}
		subject.Details["session-id"] = dbus.MakeVariant(id)
	}
	lang := os.Getenv("LANG")
	err := conn.Object(polkit, "/org/freedesktop/PolicyKit1/Authority").
		Call(authority+".RegisterAuthenticationAgent", 0, subject, lang, string(agentPath)).Err
	if err != nil {
		return fmt.Errorf("polkit: %w", err)
	}
	return nil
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
	r := &request{Message: message, Action: action, Cookie: cookie, Users: users(ids)}
	if len(r.Users) == 0 {
		return dbus.MakeFailedError(errors.New("no user can answer"))
	}
	if err := a.ask(r); err != nil {
		return dbus.NewError(cancelName, []any{err.Error()})
	}
	return nil
}

// ask waits for its turn, and then for the user.
func (a *agent) ask(r *request) error {
	defer a.p.Catch() // D-Bus calls this in a goroutine of its own
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.mu.Lock()
	a.waiting[r.Cookie] = cancel
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.waiting, r.Cookie)
		a.mu.Unlock()
	}()
	select {
	case a.turn <- struct{}{}:
		defer func() { <-a.turn }()
	case <-ctx.Done():
		return errCancelled
	case <-a.p.Done():
		return errCancelled
	}
	if ctx.Err() != nil || a.p.Err() != nil {
		return errCancelled
	}
	return a.show(ctx, r)
}

func (a *agent) cancelAll() {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, cancel := range a.waiting {
		cancel()
	}
}

func (a *agent) CancelAuthentication(sender dbus.Sender, cookie string) *dbus.Error {
	if !a.fromPolkit(sender) {
		return dbus.MakeFailedError(errors.New("only polkit may ask"))
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if cancel := a.waiting[cookie]; cancel != nil {
		cancel()
	}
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
