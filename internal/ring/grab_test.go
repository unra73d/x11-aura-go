package ring

import (
	"io"
	"net"
	"slices"
	"testing"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// keyboard is an X server that has one key, and notes what is grabbed and let go.
func keyboard(c net.Conn, asked chan<- byte) {
	hello := make([]byte, 12)
	io.ReadFull(c, hello)
	// In a real session the client also sends the cookie of the display: a name and data, both padded.
	io.ReadFull(c, make([]byte, (int(xgb.Get16(hello[6:]))+3)&^3+(int(xgb.Get16(hello[8:]))+3)&^3))
	setup := xproto.SetupInfo{Status: 1, ProtocolMajorVersion: 11, MinKeycode: 8, MaxKeycode: 8, RootsLen: 1,
		Roots: []xproto.ScreenInfo{{Root: 1}}}
	b := setup.Bytes()
	xgb.Put16(b[6:], uint16((len(b)-8)/4))
	c.Write(b)
	for seq := uint16(1); ; seq++ {
		head := make([]byte, 4)
		if _, err := io.ReadFull(c, head); err != nil {
			return
		}
		io.ReadFull(c, make([]byte, 4*int(xgb.Get16(head[2:]))-4))
		var r []byte
		switch head[0] {
		case 101: // GetKeyboardMapping
			r = make([]byte, 36)
			r[1] = 1
			xgb.Put32(r[4:], 1)
			xgb.Put32(r[32:], 'a')
		case 43: // GetInputFocus
			r = make([]byte, 32)
		case 33, 34: // GrabKey, UngrabKey
			asked <- head[0]
		}
		if r != nil {
			r[0] = 1
			xgb.Put16(r[2:], seq)
			c.Write(r)
		}
	}
}

func TestReloadKeepsTheKey(t *testing.T) {
	near, far := net.Pipe()
	asked := make(chan byte, 64)
	go keyboard(far, asked)
	c, err := xgb.NewConnNet(near)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	r := &ring{x: &ui.X{Conn: c, Root: 1}, cfg: &Config{Key: "super+a"}}
	requests := func() (list []byte) {
		r.x.Sync()
		for len(asked) > 0 {
			list = append(list, <-asked)
		}
		return list
	}

	r.grab()
	if got := requests(); !slices.Contains(got, 33) {
		t.Fatal("the first grab:", got)
	}
	r.grab()
	if got := requests(); len(got) != 0 {
		t.Error("the same key again:", got)
	}
	r.cfg.Key = "none"
	r.grab()
	if got := requests(); !slices.Equal(got, []byte{34}) {
		t.Error("no key:", got)
	}
}
