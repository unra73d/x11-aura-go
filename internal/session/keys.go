package session

import (
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/notice"
	"github.com/unra73d/x11-aura-go/internal/sound"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// The special keys of keyboards, and what they do.
var mediaKeys = map[uint32]string{
	0x1008ff11: ":volume-down",
	0x1008ff12: ":mute",
	0x1008ff13: ":volume-up",
	0x1008ffb2: ":mic-mute",
	0x1008ff02: ":brighter",
	0x1008ff03: ":darker",
	0x1008ff14: ":PlayPause",
	0x1008ff31: ":PlayPause",
	0x1008ff15: ":Stop",
	0x1008ff16: ":Previous",
	0x1008ff17: ":Next",
}

type hotkey struct {
	mods uint16
	sym  uint32
}

type code struct {
	mods uint16
	key  xproto.Keycode
}

// keyboard runs commands on hotkeys. It has its own connection, so a slow command never blocks the session.
type keyboard struct {
	x     *ui.X
	keys  map[hotkey]string
	codes map[code]string // the same, as the X server sees them
	set   chan map[hotkey]string

	tellLayout atomic.Bool
	layout     chan string // the newest one to show
}

func newKeyboard() (*keyboard, error) {
	x, err := ui.Open()
	if err != nil {
		return nil, err
	}
	ui.NewXkb(x.Conn) // without it only the changes of the layout are not seen
	return &keyboard{x: x, set: make(chan map[hotkey]string, 1), layout: make(chan string, 1)}, nil
}

// hotkeys are the keys of the config together with the special ones.
func (c *Config) hotkeys() map[hotkey]string {
	keys := map[hotkey]string{}
	if c.MediaKeys {
		for sym, cmd := range mediaKeys {
			keys[hotkey{0, sym}] = cmd
		}
	}
	for name, cmd := range c.Keys {
		mods, sym, _ := ui.ParseHotkey(name)
		if cmd == "none" {
			delete(keys, hotkey{mods, sym})
		} else {
			keys[hotkey{mods, sym}] = cmd
		}
	}
	return keys
}

func (k *keyboard) loop() {
	events := k.x.Events()
	go k.showLayouts()
	defer close(k.layout)
	var up xproto.KeyReleaseEvent
	for {
		select {
		case keys := <-k.set:
			if maps.Equal(keys, k.keys) {
				continue
			}
			k.keys = keys
			k.grab()
		case ev, ok := <-events:
			if !ok {
				return
			}
			switch e := ev.(type) {
			case xproto.KeyPressEvent:
				const mods = xproto.ModMaskShift | xproto.ModMaskControl | xproto.ModMask1 | xproto.ModMask4
				held := e.Detail == up.Detail && e.Time == up.Time // a key that is held is let go and pressed at once
				// Holding a key changes the volume further, but does not start a program many times.
				if cmd := k.codes[code{e.State & mods, e.Detail}]; cmd != "" && (!held || strings.HasPrefix(cmd, ":")) {
					go runKey(cmd)
				}
			case xproto.KeyReleaseEvent:
				up = e
			case ui.XkbEvent:
				k.layoutChanged(e)
			case xproto.MappingNotifyEvent:
				if e.Request != xproto.MappingPointer {
					k.grab()
				}
			}
		}
	}
}

func (k *keyboard) grab() {
	codes := map[code]string{}
	for h, cmd := range k.keys {
		if c := k.x.Code(h.sym); c != 0 {
			codes[code{h.mods, c}] = cmd
		}
	}
	// Letting go of a key for a moment would give it to the window manager.
	if maps.Equal(codes, k.codes) {
		return
	}
	k.x.UngrabAll()
	k.codes = codes
	for c, cmd := range codes {
		if err := k.x.Grab(c.mods, c.key); err != nil && !strings.HasPrefix(cmd, ":") {
			log.Printf("key for %s: %v", cmd, err)
		}
	}
	k.x.Sync()
}

func runKey(cmd string) {
	if !strings.HasPrefix(cmd, ":") {
		if err := apps.Start("", "/bin/sh", "-c", cmd); err != nil {
			log.Print(err)
		}
		return
	}
	var err error
	switch cmd {
	case ":volume-up":
		err = showVolume(func() error { return errors.Join(sound.Speaker.Mute(false), sound.Speaker.Change(+5)) })
	case ":volume-down":
		err = showVolume(func() error { return sound.Speaker.Change(-5) })
	case ":mute":
		err = showVolume(sound.Speaker.ToggleMute)
	case ":mic-mute":
		err = micMute()
	case ":brighter":
		err = brightness(+1)
	case ":darker":
		err = brightness(-1)
	default:
		if err = player(cmd[1:]); errors.Is(err, errNoPlayer) {
			err = nil // the key has nothing to do
		}
	}
	if err != nil {
		log.Printf("key %s: %v", cmd[1:], err)
	}
}

// --- volume ---

// showVolume makes a change and shows the result.
func showVolume(change func() error) error {
	if err := change(); err != nil {
		return err
	}
	l, err := sound.Speaker.Volume()
	switch {
	case err != nil:
		return err
	case l.Muted:
		showLevel("Volume", "Muted", "audio-volume-muted", 0)
	default:
		showLevel("Volume", fmt.Sprintf("%d%%", l.Percent), "audio-volume-high", l.Percent)
	}
	return nil
}

func micMute() error {
	if err := sound.Microphone.ToggleMute(); err != nil {
		return err
	}
	l, err := sound.Microphone.Volume()
	switch {
	case err != nil:
		return err
	case l.Muted:
		showLevel("Microphone", "Off", "microphone-sensitivity-muted", -1)
	default:
		showLevel("Microphone", "On", "microphone-sensitivity-high", -1)
	}
	return nil
}

// --- brightness ---

func readNumber(path string) (int, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(strings.TrimSpace(string(b)))
}

// brighterBy is the next step of a backlight. The steps are smaller in the dark, where the eye sees more.
func brighterBy(now, top, dir int) int {
	step := max(1, top/20)
	if now < top/10 || now == top/10 && dir < 0 {
		step = max(1, top/100)
	}
	return max(max(1, top/100), min(top, now+dir*step)) // never quite dark
}

func brightness(dir int) error {
	pct, err := setBrightness(func(now, top int) int { return brighterBy(now, top, dir) })
	if err == nil {
		showLevel("Brightness", fmt.Sprintf("%d%%", pct), "display-brightness", pct)
	}
	return err
}

// Brightness reads the backlight, in percent.
func Brightness() (int, error) {
	_, now, top, err := backlight()
	if err != nil {
		return 0, err
	}
	return (now*100 + top/2) / top, nil
}

// SetBrightness sets the backlight. It never turns the screen quite dark.
func SetBrightness(percent int) error {
	_, err := setBrightness(func(_, top int) int { return max(max(1, top/100), min(top, (percent*top+50)/100)) })
	return err
}

func backlight() (name string, now, top int, err error) {
	dirs, _ := filepath.Glob("/sys/class/backlight/*")
	if len(dirs) == 0 {
		return "", 0, 0, fmt.Errorf("this screen has no backlight")
	}
	if now, err = readNumber(filepath.Join(dirs[0], "brightness")); err != nil {
		return "", 0, 0, err
	}
	if top, err = readNumber(filepath.Join(dirs[0], "max_brightness")); err != nil || top < 1 {
		return "", 0, 0, fmt.Errorf("max_brightness: %v", err)
	}
	return filepath.Base(dirs[0]), now, top, nil
}

func setBrightness(to func(now, top int) int) (percent int, err error) {
	name, now, top, err := backlight()
	if err != nil {
		return 0, err
	}
	next := to(now, top)
	bus, err := dbus.ConnectSystemBus()
	if err != nil {
		return 0, err
	}
	defer bus.Close()
	// logind lets the user of the screen do it without root.
	if err := bus.Object(loginName, "/org/freedesktop/login1/session/auto").Call(
		"org.freedesktop.login1.Session.SetBrightness", 0, "backlight", name, uint32(next)).Err; err != nil {
		return 0, err
	}
	return next * 100 / top, nil
}

// --- players ---

var errNoPlayer = errors.New("no music player runs")

// Player sends PlayPause, Next, Previous or Stop to the music player.
func Player(method string) error { return player(method) }

// player sends a command to the music player: to the one that plays, or else to the first one.
func player(method string) error {
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		return err
	}
	defer bus.Close()
	const face = "org.mpris.MediaPlayer2.Player"
	var names []string
	if err := bus.BusObject().Call("org.freedesktop.DBus.ListNames", 0).Store(&names); err != nil {
		return err
	}
	names = slices.DeleteFunc(names, func(n string) bool { return !strings.HasPrefix(n, "org.mpris.MediaPlayer2.") })
	if len(names) == 0 {
		return errNoPlayer
	}
	slices.Sort(names)
	best := names[0]
	for _, n := range names {
		if v, err := bus.Object(n, "/org/mpris/MediaPlayer2").GetProperty(face + ".PlaybackStatus"); err == nil && v.Value() == "Playing" {
			best = n
			break
		}
	}
	return bus.Object(best, "/org/mpris/MediaPlayer2").Call(face+"."+method, 0).Err
}

// --- notifications of our own ---

// The level notification replaces itself, so that a held key does not fill the screen.
var levelID = make(chan uint32, 1)

func init() { levelID <- 0 }

func showLevel(title, text, icon string, pct int) {
	hints := map[string]dbus.Variant{}
	if pct >= 0 {
		hints["value"] = dbus.MakeVariant(int32(pct))
	}
	showNote(title, text, icon, hints, 1500*time.Millisecond)
}

func showNote(title, text, icon string, hints map[string]dbus.Variant, stay time.Duration) {
	if hints == nil {
		hints = map[string]dbus.Variant{}
	}
	hints["urgency"], hints["transient"] = dbus.MakeVariant(byte(1)), dbus.MakeVariant(true)
	id := <-levelID
	id, _ = notice.Show(notice.Note{ID: id, Title: title, Body: text, Icon: icon, Hints: hints, Timeout: stay})
	levelID <- id
}
