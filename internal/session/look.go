package session

import (
	"bytes"
	"cmp"
	"encoding/binary"
	"errors"
	"log"
	"slices"
	"sync"

	"github.com/godbus/dbus/v5"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// look tells other programs which theme to use: GTK through XSETTINGS, and
// browsers and new GTK programs through the settings portal.
type look struct {
	x   *ui.X
	win xproto.Window
	n   uint32
	bus *dbus.Conn
	app *appearance
}

func newLook(bus *dbus.Conn) (*look, error) {
	x, err := ui.Open()
	if err != nil {
		return nil, err
	}
	l := &look{x: x, bus: bus, app: &appearance{}}
	l.win, _ = x.Window("aura-session", true, 0)
	if !x.Claim("_XSETTINGS_S0", l.win) {
		x.Close()
		return nil, errors.New("another program already manages the GTK settings")
	}
	if err := bus.Export(l.app, portalPath, portalFace); err != nil {
		log.Print("appearance portal: ", err)
	}
	if r, err := bus.RequestName("org.freedesktop.impl.portal.desktop.aura", dbus.NameFlagDoNotQueue); err != nil {
		log.Print("appearance portal: ", err)
	} else if r != dbus.RequestNameReplyPrimaryOwner {
		log.Print("another program already provides the appearance portal")
	}
	go func() {
		for range x.Events() { // nothing to do, but they must be read
		}
	}()
	return l, nil
}

func (l *look) set(c *Config) {
	t, err := conf.LoadTheme()
	if err != nil {
		log.Print("theme: ", err) // what could be read is used
	}
	s := map[string]any{
		"Net/IconThemeName":              cmp.Or(t.IconTheme, "hicolor"),
		"Gtk/ApplicationPreferDarkTheme": int32(0),
		"Xft/Antialias":                  int32(1),
		"Xft/Hinting":                    int32(1),
		"Xft/HintStyle":                  "hintslight",
		"Xft/RGBA":                       "none",
	}
	if c.Dark {
		s["Gtk/ApplicationPreferDarkTheme"] = int32(1)
	}
	if name := cmp.Or(c.GTKTheme, map[bool]string{true: "Adwaita-dark", false: "Adwaita"}[c.Dark]); name != "" {
		s["Net/ThemeName"] = name
	}
	if c.GTKFont != "" {
		s["Gtk/FontName"] = c.GTKFont
	}
	if c.DPI > 0 {
		s["Xft/DPI"] = int32(c.DPI * 1024)
	}
	l.n++
	b := xsettings(l.n, s)
	atom := l.x.Atom("_XSETTINGS_SETTINGS")
	xproto.ChangeProperty(l.x.Conn, xproto.PropModeReplace, l.win, atom, atom, 8, uint32(len(b)), b)
	if l.n == 1 { // tell the programs that already run
		ev := xproto.ClientMessageEvent{Format: 32, Window: l.x.Root, Type: l.x.Atom("MANAGER"),
			Data: xproto.ClientMessageDataUnionData32New([]uint32{0, uint32(l.x.Atom("_XSETTINGS_S0")), uint32(l.win), 0, 0})}
		xproto.SendEvent(l.x.Conn, false, l.x.Root, xproto.EventMaskStructureNotify, string(ev.Bytes()))
	}
	l.x.Sync()
	if l.app.set(c.Dark, t) || l.n == 1 {
		for k, v := range l.app.all() {
			l.bus.Emit(portalPath, portalFace+".SettingChanged", appearanceSpace, k, v)
		}
	}
}

// xsettings encodes the settings as the XSETTINGS specification says.
func xsettings(serial uint32, s map[string]any) []byte {
	var b bytes.Buffer
	w := func(v any) { binary.Write(&b, binary.LittleEndian, v) }
	pad := func() {
		for b.Len()%4 != 0 {
			b.WriteByte(0)
		}
	}
	w([4]byte{0}) // the byte order: little
	w(serial)
	w(uint32(len(s)))
	keys := make([]string, 0, len(s))
	for k := range s {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		typ := byte(0)
		text, isText := s[k].(string)
		if isText {
			typ = 1
		}
		w([2]byte{typ, 0})
		w(uint16(len(k)))
		b.WriteString(k)
		pad()
		w(serial)
		if isText {
			w(uint32(len(text)))
			b.WriteString(text)
			pad()
		} else {
			w(s[k])
		}
	}
	return b.Bytes()
}

// --- the portal ---

const (
	portalPath      = dbus.ObjectPath("/org/freedesktop/portal/desktop")
	portalFace      = "org.freedesktop.impl.portal.Settings"
	appearanceSpace = "org.freedesktop.appearance"
)

type accent struct{ R, G, B float64 }

// appearance answers the questions of xdg-desktop-portal.
type appearance struct {
	mu     sync.Mutex
	dark   bool
	accent accent
}

// set reports whether something has changed.
func (a *appearance) set(dark bool, t conf.Theme) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	c := accent{float64(t.Accent.R) / 255, float64(t.Accent.G) / 255, float64(t.Accent.B) / 255}
	changed := a.dark != dark || a.accent != c
	a.dark, a.accent = dark, c
	return changed
}

func (a *appearance) all() map[string]dbus.Variant {
	a.mu.Lock()
	defer a.mu.Unlock()
	scheme := uint32(2) // light
	if a.dark {
		scheme = 1
	}
	return map[string]dbus.Variant{"color-scheme": dbus.MakeVariant(scheme), "accent-color": dbus.MakeVariant(a.accent)}
}

func (a *appearance) ReadAll(spaces []string) (map[string]map[string]dbus.Variant, *dbus.Error) {
	r := map[string]map[string]dbus.Variant{}
	for _, s := range spaces {
		if s == "" || s == appearanceSpace || s == "org.freedesktop.*" || s == "*" {
			r[appearanceSpace] = a.all()
		}
	}
	if len(spaces) == 0 {
		r[appearanceSpace] = a.all()
	}
	return r, nil
}

func (a *appearance) Read(space, key string) (dbus.Variant, *dbus.Error) {
	if v, ok := a.all()[key]; ok && space == appearanceSpace {
		return v, nil
	}
	return dbus.Variant{}, dbus.NewError("org.freedesktop.portal.Error.NotFound", []any{"no such setting"})
}
