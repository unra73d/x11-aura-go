package main

import (
	"bytes"
	"errors"
	"fmt"
	"math/bits"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
)

// xgb has no XKEYBOARD or XInput support, so the few requests needed are
// encoded here.

type ext struct {
	c  *xgb.Conn
	op byte
}

func (e ext) send(minor byte, reply bool, body ...byte) ([]byte, error) {
	buf := append([]byte{e.op, minor, 0, 0}, body...)
	xgb.Put16(buf[2:], uint16(len(buf)/4))
	ck := e.c.NewCookie(true, reply)
	e.c.NewRequest(buf, ck)
	if !reply {
		return nil, ck.Check()
	}
	return ck.Reply()
}

// keyEvent is sent when a modifier key changes the keyboard state.
type keyEvent struct {
	code xproto.Keycode
	down bool
}

func (keyEvent) Bytes() []byte  { return nil }
func (keyEvent) String() string { return "keyEvent" }

type keySpot struct {
	code  xproto.Keycode
	group byte
	shift bool
}

type Keys struct {
	c       *xgb.Conn
	root    xproto.Window
	xkb, xi ext
	min     xproto.Keycode
	per     int
	syms    []xproto.Keysym
	spots   [4]map[xproto.Keysym]keySpot // by keyboard layout
	mods    []xproto.Keycode
	shift   xproto.Keycode
	spare   xproto.Keycode
	shared  byte // the keyboard whose layouts were copied
}

func newKeys(c *xgb.Conn) (*Keys, error) {
	k := &Keys{c: c, root: xproto.Setup(c).DefaultScreen(c).Root}
	if err := xtest.Init(c); err != nil {
		return nil, err
	}
	for name, e := range map[string]*ext{"XKEYBOARD": &k.xkb, "XInputExtension": &k.xi} {
		r, err := xproto.QueryExtension(c, uint16(len(name)), name).Reply()
		if err != nil {
			return nil, err
		}
		if !r.Present {
			return nil, errors.New("no " + name + " extension")
		}
		*e = ext{c, r.MajorOpcode}
		if name == "XKEYBOARD" {
			xgb.NewEventFuncs[int(r.FirstEvent)] = func(b []byte) xgb.Event {
				return keyEvent{xproto.Keycode(b[28]), b[29] == xproto.KeyPress}
			}
		}
	}
	if _, err := k.xkb.send(0, true, 1, 0, 0, 0); err != nil { // UseExtension 1.0
		return nil, err
	}
	const stateNotify, modifierBase = 1 << 2, 1 << 1
	if _, err := k.xkb.send(1, false, 0, 1, stateNotify, 0,
		0, 0, 0, 0, 0, 0, 0, 0, modifierBase, 0, modifierBase, 0); err != nil {
		return nil, err
	}
	return k, k.readMap()
}

// readMap learns which key types which character in every layout.
func (k *Keys) readMap() error {
	s := xproto.Setup(k.c)
	k.min = s.MinKeycode
	n := int(s.MaxKeycode) - int(s.MinKeycode) + 1
	r, err := xproto.GetKeyboardMapping(k.c, k.min, byte(n)).Reply()
	if err != nil {
		return err
	}
	m, err := xproto.GetModifierMapping(k.c).Reply()
	if err != nil {
		return err
	}
	k.per, k.syms = int(r.KeysymsPerKeycode), r.Keysyms
	k.mods, k.shift, k.spare = nil, 0, 0
	isMod := map[xproto.Keycode]bool{}
	for i, code := range m.Keycodes {
		if code == 0 {
			continue
		}
		isMod[code] = true
		if i < int(m.KeycodesPerModifier) && k.shift == 0 {
			k.shift = code
		}
		k.mods = append(k.mods, code)
	}
	for g := range k.spots {
		k.spots[g] = map[xproto.Keysym]keySpot{}
	}
	for i := range n {
		row := k.syms[i*k.per : (i+1)*k.per]
		code := k.min + xproto.Keycode(i)
		empty := true
		for lvl, sym := range row {
			if sym == 0 {
				continue
			}
			empty = false
			if lvl >= 4 || isMod[code] {
				continue
			}
			g := lvl / 2
			if _, ok := k.spots[g][sym]; !ok {
				k.spots[g][sym] = keySpot{code, byte(g), lvl%2 == 1}
			}
		}
		if empty {
			k.spare = code
		}
	}
	return nil
}

func (k *Keys) codesOf(sym xproto.Keysym) (codes []xproto.Keycode) {
	for i := range len(k.syms) / k.per {
		if k.syms[i*k.per] == sym {
			codes = append(codes, k.min+xproto.Keycode(i))
		}
	}
	return
}

// heldOn finds the physical keyboard on which the key is down. Typing goes
// through a separate virtual keyboard, so it does not disturb this state.
func (k *Keys) heldOn(code xproto.Keycode) (dev byte, ok bool) {
	b, err := k.xi.send(2, true) // ListInputDevices
	if err != nil || len(b) < 32 {
		return 0, false
	}
	for i := range int(b[8]) {
		p := 32 + 8*i
		if p+8 > len(b) {
			break
		}
		if use := b[p+6]; use != 3 { // extension keyboard
			continue
		}
		if m := k.state(b[p+4]); m[code/8]&(1<<(code%8)) != 0 {
			return b[p+4], true
		}
	}
	return 0, false
}

// shareLayouts gives the virtual keyboard, which typing goes through, the
// layouts of a real one. X sets it up with a single default layout.
func (k *Keys) shareLayouts(from byte) error {
	if k.shared == from {
		return nil
	}
	r, err := k.xi.send(2, true) // ListInputDevices
	if err != nil || len(r) < 32 {
		return errors.New("cannot list the keyboards")
	}
	n := int(r[8])
	classes := 0
	for i := range n {
		classes += int(r[32+8*i+5])
	}
	p := 32 + 8*n
	for ; classes > 0 && p+1 < len(r); classes-- {
		p += int(r[p+1])
	}
	for i := range n { // the names follow, each after its length
		if p >= len(r) || p+1+int(r[p]) > len(r) {
			break
		}
		name := string(r[p+1 : p+1+int(r[p])])
		p += 1 + int(r[p])
		id := r[32+8*i+4]
		if !strings.HasSuffix(name, "XTEST keyboard") || id == from {
			continue
		}
		display := os.Getenv("DISPLAY")
		m, err := exec.Command("xkbcomp", "-w0", "-i", strconv.Itoa(int(from)), display, "-").Output()
		if err != nil {
			return fmt.Errorf("cannot read the keyboard layouts: %w", err)
		}
		cmd := exec.Command("xkbcomp", "-w0", "-i", strconv.Itoa(int(id)), "-", display)
		cmd.Stdin = bytes.NewReader(m)
		if out, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("cannot set the keyboard layouts: %w: %s", err, out)
		}
	}
	k.shared = from
	return nil
}

func (k *Keys) state(dev byte) (keys [32]byte) {
	b, err := k.xi.send(30, true, dev, 0, 0, 0) // QueryDeviceState
	if err != nil || len(b) < 32 {
		return
	}
	for p, i := 32, 0; i < int(b[8]) && p+2 <= len(b) && b[p+1] > 0; i++ {
		if b[p] == 0 && p+36 <= len(b) { // key class
			copy(keys[:], b[p+4:p+36])
			return
		}
		p += int(b[p+1])
	}
	return
}

// hold reports whether the key is down on the device, and whether it is the
// only one.
func (k *Keys) hold(dev byte, code xproto.Keycode) (down, alone bool) {
	s := k.state(dev)
	n := 0
	for _, b := range s {
		n += bits.OnesCount8(b)
	}
	down = s[code/8]&(1<<(code%8)) != 0
	return down, down && n == 1
}

func (k *Keys) group() (group, locked byte) {
	b, err := k.xkb.send(4, true, 0, 1, 0, 0) // GetState
	if err != nil || len(b) < 16 {
		return 0, 0
	}
	return b[12] & 3, b[11]
}

func (k *Keys) lockGroup(g byte) {
	k.xkb.send(5, false, 0, 1, 0, 0, 1, g, 0, 0, 0, 0, 0, 0)
}

func (k *Keys) lockCaps(on bool) {
	v := byte(0)
	if on {
		v = xproto.ModMaskLock
	}
	k.xkb.send(5, false, 0, 1, xproto.ModMaskLock, v, 0, 0, 0, 0, 0, 0, 0, 0)
}

func (k *Keys) fake(typ byte, code xproto.Keycode) {
	xtest.FakeInput(k.c, typ, byte(code), 0, k.root, 0, 0, 0)
}

func (k *Keys) tap(code xproto.Keycode, shift bool) {
	if shift {
		k.fake(xproto.KeyPress, k.shift)
	}
	k.fake(xproto.KeyPress, code)
	k.fake(xproto.KeyRelease, code)
	if shift {
		k.fake(xproto.KeyRelease, k.shift)
	}
}

func symOf(r rune) xproto.Keysym {
	if r >= 0x20 && r <= 0x7e || r >= 0xa0 && r <= 0xff {
		return xproto.Keysym(r)
	}
	if s, ok := cyrillic[r]; ok {
		return s
	}
	return xproto.Keysym(0x01000000 + uint32(r))
}

// cyrillic maps letters to the old keysyms that keyboard layouts use.
var cyrillic = func() map[rune]xproto.Keysym {
	m := map[rune]xproto.Keysym{
		'і': 0x6a6, 'І': 0x6b6, 'ї': 0x6a7, 'Ї': 0x6b7, 'є': 0x6a4, 'Є': 0x6b4,
		'ґ': 0x6ad, 'Ґ': 0x6bd, 'ё': 0x6a3, 'Ё': 0x6b3, '№': 0x6b0,
	}
	for i, r := range []rune("юабцдефгхийклмнопярстужвьызшэщчъ") {
		m[r] = xproto.Keysym(0x6c0 + i)
		m[r-32] = xproto.Keysym(0x6e0 + i)
	}
	return m
}()

// typeText deletes the last back characters and types s into the focused
// window, as if on a keyboard.
func (k *Keys) typeText(back int, s string) error {
	if back == 0 && s == "" {
		return nil
	}
	if err := k.readMap(); err != nil { // the layouts may have changed
		return err
	}
	// Held modifiers would turn the letters into shortcuts.
	q, err := xproto.QueryKeymap(k.c).Reply()
	if err != nil {
		return err
	}
	for _, code := range k.mods {
		if q.Keys[code/8]&(1<<(code%8)) != 0 {
			k.fake(xproto.KeyRelease, code)
		}
	}
	start, locked := k.group()
	if locked&xproto.ModMaskLock != 0 {
		k.lockCaps(false)
		defer k.lockCaps(true)
	}
	cur := start
	k.lockGroup(cur) // every keyboard has its own state, so line them up
	defer func() { k.lockGroup(start) }()
	if codes := k.codesOf(0xff08); len(codes) > 0 { // BackSpace
		for range back {
			k.tap(codes[0], false)
		}
	}
	missed := 0
	for _, r := range s {
		sym := symOf(r)
		spot, ok := k.spots[cur][sym]
		for g := byte(0); !ok && g < 4; g++ {
			spot, ok = k.spots[g][sym]
		}
		if !ok {
			if k.spare == 0 {
				missed++
				continue
			}
			k.typeSpare(sym)
			continue
		}
		if spot.group != cur {
			cur = spot.group
			k.lockGroup(cur)
		}
		k.tap(spot.code, spot.shift)
	}
	_, err = xproto.GetInputFocus(k.c).Reply() // wait until all is sent
	if err == nil && missed > 0 {
		err = fmt.Errorf("%d characters are on no key", missed)
	}
	return err
}

// typeSpare types a character that no layout has, by giving it an unused key
// for a moment.
func (k *Keys) typeSpare(sym xproto.Keysym) {
	set := func(s xproto.Keysym) {
		syms := make([]xproto.Keysym, k.per)
		for i := range min(4, k.per) {
			syms[i] = s
		}
		xproto.ChangeKeyboardMappingChecked(k.c, 1, k.spare, byte(k.per), syms).Check()
	}
	set(sym)
	time.Sleep(60 * time.Millisecond) // programs need time to reread the map
	k.tap(k.spare, false)
	xproto.GetInputFocus(k.c).Reply()
	time.Sleep(60 * time.Millisecond)
	set(0)
}
