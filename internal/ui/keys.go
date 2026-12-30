package ui

import (
	"unicode"

	"github.com/jezek/xgb/xproto"
	"golang.org/x/text/encoding/charmap"
)

const (
	KeyBackspace = 0xff08
	KeyTab       = 0xff09
	KeyReturn    = 0xff0d
	KeyEscape    = 0xff1b
	KeyHome      = 0xff50
	KeyLeft      = 0xff51
	KeyUp        = 0xff52
	KeyRight     = 0xff53
	KeyDown      = 0xff54
	KeyPageUp    = 0xff55
	KeyPageDown  = 0xff56
	KeyEnd       = 0xff57
	KeyDelete    = 0xffff
	KeyPrint     = 0xff61
	KeyCapsLock  = 0xffe5

	keyLeftTab = 0xfe20
	keySysReq  = 0xff15
	keyKPEnter = 0xff8d
	keyKP0     = 0xffb0
)

// DoubleClick is the longest time between the two clicks of a double click, in milliseconds.
const DoubleClick = 400

// IsModifier tells that the keysym is of Shift and the like, which is pressed with another key.
func IsModifier(sym uint32) bool {
	return sym >= 0xffe1 && sym <= 0xffee || sym >= 0xfe00 && sym < 0xff00
}

// Key is a key press.
type Key struct {
	Sym   uint32 // with Shift and the active layout applied
	Text  rune   // what it types, or 0
	Other rune   // what it would type in the other one of two layouts
	Ctrl  bool
	Shift bool
	Code  xproto.Keycode
}

// Rune is the character of a keysym, or 0.
func Rune(sym uint32) rune {
	switch {
	case sym >= 0x20 && sym <= 0x7e, sym >= 0xa0 && sym <= 0xff:
		return rune(sym)
	case sym >= 0x1a1 && sym <= 0x1ff: // Czech, Polish and others
		return charmap.ISO8859_2.DecodeByte(byte(sym))
	case sym >= 0x6a1 && sym <= 0x6ff: // Cyrillic
		if sym < 0x6c0 {
			return []rune("ђѓёєѕіїјљњћќґўџ№ЂЃЁЄЅІЇЈЉЊЋЌҐЎЏ")[sym-0x6a1]
		}
		return charmap.KOI8U.DecodeByte(byte(sym))
	case sym == 0x20ac:
		return '€'
	case sym > 0x1000100 && sym <= 0x110ffff:
		return rune(sym - 0x1000000)
	}
	return 0
}

// Key translates a key press with the layout, Shift, Caps Lock, Num Lock and AltGr.
// The core keyboard map holds two layouts, so a third one types like the first.
func (x *X) Key(e xproto.KeyPressEvent) Key {
	k := Key{Code: e.Detail, Ctrl: e.State&xproto.ModMaskControl != 0, Shift: e.State&xproto.ModMaskShift != 0}
	r, err := xproto.GetKeyboardMapping(x.Conn, e.Detail, 1).Reply()
	if err != nil {
		return k
	}
	syms := make([]uint32, len(r.Keysyms))
	for i, s := range r.Keysyms {
		syms[i] = uint32(s)
	}
	second := e.State>>13&3 == 1
	k.Sym = pick(syms, second, e.State)
	k.Other = Rune(pick(syms, !second, e.State))
	switch {
	case k.Sym == keyKPEnter:
		k.Sym = KeyReturn
	case k.Sym == keyLeftTab:
		k.Sym = KeyTab
	case k.Sym == keySysReq: // the Print key with Shift
		k.Sym = KeyPrint
	case k.Sym >= keyKP0 && k.Sym <= keyKP0+9:
		k.Sym = '0' + k.Sym - keyKP0
		k.Other = rune(k.Sym)
	}
	if !k.Ctrl && e.State&(xproto.ModMask1|xproto.ModMask4) == 0 {
		k.Text = Rune(k.Sym)
	}
	return k
}

// pick chooses a keysym from the row of a key: two for each of two layouts, then the same with AltGr.
func pick(syms []uint32, second bool, state uint16) uint32 {
	at := func(i int) uint32 {
		if i < len(syms) {
			return syms[i]
		}
		return 0
	}
	base := 0
	if second && at(2) != 0 {
		base = 2
	}
	if state&xproto.ModMask5 != 0 {
		switch {
		case at(base+4) != 0:
			base += 4
		case second && at(4) != 0: // the first layout has nothing with AltGr
			base = 4
		}
	}
	shift := state&xproto.ModMaskShift != 0
	plain, upper := at(base), at(base+1)
	if upper >= keyKP0 && upper <= keyKP0+9 {
		shift = shift != (state&xproto.ModMask2 != 0)
	} else if lower := Rune(plain); lower != 0 && Rune(upper) != lower && unicode.IsLetter(lower) {
		shift = shift != (state&xproto.ModMaskLock != 0)
	}
	if shift && upper != 0 {
		return upper
	}
	return plain
}
