// Package scenario holds the only tests of Aura: they use the built programs like a person would and look at what
// comes out of it. Each covers requirements of spec/, which the comment "spec:" above it names.
// test/run.sh runs them on an invisible screen in a container.
package scenario

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/dpms"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
	"github.com/unra73d/x11-aura-go/test/desk"
)

// desktop is an empty home and an X server, only for one test.
type desktop struct {
	*testing.T
	*desk.Screen
	root     *testing.T
	home     string
	stepName string
	limit    time.Duration // how long an expectation waits; zero means three seconds
	session  *exec.Cmd
	started  bool
}

// keep registers a cleanup at the end of the whole scenario, not of the current step.
func (d *desktop) keep(f func()) { d.root.Cleanup(f) }

// newDesktop starts no program of Aura yet.
func newDesktop(t *testing.T) *desktop {
	t.Helper()
	if os.Getenv("AURA_SCENARIOS") == "" {
		t.Skip("run it with test/run.sh")
	}
	home := t.TempDir()
	run := filepath.Join(home, "run")
	os.Mkdir(run, 0o700)
	for k, v := range map[string]string{"HOME": home, "XDG_RUNTIME_DIR": run, "XDG_CONFIG_HOME": "", "XDG_DATA_HOME": "",
		"XDG_CACHE_HOME": "", "XDG_STATE_HOME": "", "LANG": "C.UTF-8"} {
		t.Setenv(k, v)
	}
	xvfb := exec.Command("Xvfb", "-displayfd", "1", "-screen", "0", "1280x800x24", "-noreset", "+extension", "DPMS")
	xvfb.Env = append(os.Environ(), "LD_PRELOAD=/usr/libexec/aura-scenarios/xdpms.so")
	t.Setenv("DISPLAY", ":"+firstLine(t, xvfb))
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", firstLine(t, exec.Command("dbus-daemon", "--session", "--nofork", "--print-address")))
	s, err := desk.Open(filepath.Join(os.Getenv("AURA_OUT"), t.Name()))
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(s.Out, 0o755)
	d := &desktop{T: t, Screen: s, root: t, home: home}
	t.Cleanup(func() {
		if t.Failed() {
			s.Picture("failed")
		}
		s.X.Close()
	})
	return d
}

// firstLine starts a server that tells where it is, and ends it after the test.
func firstLine(t *testing.T, c *exec.Cmd) string {
	t.Helper()
	out, err := c.StdoutPipe()
	if err == nil {
		err = c.Start()
	}
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Process.Kill(); c.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatalf("%s: %v", c.Path, err)
	}
	return strings.TrimSpace(line)
}

// start is a login: it runs the whole session of Aura, and waits until it can be used. One that runs already ends.
func (d *desktop) start() {
	d.Helper()
	d.stop()
	log, err := os.OpenFile(filepath.Join(d.Out, "session.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		d.Fatal(err)
	}
	defer log.Close()
	c := exec.Command("aura-session")
	c.Stderr = log
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := c.Start(); err != nil {
		d.Fatal(err)
	}
	if d.session = c; !d.started {
		d.started = true
		d.Cleanup(d.stop)
	}
	d.until("the session answers", func() bool { return exec.Command("aura-session", "reload").Run() == nil && d.X.WindowManager() })
}

// stop ends the session. Its files stay, so start is like the next login.
func (d *desktop) stop() {
	if d.session == nil {
		return
	}
	syscall.Kill(-d.session.Process.Pid, syscall.SIGTERM)
	ended := make(chan bool)
	go func(c *exec.Cmd) { c.Wait(); close(ended) }(d.session)
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		syscall.Kill(-d.session.Process.Pid, syscall.SIGKILL)
		<-ended
	}
	d.session = nil
}

// until waits for something that a person would see happen. The test goes no further without it.
func (d *desktop) until(what string, ok func() bool) {
	d.Helper()
	if desk.Until("", ok) != nil {
		d.Fatal("it never happened: " + what)
	}
}

// must ends the test after an error.
func (d *desktop) must(err error) {
	d.Helper()
	if err != nil {
		d.Fatal(err)
	}
}

// config is a file of ~/.config/aura, such as session.
func (d *desktop) config(name string) string {
	b, _ := os.ReadFile(filepath.Join(d.home, ".config/aura", name))
	return string(b)
}

// setConfig changes one line of a config file, like a person with an editor, and makes Aura read it.
func (d *desktop) setConfig(name, key, value string) {
	d.Helper()
	line := key + " = " + value
	text := d.config(name)
	if old := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(key) + ` *=.*$`); old.MatchString(text) {
		text = old.ReplaceAllLiteralString(text, line)
	} else {
		text += "\n" + line + "\n"
	}
	p := filepath.Join(d.home, ".config/aura", name)
	d.must(os.MkdirAll(filepath.Dir(p), 0o755))
	d.must(os.WriteFile(p, []byte(text), 0o644))
	if d.session != nil {
		exec.Command("aura-session", "reload").Run() // it fails after a wrong value, but takes the others
	}
}

// setting is what aura-mcp tells an agent about one option of the settings window.
type setting struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Value any    `json:"value"`
}

// settings lists the options that the settings window has now, with their values.
func (d *desktop) settings(search string) (list []setting) {
	d.Helper()
	p := filepath.Join(d.home, ".config/aura/mcp")
	d.must(os.MkdirAll(filepath.Dir(p), 0o755))
	d.must(os.WriteFile(p, []byte("access = full\n"), 0o644))
	d.must(json.Unmarshal([]byte(d.mcp("settings_list", map[string]any{"search": search})), &list))
	return list
}

// mcpBasic calls one tool of aura-mcp with basic access, as the usual agent has it.
func (d *desktop) mcpBasic(tool string, args map[string]any) string {
	d.Helper()
	d.cfg("mcp").set("access = basic")
	return d.mcp(tool, args)
}

// xTimeouts reads the X server's screensaver timeout and DPMS off timeout, in seconds.
func (d *desktop) xTimeouts() (lock, off uint16, err error) {
	if err := dpms.Init(d.X.Conn); err != nil {
		return 0, 0, err
	}
	saver, err := xproto.GetScreenSaver(d.X.Conn).Reply()
	if err != nil {
		return 0, 0, err
	}
	timeouts, err := dpms.GetTimeouts(d.X.Conn).Reply()
	if err != nil {
		return 0, 0, err
	}
	return saver.Timeout, timeouts.OffTimeout, nil
}

// waitTimeouts waits until the X server has the lock and screen-off timers, in minutes.
func (d *desktop) waitTimeouts(lock, off int) {
	d.Helper()
	d.until(fmt.Sprintf("the X server has timers %d and %d minutes", lock, off), func() bool {
		l, o, err := d.xTimeouts()
		return err == nil && l == uint16(lock*60) && o == uint16(off*60)
	})
}

var mediaKeys = map[string]xproto.Keysym{
	"XF86AudioMute":         0x1008ff12,
	"XF86AudioLowerVolume":  0x1008ff11,
	"XF86AudioRaiseVolume":  0x1008ff13,
	"XF86MonBrightnessDown": 0x1008ff03,
	"XF86MonBrightnessUp":   0x1008ff02,
}

// mediaKey presses and lets go a media key through XTEST, mapping a spare keycode when the keymap lacks it.
func (d *desktop) mediaKey(name string) {
	d.Helper()
	sym, ok := mediaKeys[name]
	if !ok {
		d.Fatalf("unknown media key %q", name)
	}
	setup := xproto.Setup(d.X.Conn)
	count := byte(setup.MaxKeycode - setup.MinKeycode + 1)
	m, err := xproto.GetKeyboardMapping(d.X.Conn, setup.MinKeycode, count).Reply()
	d.must(err)
	var code, free xproto.Keycode
	for i := range int(count) {
		empty := true
		for j := range int(m.KeysymsPerKeycode) {
			if off := i*int(m.KeysymsPerKeycode) + j; off < len(m.Keysyms) {
				k := m.Keysyms[off]
				if k != 0 {
					empty = false
				}
				if k == sym {
					code = setup.MinKeycode + xproto.Keycode(i)
				}
			}
		}
		if empty && free == 0 {
			free = setup.MinKeycode + xproto.Keycode(i)
		}
	}
	if code == 0 {
		if free == 0 {
			d.Fatalf("there is no free keycode for %s", name)
		}
		code = free
		d.must(xproto.ChangeKeyboardMappingChecked(d.X.Conn, 1, code, 1, []xproto.Keysym{sym}).Check())
	}
	d.must(xtest.FakeInputChecked(d.X.Conn, xproto.KeyPress, byte(code), 0, d.X.Root, 0, 0, 0).Check())
	time.Sleep(8 * time.Millisecond)
	d.must(xtest.FakeInputChecked(d.X.Conn, xproto.KeyRelease, byte(code), 0, d.X.Root, 0, 0, 0).Check())
	time.Sleep(20 * time.Millisecond)
}

// mcp calls one tool of aura-mcp and returns its text.
func (d *desktop) mcp(tool string, args map[string]any) string {
	d.Helper()
	c := exec.Command("aura-mcp")
	in, err := c.StdinPipe()
	d.must(err)
	out, err := c.StdoutPipe()
	d.must(err)
	d.must(c.Start())
	defer func() { in.Close(); c.Wait() }()
	send := json.NewEncoder(in)
	send.Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "scenario", "version": "1"}}})
	send.Encode(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
	for r := json.NewDecoder(out); ; {
		var a struct {
			ID     int
			Error  *struct{ Message string }
			Result struct {
				IsError bool
				Content []struct{ Text string }
			}
		}
		if err := r.Decode(&a); err != nil {
			d.Fatalf("aura-mcp %s: %v", tool, err)
		}
		if a.ID != 2 {
			continue
		}
		if a.Error != nil || a.Result.IsError || len(a.Result.Content) == 0 {
			d.Fatalf("aura-mcp %s: %+v", tool, a)
		}
		return a.Result.Content[0].Text
	}
}

// device is a real one of the X server. The server of the tests has no driver, so give adds the properties that
// the libinput driver would have made, and enable is like plugging it in.
type device struct {
	d  *desktop
	op byte
	id byte
}

// mouse is the other pointer, which the scenario does not scroll with.
func (d *desktop) mouse() device { return d.deviceNamed("Xvfb mouse") }

// pointer is the pointer of the test: its clicks and wheel come from it.
func (d *desktop) pointer() device { return d.deviceNamed("Virtual core XTEST pointer") }

// deviceNamed is a device of the X server called name.
func (d *desktop) deviceNamed(name string) device {
	d.Helper()
	r, err := xproto.QueryExtension(d.X.Conn, 15, "XInputExtension").Reply()
	d.must(err)
	out, err := exec.Command("xinput", "list", "--id-only", name).Output()
	d.must(err)
	id, err := strconv.Atoi(strings.TrimSpace(string(out)))
	d.must(err)
	return device{d, r.MajorOpcode, byte(id)}
}

// setNatural turns the natural scrolling of the device on or off, as its settings do.
func (v device) setNatural(on bool) { v.give("libinput Natural Scrolling Enabled", on) }

// natural tells whether the natural scrolling of the device is on.
func (v device) natural() bool {
	on, _ := v.has("libinput Natural Scrolling Enabled").(bool)
	return on
}

func (v device) request(minor byte, reply bool, body []byte) ([]byte, error) {
	buf := append([]byte{v.op, minor, 0, 0}, body...)
	xgb.Put16(buf[2:], uint16(len(buf)/4))
	ck := v.d.X.Conn.NewCookie(true, reply)
	v.d.X.Conn.NewRequest(buf, ck)
	if !reply {
		return nil, ck.Check()
	}
	return ck.Reply()
}

// give sets a property: a float32, or a bool.
func (v device) give(property string, value any) {
	v.d.Helper()
	b := make([]byte, 20)
	xgb.Put32(b, uint32(v.d.X.Atom(property)))
	xgb.Put32(b[4:], uint32(xproto.AtomInteger))
	b[8], b[9] = v.id, 8
	xgb.Put32(b[12:], 1)
	switch x := value.(type) {
	case float32:
		xgb.Put32(b[4:], uint32(v.d.X.Atom("FLOAT")))
		b[9] = 32
		xgb.Put32(b[16:], math.Float32bits(x))
	case bool:
		if x {
			b[16] = 1
		}
	default:
		v.d.Fatalf("a property cannot be %T", value)
	}
	_, err := v.request(37, false, b)
	v.d.must(err)
}

// has reads a property: a float32, a bool, or nil if there is none.
func (v device) has(property string) any {
	v.d.Helper()
	b := make([]byte, 20)
	xgb.Put32(b, uint32(v.d.X.Atom(property)))
	xgb.Put32(b[12:], 1)
	b[16] = v.id
	r, err := v.request(39, true, b)
	v.d.must(err)
	switch {
	case len(r) < 36 || xgb.Get32(r[16:]) != 1:
		return nil
	case r[20] == 32:
		return math.Float32frombits(binary.LittleEndian.Uint32(r[32:]))
	default:
		return r[32] != 0
	}
}

// plug takes the device out and puts it in again.
func (v device) plug() {
	v.d.Helper()
	id := strconv.Itoa(int(v.id))
	v.d.must(errors.Join(desk.Run("xinput", "disable", id), desk.Run("xinput", "enable", id)))
}
