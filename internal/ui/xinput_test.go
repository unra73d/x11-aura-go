package ui

import (
	"os"
	"testing"

	"github.com/jezek/xgb"
)

func TestParsePointers(t *testing.T) {
	b := make([]byte, 32+4*8)
	b[8] = 4
	put := func(i int, typ uint32, id, use byte) {
		p := 32 + 8*i
		xgb.Put32(b[p:], typ)
		b[p+4] = id
		b[p+6] = use
	}
	put(0, 1, 2, 0)   // master pointer
	put(1, 2, 3, 3)   // keyboard
	put(2, 100, 4, 4) // mouse
	put(3, 200, 5, 4) // touchpad
	list := parsePointers(b, 200)
	if len(list) != 2 || list[0] != (Pointer{4, false}) || list[1] != (Pointer{5, true}) {
		t.Errorf("got %+v", list)
	}
	if got := parsePointers(b[:57], 200); len(got) != 1 || got[0] != (Pointer{4, false}) {
		t.Errorf("truncated reply: got %+v", got)
	}
	if got := parsePointers(b[:20], 200); got != nil {
		t.Errorf("short reply: got %+v", got)
	}
	if got := parsePointers(nil, 200); got != nil {
		t.Errorf("nil reply: got %+v", got)
	}
}

func TestDeviceEventConstructor(t *testing.T) {
	f := xgb.NewExtEventFuncs[xiName][xiPresenceNotify]
	if f == nil {
		t.Fatal("no constructor for DevicePresenceNotify")
	}
	b := make([]byte, 32)
	b[8], b[9] = 3, 9
	ev, ok := f(b).(DeviceEvent)
	if !ok || ev != (DeviceEvent{3, 9}) {
		t.Errorf("got %#v", f(b))
	}
}

func TestSpeedOnDisplay(t *testing.T) {
	if os.Getenv("AURA_TEST_XINPUT") == "" {
		t.Skip("AURA_TEST_XINPUT is not set")
	}
	x, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	xi, err := NewXInput(x)
	if err != nil {
		t.Fatal(err)
	}
	list, err := xi.Pointers()
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range list {
		s, ok, err := xi.Speed(d.ID)
		if err != nil {
			t.Errorf("pointer %d: %v", d.ID, err)
			continue
		}
		if !ok {
			continue
		}
		if err := xi.SetSpeed(d.ID, s); err != nil {
			t.Errorf("pointer %d: %v", d.ID, err)
			continue
		}
		again, ok, err := xi.Speed(d.ID)
		if err != nil || !ok || again != s {
			t.Errorf("pointer %d: wrote %v, read %v (ok %v, err %v)", d.ID, s, again, ok, err)
		}
	}
	if _, _, err := xi.Speed(250); err == nil {
		t.Error("device 250 has no error")
	}
}

func TestParseBoolProperty(t *testing.T) {
	reply := func(typ, n uint32, format byte, value byte) []byte {
		b := make([]byte, 36)
		xgb.Put32(b[8:], typ)
		xgb.Put32(b[16:], n)
		b[20] = format
		b[32] = value
		return b
	}
	const integer = 19
	if on, ok := parseBoolProperty(reply(integer, 1, 8, 1), integer); !ok || !on {
		t.Errorf("true: %v %v", on, ok)
	}
	if on, ok := parseBoolProperty(reply(integer, 1, 8, 0), integer); !ok || on {
		t.Errorf("false: %v %v", on, ok)
	}
	for _, bad := range [][]byte{
		reply(31, 1, 8, 1), // not INTEGER
		reply(integer, 2, 8, 1),
		reply(integer, 1, 32, 1),
		reply(integer, 1, 8, 1)[:35],
	} {
		if _, ok := parseBoolProperty(bad, integer); ok {
			t.Errorf("accepted %x", bad)
		}
	}
}
