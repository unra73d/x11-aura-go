// Start starts a session on an empty screen and tells when each part of it can be seen. It looks at the picture, since
// a window can be there long before anything is drawn in it.
//
//	start COMMAND...
package main

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"os/exec"
	"time"

	"github.com/jezek/xgb/xproto"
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
	s := x.Whole()
	parts := []struct {
		name string
		x, y int
		last []byte
	}{{name: "left edge", x: 8, y: s.Dy()/2 - 150}, {name: "bottom", x: s.Dx()/2 - 150, y: s.Dy() - 50}, {name: "sky", x: s.Dx() / 2, y: s.Dy() / 3}}
	c := exec.Command(os.Args[1], os.Args[2:]...)
	c.Stdout, c.Stderr = os.Stderr, os.Stderr
	began := time.Now()
	if err := c.Start(); err != nil {
		log.Fatal(err)
	}
	for time.Since(began) < 6*time.Second {
		for i := range parts {
			p := &parts[i]
			w, h := uint16(300), uint16(40)
			if p.name == "left edge" {
				w, h = h, w
			}
			g, err := xproto.GetImage(x.Conn, xproto.ImageFormatZPixmap, xproto.Drawable(x.Root), int16(p.x), int16(p.y), w, h, ^uint32(0)).Reply()
			if err != nil {
				log.Fatal(err)
			}
			if p.last != nil && !bytes.Equal(p.last, g.Data) && time.Since(began) < 4*time.Second {
				fmt.Printf("%5d ms  %s\n", time.Since(began).Milliseconds(), p.name)
			}
			p.last = g.Data
		}
		time.Sleep(5 * time.Millisecond)
	}
	c.Process.Signal(os.Interrupt)
	c.Wait()
}
