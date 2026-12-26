// Type opens the search and types quickly. It tells how long each letter takes to be seen, and when the results are.
//
//	type HOTKEY TEXT
package main

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"slices"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

func main() {
	x, err := ui.Open()
	if err != nil {
		log.Fatal(err)
	}
	if err := xtest.Init(x.Conn); err != nil {
		log.Fatal(err)
	}
	press := func(sym xproto.Keysym) {
		c := byte(x.Code(uint32(sym)))
		xtest.FakeInput(x.Conn, 2, c, 0, x.Root, 0, 0, 0)
		xtest.FakeInputChecked(x.Conn, 3, c, 0, x.Root, 0, 0, 0).Check()
	}
	s := x.Whole()
	look := func(dy, w, h int) []byte {
		g, err := xproto.GetImage(x.Conn, xproto.ImageFormatZPixmap, xproto.Drawable(x.Root), int16(s.Dx()/2-w/2), int16(s.Dy()/2+dy-h/2), uint16(w), uint16(h), ^uint32(0)).Reply()
		if err != nil {
			log.Fatal(err)
		}
		return g.Data
	}
	changed := func(before []byte, dy, w, h int, most time.Duration) time.Duration {
		began := time.Now()
		for time.Since(began) < most {
			if !bytes.Equal(before, look(dy, w, h)) {
				break
			}
			time.Sleep(time.Millisecond)
		}
		return time.Since(began)
	}
	_, sym, err := ui.ParseHotkey(os.Args[1])
	if err != nil {
		log.Fatal(err)
	}
	empty := look(0, 260, 30)
	press(xproto.Keysym(sym))
	fmt.Println("opens in", changed(empty, 0, 260, 30, 3*time.Second).Milliseconds(), "ms")
	time.Sleep(time.Second)
	var all []time.Duration
	for _, r := range os.Args[2] {
		before := look(0, 260, 30)
		began := time.Now()
		press(xproto.Keysym(r))
		all = append(all, changed(before, 0, 260, 30, time.Second))
		time.Sleep(max(0, 90*time.Millisecond-time.Since(began)))
	}
	ring := look(-274, 160, 120)
	fmt.Println("results after the last letter:", changed(ring, -274, 160, 120, 2*time.Second).Milliseconds(), "ms")
	slices.Sort(all)
	fmt.Println("a letter is seen in", all[len(all)/2].Milliseconds(), "ms, the slowest in", all[len(all)-1].Milliseconds(), "ms")
	press(ui.KeyEscape)
	x.Sync()
	time.Sleep(200 * time.Millisecond)
}
