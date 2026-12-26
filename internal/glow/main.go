// Aura is a soft glow at the edge of the screen that follows the sound.
package glow

import (
	"errors"
	"flag"
	"fmt"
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
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/light"
	"github.com/unra73d/x11-aura-go/internal/part"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

func Main() {
	log.SetFlags(log.Ltime)
	part.Main(func(p *part.Part) error { return Run(p, os.Args[1:]) })
}

// Run shows the glow. The arguments are those of aura-glow.
func Run(p *part.Part, args []string) error {
	flag := flag.NewFlagSet("aura-glow", flag.ContinueOnError)
	mic := flag.Bool("mic", false, "follow the microphone instead of what is playing")
	split := flag.Bool("split", false, "show what is playing at the top and the microphone at the bottom")
	edge := flag.String("edge", "bottom", "where to glow: bottom, top or both")
	depth := flag.Int("depth", 60, "how far the glow reaches, in pixels")
	strength := flag.Float64("strength", 0.5, "brightness, 0 to 1")
	fps := flag.Int("fps", 20, "frames per second")
	record := flag.String("record", "", "command that prints 24 kHz stereo 16-bit sound, instead of pw-record")
	if err := flag.Parse(args); err != nil {
		return err
	}
	if *depth < 8 || *depth > 300 || *fps < 1 || *fps > 60 || !(*strength >= 0 && *strength <= 1) {
		return errors.New("depth must be 8 to 300, fps 1 to 60, strength 0 to 1")
	}
	if *edge != "bottom" && *edge != "top" && *edge != "both" {
		return errors.New("edge must be bottom, top or both")
	}

	var clash error
	flag.Visit(func(f *option) {
		if *split && (f.Name == "mic" || f.Name == "edge" || f.Name == "record") {
			clash = fmt.Errorf("-split does not go with -%s", f.Name)
		}
	})
	if clash != nil {
		return clash
	}

	ended := make(chan error, 2)
	play := &Ear{}
	ears := []*Ear{play}
	var err error
	switch {
	case *record != "":
		play.room = *mic
		err = hear(p, play, ended, strings.Fields(*record)...)
	case *mic || *split:
		voice := &Ear{room: true, echo: &Echo{play: play}}
		ears = append(ears, voice) // after play, which it looks at
		err = errors.Join(hear(p, play, ended, pwRecord(true)...), hear(p, voice, ended, pwRecord(false)...))
	default:
		err = hear(p, play, ended, pwRecord(true)...)
	}
	if err != nil {
		return err
	}

	bottom := ears[len(ears)-1]
	top := bottom
	switch {
	case *split:
		top = play
	case *edge == "top":
		bottom = nil
	case *edge == "bottom":
		top = nil
	}
	return show(p, ears, top, bottom, ended, *depth, *fps, *strength)
}

type option = flag.Flag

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
func hear(p *part.Part, ear *Ear, ended chan<- error, args ...string) error {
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
	p.Go(func() {
		err := ear.listen(out)
		cmd.Process.Kill()
		cmd.Wait()
		ended <- err
	})
	p.Defer(func() { cmd.Process.Kill() })
	return nil
}

// show draws top and bottom at their edges; either may be nil. It updates all
// the ears in their order.
func show(p *part.Part, ears []*Ear, top, bottom *Ear, ended <-chan error, depth, fps int, strength float64) error {
	c, err := ui.Connect()
	if err != nil {
		return err
	}
	s := xproto.Setup(c).DefaultScreen(c)
	l := newLight(int(s.WidthInPixels), strength)
	if theme, err := conf.LoadTheme(); err == nil {
		l.colors, l.rays = light.Of(theme), light.Rays(theme)
	}
	panes, err := openPanes(c, s, top, bottom, depth, len(l.row)/4)
	if err != nil {
		return err
	}
	p.Defer(c.Close)
	gone := make(chan struct{})
	p.Go(func() {
		defer close(gone)
		for {
			if ev, err := c.WaitForEvent(); ev == nil && err == nil {
				return
			}
		}
	})

	frame := time.Second / time.Duration(fps)
	const idle = 200 * time.Millisecond
	timer := time.NewTimer(0)
	start, last := time.Now(), time.Now()
	for {
		select {
		case <-p.Done():
			return p.Err()
		case <-gone:
			return errors.New("the X server is gone")
		case <-p.Reload:
			if theme, err := conf.LoadTheme(); err == nil {
				l.colors, l.rays = light.Of(theme), light.Rays(theme)
			}
			continue
		case err := <-ended:
			return errors.Join(errors.New("the sound has ended"), err)
		case <-timer.C:
		}
		now := time.Now()
		dt := min(now.Sub(last).Seconds(), 0.25)
		last = now
		for _, e := range ears {
			e.update(dt)
		}
		var painted *Ear // the one in l.row
		for _, p := range panes {
			loud := p.ear.level.max()
			if loud < 0.02 {
				if p.shown {
					xproto.UnmapWindow(c, p.win)
					p.shown = false
				}
				continue
			}
			if painted != p.ear {
				l.paint(&p.ear.level, now.Sub(start).Seconds())
				painted = p.ear
			}
			if !p.shown {
				xproto.MapWindow(c, p.win)
			}
			if !p.shown || now.Sub(p.raised) > 2*time.Second {
				xproto.ConfigureWindow(c, p.win, xproto.ConfigWindowStackMode, []uint32{xproto.StackModeAbove})
				p.raised = now
			}
			p.shown = true
			if l.rays {
				w, h := l.paintRays(p.width, p.depth, loud, now.Sub(start).Seconds())
				if err := p.putPicture(c, l.img, w, h); err != nil {
					return err
				}
				continue
			}
			p.put(c, l.row, loud)
		}
		if painted == nil {
			timer.Reset(idle)
			continue
		}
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
	ear            *Ear // what it shows
	shown          bool
	raised         time.Time

	full    xproto.Pixmap // for rays, made when they are first shown
	fullPic render.Picture
	format  render.Pictformat
}

const one = 1 << 16 // in the fixed point numbers of transforms

func openPanes(c *xgb.Conn, s *xproto.ScreenInfo, above, below *Ear, depth, cells int) (panes []*Pane, err error) {
	var visual xproto.Visualid
	for _, d := range s.AllowedDepths {
		if d.Depth == 32 && len(d.Visuals) > 0 {
			visual = d.Visuals[0].VisualId
		}
	}
	if visual == 0 {
		return nil, errors.New("the screen has no transparency")
	}
	if err = errors.Join(ui.Extension(c, "SHAPE"), ui.Extension(c, "RENDER")); err != nil {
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
	for i, ear := range []*Ear{above, below} {
		if ear == nil {
			continue
		}
		top := i == 0
		p := &Pane{width: int(s.WidthInPixels), depth: depth, top: top, ear: ear, format: format}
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

// putPicture shows a whole picture, which has the edge at its bottom.
func (p *Pane) putPicture(c *xgb.Conn, img []byte, w, h int) error {
	if p.full == 0 {
		pix, err := xproto.NewPixmapId(c)
		if err != nil {
			return err
		}
		pic, err := render.NewPictureId(c)
		if err != nil {
			return err
		}
		t := render.Transform{Matrix11: one / fine, Matrix22: one / fine, Matrix33: one}
		if p.top { // upside down
			t.Matrix22, t.Matrix23 = -one/fine, render.Fixed(h*one)
		}
		filter := "bilinear"
		if err := errors.Join(
			xproto.CreatePixmapChecked(c, 32, pix, xproto.Drawable(p.win), uint16(w), uint16(h)).Check(),
			render.CreatePictureChecked(c, pic, xproto.Drawable(pix), p.format, render.CpRepeat, []uint32{render.RepeatPad}).Check(),
			render.SetPictureTransformChecked(c, pic, t).Check(),
			render.SetPictureFilterChecked(c, pic, uint16(len(filter)), filter, nil).Check(),
		); err != nil {
			return err
		}
		p.full, p.fullPic = pix, pic
	}
	rows := max(1, 200000/(4*w)) // one request has a limit
	for y := 0; y < h; y += rows {
		n := min(rows, h-y)
		xproto.PutImage(c, xproto.ImageFormatZPixmap, xproto.Drawable(p.full), p.gc, uint16(w), uint16(n), 0, int16(y), 0, 32, img[4*w*y:4*w*(y+n)])
	}
	render.Composite(c, render.PictOpSrc, p.fullPic, 0, p.dst, 0, 0, 0, 0, 0, 0, uint16(p.width), uint16(p.depth))
	return nil
}
