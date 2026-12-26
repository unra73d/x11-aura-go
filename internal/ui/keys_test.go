package ui

import (
	"testing"

	"github.com/jezek/xgb/xproto"
)

func TestRune(t *testing.T) {
	for sym, want := range map[uint32]rune{'a': 'a', 0x6c6: 'ф', 0x6e6: 'Ф', 0x6a6: 'і', 0x6a7: 'ї', 0x6a4: 'є',
		0x6ad: 'ґ', 0x6a1: 'ђ', 0x6a8: 'ј', 0x6b0: '№', 0x6bf: 'Џ', 0x1f8: 'ř', 0x1b3: 'ł', 0x1000491: 'ґ', KeyReturn: 0, 0: 0, 0xe9: 'é'} {
		if got := Rune(sym); got != want {
			t.Errorf("Rune(%#x) = %q, want %q", sym, got, want)
		}
	}
}

func TestPick(t *testing.T) {
	key := []uint32{'a', 'A', 0x6c6, 0x6e6}
	ghe := []uint32{'u', 'U', 0x6c7, 0x6e7, 0x6ad, 0x6bd}
	pad := []uint32{0xff9c, 0xffb1}
	for _, c := range []struct {
		syms   []uint32
		second bool
		state  uint16
		want   uint32
	}{
		{key, false, 0, 'a'},
		{key, false, xproto.ModMaskShift, 'A'},
		{key, false, xproto.ModMaskLock, 'A'},
		{key, false, xproto.ModMaskLock | xproto.ModMaskShift, 'a'},
		{key, true, 0, 0x6c6},
		{key, true, xproto.ModMaskLock, 0x6e6},
		{ghe, true, 0, 0x6c7},
		{ghe, true, xproto.ModMask5, 0x6ad},
		{ghe, true, xproto.ModMask5 | xproto.ModMaskShift, 0x6bd},
		{pad, false, 0, 0xff9c},
		{pad, true, xproto.ModMask2, 0xffb1},
		{[]uint32{'1', '!'}, false, xproto.ModMaskLock, '1'},
		{nil, false, 0, 0},
	} {
		if got := pick(c.syms, c.second, c.state); got != c.want {
			t.Errorf("pick(%v, %v, %#x) = %#x, want %#x", c.syms, c.second, c.state, got, c.want)
		}
	}
}
