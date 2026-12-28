package ui

import (
	"fmt"
	"log"
	"strings"

	"github.com/jezek/xgb/xproto"
)

var modifiers = map[string]uint16{"shift": xproto.ModMaskShift, "ctrl": xproto.ModMaskControl, "control": xproto.ModMaskControl,
	"alt": xproto.ModMask1, "super": xproto.ModMask4, "win": xproto.ModMask4}

var keyNames = map[string]uint32{"space": ' ', "return": KeyReturn, "enter": KeyReturn, "tab": KeyTab, "escape": KeyEscape,
	"home": KeyHome, "end": KeyEnd, "delete": KeyDelete, "up": KeyUp, "down": KeyDown, "left": KeyLeft, "right": KeyRight,
	"print": 0xff61, "menu": 0xff67, "volumeup": 0x1008ff13, "volumedown": 0x1008ff11, "mute": 0x1008ff12,
	"micmute": 0x1008ffb2, "brighter": 0x1008ff02, "darker": 0x1008ff03, "play": 0x1008ff14, "stop": 0x1008ff15,
	"previous": 0x1008ff16, "next": 0x1008ff17, "calculator": 0x1008ff1d, "mail": 0x1008ff19, "www": 0x1008ff2e,
	"display": 0x1008ff59, "tools": 0x1008ff81, "favorites": 0x1008ff30}

// ParseHotkey reads a combination such as super+space.
func ParseHotkey(s string) (mods uint16, sym uint32, err error) {
	parts := strings.Split(strings.ToLower(s), "+")
	for i, p := range parts {
		p = strings.TrimSpace(p)
		if m, ok := modifiers[p]; ok && i < len(parts)-1 {
			mods |= m
			continue
		}
		if i < len(parts)-1 {
			return 0, 0, fmt.Errorf("unknown modifier %q", p)
		}
		var n uint32
		switch _, e := fmt.Sscanf(p, "f%d", &n); {
		case keyNames[p] != 0:
			sym = keyNames[p]
		case e == nil && n >= 1 && n <= 24:
			sym = 0xffbd + n
		case len(p) == 1 && p[0] > ' ' && p[0] <= '~':
			sym = uint32(p[0])
		default:
			return 0, 0, fmt.Errorf("unknown key %q", p)
		}
	}
	if mods&^xproto.ModMaskShift == 0 && sym <= '~' {
		return 0, 0, fmt.Errorf("%q needs ctrl, alt or super, or it could not be typed any more", s)
	}
	return mods, sym, nil
}

// SetHotkey takes a combination, or none; a bad one leaves what was there.
func SetHotkey(to *string, v string) (err error) {
	if v != "none" {
		_, _, err = ParseHotkey(v)
	}
	if err == nil {
		*to = v
	}
	return err
}

// HotkeyName is the opposite of ParseHotkey, or "" for a key that has no name.
func HotkeyName(state uint16, sym uint32) string {
	name := ""
	for _, m := range []string{"super", "ctrl", "alt", "shift"} {
		if state&modifiers[m] != 0 {
			name += m + "+"
		}
	}
	switch {
	case sym >= 0xffbe && sym <= 0xffd5:
		return name + fmt.Sprintf("f%d", sym-0xffbd)
	case sym > ' ' && sym <= '~' && sym != '+':
		return name + strings.ToLower(string(rune(sym)))
	}
	best := ""
	for n, k := range keyNames {
		if k == sym && n != "enter" {
			best = name + n
		}
	}
	return best
}

// Code finds the key that types a symbol, or 0.
func (x *X) Code(sym uint32) xproto.Keycode {
	s := xproto.Setup(x.Conn)
	n := byte(s.MaxKeycode - s.MinKeycode + 1)
	r, err := xproto.GetKeyboardMapping(x.Conn, s.MinKeycode, n).Reply()
	if err != nil {
		return 0
	}
	per := int(r.KeysymsPerKeycode)
	for _, col := range []int{0, 2} { // the second layout has the Latin letters if the first one has none
		for i := range int(n) {
			if col < per && uint32(r.Keysyms[i*per+col]) == sym {
				return s.MinKeycode + xproto.Keycode(i)
			}
		}
	}
	return 0
}

// PlainSym is the symbol of a key without Shift, in the layout that has the Latin letters.
func (x *X) PlainSym(code xproto.Keycode) uint32 {
	r, err := xproto.GetKeyboardMapping(x.Conn, code, 1).Reply()
	if err != nil || len(r.Keysyms) == 0 {
		return 0
	}
	if s := r.Keysyms; s[0] > 0x7e && s[0] < 0xfe00 && len(s) > 2 && s[2] > 0 && s[2] <= 0x7e {
		return uint32(s[2])
	}
	return uint32(r.Keysyms[0])
}

// Grab makes a combination ours in all windows, whatever Caps Lock and Num Lock are.
func (x *X) Grab(mods uint16, code xproto.Keycode) error {
	if code == 0 {
		return fmt.Errorf("the keyboard has no such key")
	}
	for _, lock := range []uint16{0, xproto.ModMaskLock, xproto.ModMask2, xproto.ModMaskLock | xproto.ModMask2} {
		if xproto.GrabKeyChecked(x.Conn, true, x.Root, mods|lock, code, xproto.GrabModeAsync, xproto.GrabModeAsync).Check() != nil {
			return fmt.Errorf("another program already uses this key")
		}
	}
	return nil
}

func (x *X) UngrabAll() { xproto.UngrabKey(x.Conn, 0, x.Root, xproto.ModMaskAny) }

// Hotkey is the one combination that a program holds.
type Hotkey struct {
	Mods uint16
	Code xproto.Keycode
}

// Hold grabs name, such as super+v or none, in place of what was held. With back it works with Shift too.
func (h *Hotkey) Hold(x *X, name string, back bool) {
	var now Hotkey
	if name != "none" {
		mods, sym, _ := ParseHotkey(name)
		now = Hotkey{mods, x.Code(sym)}
	}
	if now == *h && now.Code != 0 {
		return // letting go for a moment would give the key to another program
	}
	x.UngrabAll()
	*h = now
	if name == "none" {
		return
	}
	if err := x.Grab(now.Mods, now.Code); err != nil {
		log.Printf("key %s: %v", name, err)
	}
	if back && now.Mods&xproto.ModMaskShift == 0 {
		if err := x.Grab(now.Mods|xproto.ModMaskShift, now.Code); err != nil {
			log.Printf("key shift+%s: %v", name, err)
		}
	}
	x.Sync()
}
