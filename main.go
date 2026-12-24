// Aura is a soft glow at the edge of the screen that follows the sound.
package main

import (
	"errors"
	"flag"
	"log"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/render"
	"github.com/jezek/xgb/shape"
	"github.com/jezek/xgb/xproto"
)

func main() {
	log.SetFlags(log.Ltime)
	mic := flag.Bool("mic", false, "follow the microphone instead of what is playing")
	edge := flag.String("edge", "bottom", "where to glow: bottom, top or both")
	depth := flag.Int("depth", 60, "how far the glow reaches, in pixels")
	strength := flag.Float64("strength", 0.5, "brightness, 0 to 1")
	fps := flag.Int("fps", 20, "frames per second")
	record := flag.String("record", "", "command that prints 24 kHz stereo 16-bit sound, instead of pw-record")
	flag.Parse()
	if *depth < 8 || *depth > 300 || *fps < 1 || *fps > 60 || !(*strength >= 0 && *strength <= 1) {
		log.Fatal("depth must be 8 to 300, fps 1 to 60, strength 0 to 1")
	}
	if *edge != "bottom" && *edge != "top" && *edge != "both" {
		log.Fatal("edge must be bottom, top or both")
	}

	ear := &Ear{room: *mic}
	ended := make(chan error, 2)
	var err error
	switch {
	case *record != "":
		err = hear(ear, ended, strings.Fields(*record)...)
	case *mic:
		ear.echo = &Echo{}
		err = errors.Join(hear(ear, ended, pwRecord(false)...), hear(&ear.echo.Ear, ended, pwRecord(true)...))
	default:
		err = hear(ear, ended, pwRecord(true)...)
	}
	if err != nil {
		log.Fatal(err)
	}

	if err := show(ear, ended, *edge, *depth, *fps, *strength); err != nil {
		log.Fatal(err)
	}
}

// pwRecord is the command that prints what is playing, or the microphone.
func pwRecord(playing bool) []string {
	args := []string{"pw-record", "--raw", "--rate", "24000", "--channels", "2", "--format", "s16", "--latency", "40ms"}
	if playing {
		// Passive: the sound card may still sleep when nothing plays.
		args = append(args, "-P", "{ stream.capture.sink=true node.passive=true }")
	}
	return append(args, "-")
}

// hear starts a command and feeds its sound to the ear.
func hear(ear *Ear, ended chan<- error, args ...string) error {
	if len(args) == 0 {
		return errors.New("the record command is empty")
	}
	cmd := exec.Command(args[0], args[1:]...)
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { ended <- ear.listen(out) }()
	return nil
}

func show(ear *Ear, ended <-chan error, edge string, depth, fps int, strength float64) error {
	c, err := xgb.NewConn()
	if err != nil {
		return err
	}
	s := xproto.Setup(c).DefaultScreen(c)
	l := newLight(int(s.WidthInPixels), strength)
	panes, err := openPanes(c, s, edge, depth, len(l.row)/4)
	if err != nil {
		return err
	}
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		for {
			if ev, err := c.WaitForEvent(); ev == nil && err == nil {
				return
			}
		}
	}()

	frame := time.Second / time.Duration(fps)
	const idle = 200 * time.Millisecond
	timer := time.NewTimer(0)
	shown := false
	start, last := time.Now(), time.Now()
	var raised time.Time
	for {
		select {
		case <-gone:
			return errors.New("the X server is gone")
		case err := <-ended:
			return errors.Join(errors.New("the sound has ended"), err)
		case <-timer.C:
		}
		now := time.Now()
		ear.update(min(now.Sub(last).Seconds(), 0.25))
		last = now
		if ear.level.max() < 0.02 {
			if shown {
				for _, p := range panes {
					xproto.UnmapWindow(c, p.win)
				}
				shown = false
			}
			timer.Reset(idle)
			continue
		}
		l.paint(&ear.level, now.Sub(start).Seconds())
		raise := !shown || now.Sub(raised) > 2*time.Second
		if raise {
			raised = now
		}
		for _, p := range panes {
			if !shown {
				xproto.MapWindow(c, p.win)
			}
			if raise {
				xproto.ConfigureWindow(c, p.win, xproto.ConfigWindowStackMode, []uint32{xproto.StackModeAbove})
			}
			p.put(c, l.row, ear.level.max())
		}
		shown = true
		// Wait for the server, so that frames never pile up.
		if _, err := xproto.GetInputFocus(c).Reply(); err != nil {
			return err
		}
		timer.Reset(max(time.Millisecond, frame-time.Since(now)))
	}
}

// Pane is a window over one edge. It shows a row of colours, stretched to the
// window and dimmed by a mask with the distance from the edge.
type Pane struct {
	win            xproto.Window
	pix            xproto.Pixmap
	gc             xproto.Gcontext
	row, mask, dst render.Picture
	width, depth   int
	top            bool
}

const one = 1 << 16 // in the fixed point numbers of transforms

func openPanes(c *xgb.Conn, s *xproto.ScreenInfo, edge string, depth, cells int) (panes []*Pane, err error) {
	var visual xproto.Visualid
	for _, d := range s.AllowedDepths {
		if d.Depth == 32 && len(d.Visuals) > 0 {
			visual = d.Visuals[0].VisualId
		}
	}
	if visual == 0 {
		return nil, errors.New("the screen has no transparency")
	}
	if err = errors.Join(shape.Init(c), render.Init(c)); err != nil {
		return
	}
	render.QueryVersion(c, 0, 11).Reply()
	formats, err := render.QueryPictFormats(c).Reply()
	if err != nil {
		return
	}
	var format render.Pictformat
	for _, f := range formats.Formats {
		if d := f.Direct; f.Depth == 32 && d.AlphaShift == 24 && d.AlphaMask == 255 && d.RedShift == 16 && d.GreenShift == 8 && d.BlueShift == 0 {
			format = f.Id
		}
	}
	if format == 0 {
		return nil, errors.New("no suitable picture format")
	}
	cm, err := xproto.NewColormapId(c)
	if err != nil {
		return
	}
	xproto.CreateColormap(c, xproto.ColormapAllocNone, cm, s.Root, visual)
	for _, top := range []bool{true, false} {
		if top && edge == "bottom" || !top && edge == "top" {
			continue
		}
		p := &Pane{width: int(s.WidthInPixels), depth: depth, top: top}
		var maskPix xproto.Pixmap
		var errs [6]error
		p.win, errs[0] = xproto.NewWindowId(c)
		p.pix, errs[1] = xproto.NewPixmapId(c)
		maskPix, errs[2] = xproto.NewPixmapId(c)
		p.gc, errs[3] = xproto.NewGcontextId(c)
		p.row, errs[4] = render.NewPictureId(c)
		p.mask, errs[5] = render.NewPictureId(c)
		if err = errors.Join(errs[:]...); err != nil {
			return
		}
		if p.dst, err = render.NewPictureId(c); err != nil {
			return
		}
		y := 0
		if !top {
			y = int(s.HeightInPixels) - depth
		}
		if err = xproto.CreateWindowChecked(c, 32, p.win, s.Root, 0, int16(y), s.WidthInPixels, uint16(depth), 0,
			xproto.WindowClassInputOutput, visual,
			xproto.CwBackPixmap|xproto.CwBorderPixel|xproto.CwOverrideRedirect|xproto.CwColormap,
			[]uint32{xproto.BackPixmapNone, 0, 1, uint32(cm)}).Check(); err != nil {
			return
		}
		xproto.ChangeProperty(c, xproto.PropModeReplace, p.win, xproto.AtomWmName, xproto.AtomString, 8, 4, []byte("aura"))
		// Clicks go through.
		shape.Rectangles(c, shape.SoSet, shape.SkInput, xproto.ClipOrderingUnsorted, p.win, 0, 0, nil)

		filter := "bilinear"
		pad := []uint32{render.RepeatPad}
		if err = errors.Join(
			xproto.CreatePixmapChecked(c, 32, p.pix, xproto.Drawable(p.win), uint16(cells), 1).Check(),
			xproto.CreatePixmapChecked(c, 32, maskPix, xproto.Drawable(p.win), 1, uint16(depth)).Check(),
			xproto.CreateGCChecked(c, p.gc, xproto.Drawable(p.pix), 0, nil).Check(),
			xproto.PutImageChecked(c, xproto.ImageFormatZPixmap, xproto.Drawable(maskPix), p.gc,
				1, uint16(depth), 0, 0, 0, 32, fade(depth)).Check(),
			render.CreatePictureChecked(c, p.row, xproto.Drawable(p.pix), format, render.CpRepeat, pad).Check(),
			render.CreatePictureChecked(c, p.mask, xproto.Drawable(maskPix), format, render.CpRepeat, pad).Check(),
			render.CreatePictureChecked(c, p.dst, xproto.Drawable(p.win), format, 0, nil).Check(),
			render.SetPictureTransformChecked(c, p.row, render.Transform{Matrix11: one / zoom, Matrix22: one, Matrix33: one}).Check(),
			render.SetPictureFilterChecked(c, p.row, uint16(len(filter)), filter, nil).Check(),
			render.SetPictureFilterChecked(c, p.mask, uint16(len(filter)), filter, nil).Check(),
		); err != nil {
			return
		}
		panes = append(panes, p)
	}
	return
}

// put shows the row. The louder the sound, the further the glow reaches.
func (p *Pane) put(c *xgb.Conn, row []byte, loud float64) {
	xproto.PutImage(c, xproto.ImageFormatZPixmap, xproto.Drawable(p.pix), p.gc,
		uint16(len(row)/4), 1, 0, 0, 0, 32, row)
	squeeze := render.Fixed(one / (0.6 + 0.4*loud))
	t := render.Transform{Matrix11: one, Matrix22: squeeze, Matrix33: one}
	if !p.top { // upside down
		t.Matrix22, t.Matrix23 = -squeeze, squeeze*render.Fixed(p.depth)
	}
	render.SetPictureTransform(c, p.mask, t)
	render.Composite(c, render.PictOpSrc, p.row, p.mask, p.dst, 0, 0, 0, 0, 0, 0, uint16(p.width), uint16(p.depth))
}
