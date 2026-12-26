package main

import (
	"cmp"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/jezek/xgb/randr"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// What auto looks for, the best choice first.
var (
	windowManagers = []string{"openbox", "xfwm4", "icewm", "marco", "kwin_x11", "metacity", "jwm", "fluxbox", "i3"}
	compositors    = []string{"picom", "xcompmgr"}
)

type Session struct {
	mu    sync.Mutex // for cfg and jobs
	cfg   *Config
	jobs  []*job
	extra []child // from autostart; they are not started again

	x       *ui.X
	xmu     sync.Mutex // atoms are cached without a lock
	bus     *dbus.Conn
	over    chan struct{}
	screens string // the set of monitors that are arranged now
	leaving atomic.Bool

	// These may be nil: without them only a part of the comfort is missing.
	keys    *keyboard
	idle    *idle
	look    *look
	battery chan struct{} // closed to stop the warnings
	once    sync.Once
}

func newSession(cfg *Config) (*Session, error) {
	x, err := ui.Open()
	if err != nil {
		return nil, err
	}
	s := &Session{cfg: cfg, x: x, over: make(chan struct{})}
	if x.HasRandr {
		randr.SelectInput(x.Conn, x.Root, randr.NotifyMaskScreenChange|randr.NotifyMaskOutputChange)
	}
	if s.bus, err = s.serve(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Session) finish() { s.once.Do(func() { close(s.over) }) }

func (s *Session) hasWM() bool {
	s.xmu.Lock()
	defer s.xmu.Unlock()
	return s.x.WindowManager()
}

func (s *Session) composited() bool {
	s.xmu.Lock()
	defer s.xmu.Unlock()
	return s.x.Composited()
}

func (s *Session) start() {
	// Before the window manager, which may want the same keys: the first one gets them.
	var err error
	if s.keys, err = newKeyboard(); err != nil {
		log.Print("hotkeys: ", err)
	} else {
		s.keys.keys = s.cfg.hotkeys()
		s.keys.grab()
		go s.keys.loop()
	}
	s.arrangeScreens()
	events := s.x.Events()
	go s.watchScreen(events)
	shareEnvironment(s.bus)
	go s.watchSleep()
	if s.idle, err = newIdle(s.bus, s.lockNow); err != nil {
		log.Print("the screen will not lock by itself: ", err)
	}
	if s.look, err = newLook(s.bus); err != nil {
		log.Print("themes: ", err)
	}
	s.apply(s.cfg)

	if s.hasWM() {
		log.Print("a window manager is already running")
	} else if j := s.wmJob(s.cfg); j != nil {
		s.add(j)
		for range 50 {
			if s.hasWM() {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
	} else {
		log.Print("no window manager found: install one, such as openbox")
	}
	s.wallpaper()
	time.Sleep(300 * time.Millisecond) // some window managers are compositors too
	for _, j := range s.wanted(s.cfg) {
		s.add(j)
	}
	s.autostart()
}

func (s *Session) add(j *job) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.jobs = append(s.jobs, j)
	j.start()
}

// apply uses the settings that are not about jobs.
func (s *Session) apply(c *Config) {
	setKeyboard(c)
	if s.keys != nil {
		s.keys.set <- c.hotkeys()
	}
	if s.idle != nil {
		s.idle.set(time.Duration(c.LockAfter)*time.Minute, time.Duration(c.ScreenOff)*time.Minute)
	}
	if s.look != nil {
		s.look.set(c)
	}
	if c.BatteryWarning && s.battery == nil {
		s.battery = make(chan struct{})
		go watchBattery(s.battery)
	} else if !c.BatteryWarning && s.battery != nil {
		close(s.battery)
		s.battery = nil
	}
}

func (s *Session) lockNow() {
	s.mu.Lock()
	c := s.cfg
	s.mu.Unlock()
	if err := lock(c); err != nil {
		log.Print("lock: ", err)
	}
}

// find returns the command for a setting: a command line, auto or none.
func find(setting string, known []string) []string {
	switch setting {
	case "none":
		return nil
	case "auto", "":
		for _, name := range known {
			if _, err := exec.LookPath(name); err == nil {
				return []string{name}
			}
		}
		return nil
	}
	return []string{"/bin/sh", "-c", "exec " + setting}
}

func (s *Session) wmJob(c *Config) *job {
	args := find(c.WM, windowManagers)
	if args == nil && c.WM != "none" {
		args = find("auto", windowManagers)
	}
	if args == nil {
		return nil
	}
	return &job{name: "window manager", args: args, maxWait: 5 * time.Second, exited: func(err error) bool {
		if err != nil {
			return false
		}
		time.Sleep(300 * time.Millisecond)
		if !s.hasWM() { // it was told to exit, and no other one has replaced it
			s.finish()
		}
		return true
	}}
}

// wanted lists the jobs for a config, without the window manager.
func (s *Session) wanted(c *Config) (list []*job) {
	const slow = time.Minute
	if args := find(c.Compositor, compositors); args != nil && (s.ours("compositor") || !s.composited()) {
		list = append(list, &job{name: "compositor", args: args, maxWait: slow})
	}
	if c.Notify {
		list = append(list, &job{name: "notify", args: []string{program("aura-notify")}, maxWait: slow})
	}
	if c.Auth {
		list = append(list, &job{name: "auth", args: []string{program("aura-auth")}, maxWait: slow})
	}
	if c.Clip {
		list = append(list, &job{name: "clip", args: []string{program("aura-clip")}, maxWait: slow})
	}
	if c.Dock {
		list = append(list, &job{name: "dock", args: []string{program("aura-dock")}, maxWait: slow})
	}
	if c.Run {
		list = append(list, &job{name: "run", args: []string{program("aura-run")}, maxWait: slow})
	}
	if c.Glow {
		// Without a compositor the glow would be a black bar.
		list = append(list, &job{name: "glow", args: append([]string{program("aura-glow")}, c.GlowArgs...),
			maxWait: slow, ready: s.composited})
	}
	return list
}

func (s *Session) ours(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.jobs, func(j *job) bool { return j.name == name })
}

// reload applies a changed config. The window manager stays, since programs may depend on it.
func (s *Session) reload() error {
	c, err := loadConfig()
	if err != nil {
		return err
	}
	want := s.wanted(c)
	s.mu.Lock()
	s.cfg = c
	var keep []*job
	for _, j := range s.jobs {
		i := slices.IndexFunc(want, j.same)
		if i >= 0 {
			want = slices.Delete(want, i, i+1)
		}
		if i >= 0 || j.name == "window manager" {
			keep = append(keep, j)
		} else {
			j.stop()
		}
	}
	for _, j := range want {
		j.start()
	}
	s.jobs = append(keep, want...)
	s.mu.Unlock()
	s.apply(c)
	s.wallpaper()
	return nil
}

// stop ends everything, the window manager last.
func (s *Session) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.extra {
		select {
		case <-c.ended:
		default:
			end(c.cmd, c.ended)
		}
	}
	for _, j := range slices.Backward(s.jobs) {
		j.stop()
	}
	s.bus.Close()
	s.x.Close()
}

type child struct {
	cmd   *exec.Cmd
	ended chan error
}

// autostart runs the commands of the config and the programs that ask for it.
func (s *Session) autostart() {
	s.mu.Lock()
	defer s.mu.Unlock()
	run := func(args []string, dir string) {
		cmd := command(args)
		cmd.Dir = cmp.Or(dir, conf.Home())
		if err := cmd.Start(); err != nil {
			log.Printf("autostart %s: %v", args[0], err)
			return
		}
		c := child{cmd, make(chan error, 1)}
		go func() { c.ended <- cmd.Wait() }()
		s.extra = append(s.extra, c)
	}
	for _, line := range s.cfg.Autostart {
		run([]string{"/bin/sh", "-c", line}, "")
	}
	if !s.cfg.XDGAutostart {
		return
	}
	for _, a := range autostartApps() {
		if a.Terminal {
			a.Exec = append([]string{"x-terminal-emulator", "-e"}, a.Exec...)
		}
		run(a.Exec, a.Dir)
	}
}

// autostartApps reads the autostart folders. A file in the user's folder replaces the one of the system.
func autostartApps() (list []*apps.App) {
	dirs := []string{filepath.Join(conf.UserDir(), "autostart")}
	for _, d := range filepath.SplitList(cmp.Or(os.Getenv("XDG_CONFIG_DIRS"), "/etc/xdg")) {
		dirs = append(dirs, filepath.Join(d, "autostart"))
	}
	seen := map[string]bool{}
	for _, d := range dirs {
		files, _ := filepath.Glob(filepath.Join(d, "*.desktop"))
		for _, f := range files {
			name := filepath.Base(f)
			if seen[name] {
				continue
			}
			seen[name] = true
			if a := apps.Read(f); a != nil && a.Fits() && !a.NoAutostart {
				list = append(list, a)
			}
		}
	}
	return list
}

// --- small things around the jobs ---

func setKeyboard(c *Config) {
	if c.Keyboard == "" {
		return
	}
	args := []string{"-layout", c.Keyboard, "-option", ""}
	if c.KeyboardOptions != "" {
		args = append(args, "-option", c.KeyboardOptions)
	}
	if out, err := exec.Command("setxkbmap", args...).CombinedOutput(); err != nil {
		log.Printf("keyboard: %v: %s", err, strings.TrimSpace(string(out)))
	}
}

// wallpaper runs in a short process of its own, so its memory does not stay.
func (s *Session) wallpaper() {
	if err := command([]string{self(), "wallpaper"}).Run(); err != nil {
		log.Print("wallpaper: ", err)
	}
}
