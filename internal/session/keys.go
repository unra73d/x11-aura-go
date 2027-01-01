package session

import (
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	kb "github.com/unra73d/x11-aura-go/internal/keyboard"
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
	x        *ui.X
	xkb      *ui.Xkb
	keys     map[hotkey]string
	codes    map[code]string // the same, as the X server sees them
	set      chan map[hotkey]string
	power    *powerWorker
	settings atomic.Pointer[kb.Settings] // for the main hotkey and the layout names

	tellLayout atomic.Bool
	layout     chan string // the newest one to show

	mainPressed atomic.Int32  // main hotkey presses waiting for the worker
	mainWake    chan struct{} // wakes the worker
	changed     chan int      // groups of key-switched layouts waiting for the worker
}

const mainLayoutKey = ":main-layout"

func newKeyboard() (*keyboard, error) {
	x, err := ui.Open()
	if err != nil {
		return nil, err
	}
	xkb, err := ui.NewXkb(x.Conn)
	if err != nil {
		log.Print("keyboard layout: ", err) // without it only the changes of the layout are not seen
	}
	return &keyboard{x: x, xkb: xkb, set: make(chan map[hotkey]string, 1), layout: make(chan string, 1),
		mainWake: make(chan struct{}, 1), changed: make(chan int, 1)}, nil
}

// hotkeys are the keys of the config together with the special ones.
func (c *Config) hotkeys() map[hotkey]string {
	keys := map[hotkey]string{}
	if c.MediaKeys {
		for sym, cmd := range mediaKeys {
			keys[hotkey{0, sym}] = cmd
		}
	}
	if c.Keyboard.MainCount() > 0 && c.Keyboard.Hotkey() != kb.None {
		if mods, sym, err := ui.ParseHotkey(c.Keyboard.Hotkey()); err == nil {
			keys[hotkey{mods, sym}] = mainLayoutKey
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
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() { defer close(stopped); k.layoutWorker(done) }()
	defer func() {
		close(done)
		<-stopped
		close(k.layout)
	}()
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
				if cmd := k.codes[code{e.State & mods, e.Detail}]; cmd != "" {
					switch {
					case cmd == mainLayoutKey:
						if !held {
							k.pressMain()
						}
					case !held || strings.HasPrefix(cmd, ":"):
						go runKey(k.power, cmd)
					}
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

func runKey(pw *powerWorker, cmd string) {
	if !strings.HasPrefix(cmd, ":") {
		if err := apps.Start("", "/bin/sh", "-c", cmd); err != nil {
			log.Print(err)
		}
		return
	}
	var err error
	switch cmd {
	case ":volume-up":
		var l sound.Level
		l, err = pw.volumeStep(volumeStep)
		err = showVolume(l, err)
	case ":volume-down":
		var l sound.Level
		l, err = pw.volumeStep(-volumeStep)
		err = showVolume(l, err)
	case ":mute":
		var l sound.Level
		l, err = pw.muteToggle()
		err = showVolume(l, err)
	case ":mic-mute":
		err = micMute()
	case ":brighter":
		err = brightness(pw, +1)
	case ":darker":
		err = brightness(pw, -1)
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

// showVolume shows the result of a change.
func showVolume(l sound.Level, err error) error {
	if err != nil {
		return err
	}
	switch {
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

func brightness(pw *powerWorker, dir int) error {
	pct, err := pw.brightnessStep(dir)
	if err == nil {
		showLevel("Brightness", fmt.Sprintf("%d%%", pct), "display-brightness", pct)
	}
	return err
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
