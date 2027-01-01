// Type opens the search and types quickly. It tells how long each letter takes to be seen, and when the results are.
//
//	type HOTKEY TEXT
package main

import (
	"bytes"
	"fmt"
	"image"
	"log"
	"os"
	"slices"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

func main() {
	if err := ui.Prepare(); err != nil {
		log.Fatal(err)
	}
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
	screen := x.PointerScreen()
	barX, barY := screen.Min.X+(screen.Dx()-580)/2, screen.Min.Y+40
	look := func(r image.Rectangle) []byte {
		r = r.Intersect(x.Whole())
		g, err := xproto.GetImage(x.Conn, xproto.ImageFormatZPixmap, xproto.Drawable(x.Root),
			int16(r.Min.X), int16(r.Min.Y), uint16(r.Dx()), uint16(r.Dy()), ^uint32(0)).Reply()
		if err != nil {
			log.Fatal(err)
		}
		return g.Data
	}
	changed := func(before []byte, r image.Rectangle, most time.Duration) time.Duration {
		began := time.Now()
		for time.Since(began) < most {
			if !bytes.Equal(before, look(r)) {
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
	field := image.Rect(barX+20, barY+16, barX+280, barY+46)
	results := image.Rect(barX+10, barY+56, barX+550, barY+136)
	empty := look(field)
	press(xproto.Keysym(sym))
	fmt.Println("opens in", changed(empty, field, 3*time.Second).Milliseconds(), "ms")
	time.Sleep(time.Second)
	var all []time.Duration
	for _, r := range os.Args[2] {
		before := look(field)
		began := time.Now()
		press(xproto.Keysym(r))
		all = append(all, changed(before, field, time.Second))
		time.Sleep(max(0, 90*time.Millisecond-time.Since(began)))
	}
	before := look(results)
	fmt.Println("results after the last letter:", changed(before, results, 2*time.Second).Milliseconds(), "ms")
	slices.Sort(all)
	fmt.Println("a letter is seen in", all[len(all)/2].Milliseconds(), "ms, the slowest in", all[len(all)-1].Milliseconds(), "ms")
	press(ui.KeyEscape)
	x.Sync()
	time.Sleep(200 * time.Millisecond)
}
