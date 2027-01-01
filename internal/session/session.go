package session

import (
	"cmp"
	"context"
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
	"github.com/unra73d/x11-aura-go/internal/keeper"
	"github.com/unra73d/x11-aura-go/internal/speech"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// What auto looks for, the best choice first.
var (
	windowManagers = []string{"aura-wm", "openbox", "xfwm4", "icewm", "marco", "kwin_x11", "metacity", "jwm", "fluxbox", "i3"}
	compositors    = []string{"picom", "xcompmgr"}
)

type Session struct {
	setup   sync.Mutex // start and reload, one at a time; taken before the others
	mu      sync.Mutex // for cfg and jobs
	cfg     *Config
	jobs    []*job
	keep    *keeper.Client
	ctx     context.Context
	cancel  context.CancelFunc
	wall    *wallpaperWorker
	applier *applyWorker
	jobq    *jobQueue

	x       *ui.X
	xmu     sync.Mutex // atoms are cached without a lock
	bus     *dbus.Conn
	changed chan struct{} // the config was read again
	screens string        // the set of monitors that are arranged now
	leaving atomic.Bool

	// These may be nil: without them only a part of the comfort is missing.
	keys     *keyboard
	pointers *pointers
	idle     *idle
	look     *look
	battery  chan struct{} // closed to stop the warnings
	power    *powerWorker
}

func newSession(cfg *Config, k *keeper.Client) (*Session, error) {
	if err := ui.Prepare(); err != nil {
		return nil, err
	}
	x, err := ui.Open()
	if err != nil {
		return nil, err
	}
	s := &Session{cfg: cfg, x: x, keep: k, changed: make(chan struct{}, 1)}
	for name, args := range k.Have {
		s.jobs = append(s.jobs, &job{name: name, args: args})
	}
	if x.HasRandr {
		randr.SelectInput(x.Conn, x.Root, randr.NotifyMaskScreenChange|randr.NotifyMaskOutputChange)
	}
	if s.bus, err = s.serve(); err != nil {
		x.Close()
		return nil, err
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	s.wall = newWallpaperWorker(s.ctx)
	s.applier = newApplyWorker(s.ctx)
	s.jobq = newJobQueue(k)
	go s.wall.loop()
	go s.applier.loop()
	go s.jobq.loop()
	return s, nil
}

// finish ends the session. The keeper then stops everything, this program too.
func (s *Session) finish() {
	if err := s.keep.Finish(); err != nil {
		log.Fatal(err)
	}
}

// follow listens to the keeper.
func (s *Session) follow() {
	for {
		f, err := s.keep.Next()
		if err != nil {
			log.Fatal(err) // nobody else could end this program
		}
		if len(f) == 2 && f[0] == "ended" && f[1] == keeper.LastJob {
			time.Sleep(300 * time.Millisecond)
			if !s.hasWM() { // it was told to exit, and no other one has replaced it
				s.finish()
			}
		}
	}
}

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
	go s.follow()
	s.setup.Lock()
	// Before the window manager, which may want the same keys: the first one gets them.
	var err error
	if s.keys, err = newKeyboard(); err != nil {
		log.Print("hotkeys: ", err)
	} else {
		s.keys.tellLayout.Store(s.cfg.LayoutNote)
		settings := s.cfg.Keyboard
		s.keys.settings.Store(&settings)
		s.keys.keys = s.cfg.hotkeys()
		s.keys.grab()
	}
	s.arrangeScreens()
	s.wallpaper() // nothing waits for it
	go s.watchScreen(s.x.Events())
	shareEnvironment(s.bus)
	go s.watchSleep()
	go s.watchLogin()
	if s.idle, err = newIdle(s.bus, s.lockNow); err != nil {
		log.Print("the screen will not lock by itself: ", err)
	}
	if s.look, err = newLook(s.bus); err != nil {
		log.Print("themes: ", err)
	}
	if s.pointers, err = newPointers(); err != nil {
		log.Print("the settings of the pointer stay: ", err)
	} else {
		go s.pointers.loop()
	}
	s.power = newPowerWorker(s)
	go s.power.loop()
	if err := s.power.start(s.cfg.Power); err != nil {
		log.Print("power: ", err)
	}
	go s.power.watchSource()
	if s.keys != nil {
		s.keys.power = s.power
		go s.keys.loop()
	}
	s.apply(s.cfg)
	applyReq := s.applier.submit(s.cfg.Keyboard, false, "")
	s.setup.Unlock()

	s.applier.wait(applyReq)
	if !s.ours(keeper.LastJob) {
		s.startWM() // not under the lock: it waits for seconds
	}
	s.setup.Lock()
	defer s.setup.Unlock()
	want := s.wanted(s.cfg)
	s.mu.Lock()
	s.jobs = change(s.jobq, s.jobs, want, isWM)
	s.mu.Unlock()
	if !s.keep.Notes["autostart"] { // it stays when this program falls
		s.jobq.note("autostart")
		s.autostart()
	}
}

func isWM(j *job) bool { return j.name == keeper.LastJob }

func (s *Session) startWM() {
	if s.hasWM() {
		log.Print("a window manager is already running")
		return
	}
	j := s.wmJob(s.config())
	if j == nil {
		log.Print("no window manager found")
		return
	}
	s.waitForKeys()
	s.mu.Lock()
	s.jobs = append(s.jobs, j)
	j.start(s.jobq)
	s.mu.Unlock()
	for end := time.Now().Add(5 * time.Second); !s.hasWM() && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
	if name := filepath.Base(j.args[0]); name != "aura-wm" && name != "openbox" {
		time.Sleep(300 * time.Millisecond) // it may be a compositor too
	}
}

// waitForKeys waits until the parts with hotkeys have them. Each takes its selection when the key is its own.
func (s *Session) waitForKeys() {
	var wait []string
	c := s.config()
	for sel, on := range map[string]bool{"_AURA_RUN": c.Run, "_AURA_SWITCH": c.Switch, "_AURA_CLIP": c.Clip} {
		if on {
			wait = append(wait, sel)
		}
	}
	for end := time.Now().Add(2 * time.Second); len(wait) > 0 && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		s.xmu.Lock()
		wait = slices.DeleteFunc(wait, func(sel string) bool { return s.x.Owner(sel) != 0 })
		s.xmu.Unlock()
	}
}

// apply uses the settings that are not about jobs.
func (s *Session) apply(c *Config) {
	if s.pointers != nil {
		s.pointers.set <- c.pointerWants()
	}
	if s.keys != nil {
		s.keys.tellLayout.Store(c.LayoutNote)
		settings := c.Keyboard
		s.keys.settings.Store(&settings)
		s.keys.set <- c.hotkeys()
	}
	if s.look != nil {
		s.look.set(c)
	}
	s.download(c)
	if c.BatteryWarning && s.battery == nil {
		s.battery = make(chan struct{})
		go watchBattery(s.battery)
	} else if !c.BatteryWarning && s.battery != nil {
		close(s.battery)
		s.battery = nil
	}
}

// config is the settings of now.
func (s *Session) config() *Config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

func (s *Session) lockNow() {
	if err := lock(s.config()); err != nil {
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
			if p, err := exec.LookPath(program(name)); err == nil {
				if strings.HasPrefix(name, "aura-") {
					name = p // beside this program, also when that is not installed
				}
				return []string{name}
			}
		}
		return nil
	}
	return []string{"/bin/sh", "-c", "exec " + setting}
}

// usesOpenbox reports whether it runs as it is, without options from the user.
func usesOpenbox(c *Config) bool {
	args := find(c.WM, windowManagers)
	return c.WM == "openbox" || len(args) == 1 && args[0] == "openbox"
}

func (s *Session) wmJob(c *Config) *job {
	args := find(c.WM, windowManagers)
	if args == nil && c.WM != "none" {
		args = find("auto", windowManagers)
	}
	if args == nil {
		return nil
	}
	if usesOpenbox(c) {
		if p, err := openboxConfig(c.Frames); err != nil {
			log.Print("the menus of Openbox stay: ", err)
		} else {
			args = []string{"openbox", "--config-file", p}
		}
	}
	return &job{name: keeper.LastJob, mode: keeper.Ask, args: args, maxWait: 5 * time.Second}
}

// compositor is the command of the compositor. picom 13 does not start until a backend is chosen, and not
// every system has a config for it that does: without any, we choose.
func compositor(setting string) []string {
	args := find(setting, compositors)
	if (setting == "picom" || slices.Equal(args, []string{"picom"})) && !picomConfigured() {
		return []string{"picom", "--backend", "glx", "--vsync"}
	}
	return args
}

// picomConfigured reports whether picom would find a config file. Its choices are not ours to override.
func picomConfigured() bool {
	dirs := append([]string{conf.UserDir()}, filepath.SplitList(cmp.Or(os.Getenv("XDG_CONFIG_DIRS"), "/etc/xdg"))...)
	for _, d := range dirs {
		for _, name := range []string{"picom.conf", "picom/picom.conf", "compton.conf", "compton/compton.conf"} {
			if exists(filepath.Join(d, name)) {
				return true
			}
		}
	}
	home, _ := os.UserHomeDir()
	return exists(filepath.Join(home, ".compton.conf"))
}

// wanted lists the jobs for a config, without the window manager.
func (s *Session) wanted(c *Config) (list []*job) {
	const slow = time.Minute
	if args := compositor(c.Compositor); args != nil && (s.ours("compositor") || !s.composited()) {
		list = append(list, &job{name: "compositor", args: args, maxWait: slow})
	}
	return list
}

// download gets the models of what is on and has none yet. aura-get stops by itself when it is turned off.
func (s *Session) download(c *Config) {
	for part, on := range map[string]bool{speech.Listen: c.Listen, speech.Frieren: c.Frieren} {
		if on && !speech.Ready(part) {
			cmd := command([]string{program("aura-get"), part})
			if err := cmd.Start(); err != nil {
				log.Print("download: ", err)
				continue
			}
			go cmd.Wait()
		}
	}
}

func (s *Session) ours(name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.ContainsFunc(s.jobs, func(j *job) bool { return j.name == name })
}

// reload applies a changed config. The window manager stays, since programs may depend on it.
// The error of a bad line is returned after the good ones are applied, so that the caller hears of it.
func (s *Session) reload() error {
	_, req, err := s.load()
	s.applier.wait(req)
	conf.Reload(conf.ThemeUsers()...) // theme changed by hand too
	s.wallpaper()
	return err
}

func (s *Session) load() (*Config, *applyRequest, error) {
	s.setup.Lock()
	defer s.setup.Unlock()
	c, err := loadConfig()
	want := s.wanted(c)
	s.mu.Lock()
	s.cfg = c
	s.jobs = change(s.jobq, s.jobs, want, isWM)
	s.mu.Unlock()
	select {
	case s.changed <- struct{}{}:
	default:
	}
	s.apply(c)
	req := s.applier.submit(c.Keyboard, usesOpenbox(c) && s.ours("window manager"), c.Frames)
	if s.power != nil {
		if perr := s.power.reload(c.Power); perr != nil {
			log.Print("power: ", perr)
		}
	}
	return c, req, err
}

func (s *Session) close() {
	s.cancel()
	s.wall.stop()
	s.applier.stop()
	s.jobq.stop()
	if s.power != nil {
		s.power.stop()
	}
	closeX := func(x *ui.X) {
		if x != nil {
			x.Close()
		}
	}
	if s.keys != nil {
		closeX(s.keys.x)
	}
	if s.pointers != nil {
		closeX(s.pointers.x)
	}
	if s.idle != nil {
		closeX(s.idle.x)
	}
	if s.look != nil {
		closeX(s.look.x)
	}
	if s.battery != nil {
		close(s.battery)
		s.battery = nil
	}
	s.bus.Close()
	s.x.Close()
}

// autostart runs the commands of the config and the programs that ask for it.
func (s *Session) autostart() {
	run := func(args []string, dir string) {
		s.jobq.once(args, cmp.Or(dir, conf.Home()))
	}
	for _, line := range s.cfg.Autostart {
		run([]string{"/bin/sh", "-c", line}, "")
	}
	if !s.cfg.XDGAutostart {
		return
	}
	for _, a := range autostartApps() {
		if a.Terminal {
			a.Exec = append([]string{apps.Terminal, "-e"}, a.Exec...)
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

// wallpaper asks the worker to draw it in a short process of its own, so its memory does not stay.
func (s *Session) wallpaper() {
	s.wall.signal()
}
