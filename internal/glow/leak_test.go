package glow

import (
	"io"
	"net"
	"path/filepath"
	"testing"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/part"
)

// flat is an X server without extensions and without transparency. It tells when a client has gone.
func flat(c net.Conn, gone chan<- struct{}) {
	defer func() { gone <- struct{}{} }()
	hello := make([]byte, 12)
	io.ReadFull(c, hello)
	// In a real session the client also sends the cookie of the display: a name and data, both padded.
	io.ReadFull(c, make([]byte, (int(xgb.Get16(hello[6:]))+3)&^3+(int(xgb.Get16(hello[8:]))+3)&^3))
	setup := xproto.SetupInfo{Status: 1, ProtocolMajorVersion: 11, RootsLen: 1,
		Roots: []xproto.ScreenInfo{{Root: 1, WidthInPixels: 800, HeightInPixels: 600}}}
	b := setup.Bytes()
	xgb.Put16(b[6:], uint16((len(b)-8)/4))
	c.Write(b)
	for seq := uint16(1); ; seq++ {
		head := make([]byte, 4)
		if _, err := io.ReadFull(c, head); err != nil {
			return
		}
		io.ReadFull(c, make([]byte, 4*int(xgb.Get16(head[2:]))-4))
		if head[0] == 98 || head[0] == 43 { // QueryExtension, GetInputFocus
			r := make([]byte, 32)
			r[0] = 1
			xgb.Put16(r[2:], seq)
			c.Write(r)
		}
	}
}

func TestFailedStartClosesTheConnection(t *testing.T) {
	socket := filepath.Join(t.TempDir(), "X")
	l, err := net.Listen("unix", socket+":0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	t.Setenv("DISPLAY", socket+":0")
	opened, gone := make(chan struct{}, 8), make(chan struct{}, 8)
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			opened <- struct{}{}
			go flat(c, gone)
		}
	}()

	var w part.Watcher
	ran := make(chan error, 8)
	w.Want(part.Spec{Name: "glow", Run: func(p *part.Part) error {
		err := show(p, nil, nil, nil, nil, 60, 20, 0.5)
		ran <- err
		return err
	}})
	defer w.Want()
	select {
	case err := <-ran:
		if err == nil {
			t.Fatal("it has started")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no end")
	}
	w.Want() // waits for the cleaning
	for range len(opened) {
		select {
		case <-gone:
		case <-time.After(2 * time.Second):
			t.Fatal("a connection is still open")
		}
	}
}
