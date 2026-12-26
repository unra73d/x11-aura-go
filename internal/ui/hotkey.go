package ui

import (
	"fmt"
	"strings"

	"github.com/jezek/xgb/xproto"
)

var modifiers = map[string]uint16{"shift": xproto.ModMaskShift, "ctrl": xproto.ModMaskControl, "control": xproto.ModMaskControl,
	"alt": xproto.ModMask1, "super": xproto.ModMask4, "win": xproto.ModMask4}

var keyNames = map[string]uint32{"space": ' ', "return": KeyReturn, "enter": KeyReturn, "tab": KeyTab, "escape": KeyEscape,
	"home": KeyHome, "end": KeyEnd, "delete": KeyDelete, "up": KeyUp, "down": KeyDown, "left": KeyLeft, "right": KeyRight,
	"print": 0xff61, "menu": 0xff67}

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
	for _, n := range []string{"space", "return", "tab", "escape", "home", "end", "delete", "up", "down", "left", "right", "print", "menu"} {
		if keyNames[n] == sym {
			return name + n
		}
	}
	return ""
}

// Grab makes a combination ours in all windows, whatever Caps Lock and Num Lock are.
func (x *X) Grab(mods uint16, sym uint32) error {
	s := xproto.Setup(x.Conn)
	n := byte(s.MaxKeycode - s.MinKeycode + 1)
	r, err := xproto.GetKeyboardMapping(x.Conn, s.MinKeycode, n).Reply()
	if err != nil {
		return err
	}
	per := int(r.KeysymsPerKeycode)
	for i := range int(n) {
		if uint32(r.Keysyms[i*per]) != sym {
			continue
		}
		code := s.MinKeycode + xproto.Keycode(i)
		for _, lock := range []uint16{0, xproto.ModMaskLock, xproto.ModMask2, xproto.ModMaskLock | xproto.ModMask2} {
			if xproto.GrabKeyChecked(x.Conn, true, x.Root, mods|lock, code,
				xproto.GrabModeAsync, xproto.GrabModeAsync).Check() != nil {
				return fmt.Errorf("another program already uses this key")
			}
		}
		return nil
	}
	return fmt.Errorf("the keyboard has no such key")
}

func (x *X) UngrabAll() { xproto.UngrabKey(x.Conn, 0, x.Root, xproto.ModMaskAny) }
