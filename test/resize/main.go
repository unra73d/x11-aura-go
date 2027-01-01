// Resize pulls at the corner of a window and looks at the screen all the time: the window below must never be seen
// through it.
//
//	resize [-out picture.png] CLASS
package main

import (
	"crypto/sha256"
	"flag"
	"fmt"
	"image"
	"image/png"
	"log"
	"os"
	"strings"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const below = 0xffff00ff // nothing else has this colour

func main() {
	out := flag.String("out", "", "file for the worst picture")
	edge := flag.String("edge", "corner", "corner, or left")
	cover := flag.Bool("below", false, "only be the window below")
	flag.Parse()
	if err := ui.Prepare(); err != nil {
		log.Fatal(err)
	}
	x, err := ui.Open()
	if err != nil {
		log.Fatal(err)
	}
	if *cover {
		w, _ := x.Window("below", false, 0)
		xproto.ChangeWindowAttributes(x.Conn, w, xproto.CwBackPixel, []uint32{below})
		x.Move(w, x.Whole())
		x.Set32(w, "_NET_WM_STATE", xproto.AtomAtom, uint32(x.Atom("_NET_WM_STATE_FULLSCREEN")), uint32(x.Atom("_NET_WM_STATE_BELOW")))
		xproto.MapWindow(x.Conn, w)
		x.Sync()
		select {}
	}
	if err := xtest.Init(x.Conn); err != nil {
		log.Fatal(err)
	}
	win := find(x, flag.Arg(0))
	at := func() image.Rectangle {
		g, err := xproto.GetGeometry(x.Conn, xproto.Drawable(win)).Reply()
		if err != nil {
			log.Fatal(err)
		}
		p, err := xproto.TranslateCoordinates(x.Conn, win, x.Root, 0, 0).Reply()
		if err != nil {
			log.Fatal(err)
		}
		return image.Rect(0, 0, int(g.Width), int(g.Height)).Add(image.Pt(int(p.DstX), int(p.DstY)))
	}
	ask := func(r image.Rectangle) {
		x.Ask(win, "_NET_MOVERESIZE_WINDOW", 0xf<<8|2<<12, uint32(r.Min.X), uint32(r.Min.Y), uint32(r.Dx()), uint32(r.Dy()))
	}
	ask(image.Rect(500, 200, 1000, 550))
	x.Sync()
	time.Sleep(900 * time.Millisecond)
	r := at()
	from := r.Max.Add(image.Pt(2, 2))
	if *edge == "left" {
		from = image.Pt(r.Min.X-3, r.Max.Y-60)
	}
	stop := make(chan struct{})
	go func() {
		y, err := ui.Open()
		if err != nil {
			log.Fatal(err)
		}
		xtest.Init(y.Conn)
		ev := func(kind, code byte, p image.Point) {
			xtest.FakeInputChecked(y.Conn, kind, code, 0, y.Root, int16(p.X), int16(p.Y), 0).Check()
		}
		ev(6, 0, from)
		time.Sleep(200 * time.Millisecond)
		ev(4, 1, image.Point{})
		p := from
		for i := range 500 { // out and back, quicker and slower
			d := image.Pt(6, 4)
			if i/50%2 == 1 {
				d = image.Pt(-6, -4)
			}
			if *edge == "left" {
				d = image.Pt(-d.X, 0)
			}
			p = p.Add(d)
			ev(6, 0, p)
			time.Sleep(8 * time.Millisecond)
		}
		ev(5, 1, image.Point{})
		close(stop)
	}()
	whole := x.Whole()
	looks, bad, most := 0, 0, 0
	sizes := map[int]bool{}
	corners := map[string]int{} // the top left part of the program, which should not change
	var worst []byte
	var kinds [][]byte // a picture for every look of the corner
	var names []string
	for {
		select {
		case <-stop:
			usual := 0
			for _, n := range corners {
				usual = max(usual, n)
			}
			fmt.Printf("%-14s %-6s %d pictures, %d with the window below in it, at most %d points; %d sizes; the corner blinks in %d\n", flag.Arg(0), *edge, looks, bad, most, len(sizes), looks-usual)
			for i, k := range names {
				if *out != "" && i < 6 {
					fmt.Println("   look", i, "seen", corners[k], "times")
					save(strings.TrimSuffix(*out, ".png")+fmt.Sprintf("-look%d.png", i), kinds[i], whole.Size())
				}
			}
			if worst != nil && *out != "" {
				save(*out, worst, whole.Size())
			}
			return
		default:
		}
		g, err := xproto.GetImage(x.Conn, xproto.ImageFormatZPixmap, xproto.Drawable(x.Root), 0, 0, uint16(whole.Dx()), uint16(whole.Dy()), ^uint32(0)).Reply()
		if err != nil {
			log.Fatal(err)
		}
		looks++
		n, right := holes(g.Data, whole.Size())
		sizes[right] = true
		if *edge == "corner" {
			h := sha256.New()
			for y := 202; y < 260; y++ {
				h.Write(g.Data[4*(y*whole.Dx()+500) : 4*(y*whole.Dx()+580)])
			}
			k := string(h.Sum(nil))
			if corners[k]++; corners[k] == 1 {
				kinds = append(kinds, g.Data)
				names = append(names, k)
			}
		}
		if n > 0 {
			bad++
		}
		if n > most {
			most, worst = n, g.Data
		}
	}
}

// holes counts the points of the window below that are between others.
func holes(pix []byte, size image.Point) (n, right int) {
	is := func(x, y int) bool {
		p := pix[4*(y*size.X+x):]
		return p[0] == 255 && p[1] == 0 && p[2] == 255
	}
	box := image.Rectangle{Min: size, Max: image.Pt(-1, -1)}
	for y := 0; y < size.Y; y += 3 {
		for x := 0; x < size.X; x += 3 {
			if !is(x, y) {
				box.Min.X, box.Min.Y = min(box.Min.X, x), min(box.Min.Y, y)
				box.Max.X, box.Max.Y = max(box.Max.X, x), max(box.Max.Y, y)
			}
		}
	}
	for y := box.Min.Y; y <= box.Max.Y; y++ {
		for x := box.Min.X; x <= box.Max.X; x++ {
			if is(x, y) {
				n++
			}
		}
	}
	return n, box.Max.X
}

func find(x *ui.X, class string) xproto.Window {
	for range 100 {
		for _, w := range x.Prop32(x.Root, "_NET_CLIENT_LIST") {
			if a, b := x.Class(xproto.Window(w)); strings.EqualFold(a, class) || strings.EqualFold(b, class) {
				return xproto.Window(w)
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	log.Fatal(class, " has no window")
	return 0
}

func save(p string, pix []byte, size image.Point) {
	img := image.NewRGBA(image.Rectangle{Max: size})
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = pix[i+2], pix[i+1], pix[i], 255
	}
	f, err := os.Create(p)
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, img); err != nil {
		log.Fatal(err)
	}
}
