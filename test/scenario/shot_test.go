package scenario

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
)

var (
	shotGreen = color.RGBA{0x00, 0xff, 0x00, 0xff} // the test window, so that pictures are easy to find
	shotRed   = color.RGBA{0xe5, 0x48, 0x4d, 0xff} // the red swatch, the colour of a new line
)

// shotRun is one aura-shot, which may stay for a minute to hold the clipboard.
type shotRun struct {
	cmd   *exec.Cmd
	done  chan error
	ended bool
}

func launchShot(d *desktop, args ...string) *shotRun {
	d.Helper()
	c := exec.Command("aura-shot", args...)
	c.Stderr = os.Stderr
	d.must(c.Start())
	r := &shotRun{cmd: c, done: make(chan error, 1)}
	go func() { r.done <- c.Wait() }()
	d.keep(func() { r.kill() })
	return r
}

func (r *shotRun) exited() bool {
	if r.ended {
		return true
	}
	select {
	case <-r.done:
		r.ended = true
		return true
	default:
		return false
	}
}

func (r *shotRun) kill() {
	if r.ended {
		return
	}
	r.cmd.Process.Kill()
	<-r.done
	r.ended = true
}

// shotPlace is a desktop with a window manager and one green window to take pictures of.
type shotPlace struct {
	d *desktop
	s *screen
	w xproto.Window
}

func newShotDesk(t *testing.T, size image.Point) *shotPlace {
	d := newDesktop(t)
	s := &screen{T: t, x: d.X}
	s.run()
	t.Cleanup(func() { s.proc.Process.Kill(); s.proc.Wait() })
	w := s.open("green", size, nil)
	paintGreen(d, w)
	d.until("the test window is active", s.isActive(w))
	d.until("the test window is green", func() bool {
		r := d.Rect(w)
		return colorNear(d.Grab(r).RGBAAt(mid(r).X, mid(r).Y), shotGreen, 16)
	})
	return &shotPlace{d: d, s: s, w: w}
}

func paintGreen(d *desktop, w xproto.Window) {
	d.Helper()
	d.must(xproto.ChangeWindowAttributesChecked(d.X.Conn, w, xproto.CwBackPixel, []uint32{0x00ff00}).Check())
	d.must(xproto.ClearAreaChecked(d.X.Conn, false, w, 0, 0, 0, 0).Check())
	d.X.Sync()
}

func (p *shotPlace) activate() {
	p.d.Helper()
	p.d.X.Ask(p.w, "_NET_ACTIVE_WINDOW", 2, 0, 0)
	p.d.X.Sync()
	p.d.until("the test window is active", p.s.isActive(p.w))
}

func clipOwner(d *desktop) xproto.Window {
	r, err := xproto.GetSelectionOwner(d.X.Conn, d.X.Atom("CLIPBOARD")).Reply()
	if err != nil {
		return 0
	}
	return r.Owner
}

func clearShots(d *desktop) {
	d.Helper()
	d.must(os.RemoveAll(filepath.Join(d.home, "Pictures", "Screenshots")))
}

func shotFiles(d *desktop) []string {
	files, _ := filepath.Glob(filepath.Join(d.home, "Pictures", "Screenshots", "*.png"))
	return files
}

func readShot(path string) (*image.RGBA, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	src, err := png.Decode(f)
	if err != nil {
		return nil, err
	}
	img := image.NewRGBA(src.Bounds())
	draw.Draw(img, img.Rect, src, src.Bounds().Min, draw.Src)
	return img, nil
}

func waitSavedShot(d *desktop) *image.RGBA {
	d.Helper()
	files := waitFor(d, "a screenshot is saved", func() ([]string, string, bool) {
		fs := shotFiles(d)
		if len(fs) == 0 {
			return nil, "none", false
		}
		if _, err := readShot(fs[0]); err != nil {
			return nil, "an unfinished file", false
		}
		return fs, "", true
	})
	img, err := readShot(files[0])
	d.must(err)
	return img
}

func editorWindow(d *desktop) (xproto.Window, bool) {
	for _, w := range d.Windows("aura-shot") {
		if string(d.X.Prop(w, "_NET_WM_NAME", 256)) == "Screenshot" {
			return w, true
		}
	}
	return 0, false
}

func waitEditor(d *desktop) xproto.Window {
	d.Helper()
	var w xproto.Window
	d.until("the screenshot editor is open", func() bool {
		var ok bool
		w, ok = editorWindow(d)
		return ok
	})
	d.until("the screenshot editor has the keys", func() bool {
		f, err := xproto.GetInputFocus(d.X.Conn).Reply()
		return err == nil && f.Focus == w
	})
	return w
}

func waitEditorClosed(d *desktop) {
	d.Helper()
	d.until("the screenshot editor closes", func() bool {
		_, ok := editorWindow(d)
		return !ok
	})
}

func closeShotWindow(d *desktop, w xproto.Window) {
	d.Helper()
	ev := xproto.ClientMessageEvent{
		Format: 32,
		Window: w,
		Type:   d.X.Atom("WM_PROTOCOLS"),
		Data:   xproto.ClientMessageDataUnionData32New([]uint32{uint32(d.X.Atom("WM_DELETE_WINDOW")), uint32(xproto.TimeCurrentTime), 0, 0, 0}),
	}
	xproto.SendEvent(d.X.Conn, false, w, 0, string(ev.Bytes()))
	d.X.Sync()
}

func finishEditorOK(d *desktop, run *shotRun, editor xproto.Window) *image.RGBA {
	d.Helper()
	shotLabel(d, editor, "OK").click()
	waitEditorClosed(d)
	img := waitSavedShot(d)
	run.kill()
	return img
}

func cancelEditorEsc(d *desktop, run *shotRun) {
	d.Helper()
	d.Key("Escape")
	waitEditorClosed(d)
	d.until("aura-shot ends", run.exited)
}

// shotWordBox is one word read from the screen, with the box of its letters.
type shotWordBox struct {
	text string
	rect image.Rectangle
}

func readShotWords(d *desktop, w xproto.Window) []shotWordBox {
	r := d.Rect(w)
	img := d.Grab(r)
	if img.Rect.Empty() {
		return nil
	}
	// A single tesseract call works well up to the editor of a window picture. A full-screen editor is too big
	// for that, so it is read tile by tile, with a margin around each tile and each word kept by its center.
	const maxW, maxH, overlap = 760, 500, 40
	cols := max(1, (img.Rect.Dx()+maxW-1)/maxW)
	rows := max(1, (img.Rect.Dy()+maxH-1)/maxH)
	coreW := (img.Rect.Dx() + cols - 1) / cols
	coreH := (img.Rect.Dy() + rows - 1) / rows
	var words []shotWordBox
	if cols == 1 && rows == 1 {
		words = readShotWordsPicture(img, "6")
	}
	if cols > 1 || rows > 1 {
		for row := 0; row < rows; row++ {
			y0 := row * coreH
			y1 := min(img.Rect.Dy(), y0+coreH)
			if y0 >= y1 {
				continue
			}
			for col := 0; col < cols; col++ {
				x0 := col * coreW
				x1 := min(img.Rect.Dx(), x0+coreW)
				if x0 >= x1 {
					continue
				}
				crop := image.Rect(max(0, x0-overlap), max(0, y0-overlap), min(img.Rect.Dx(), x1+overlap), min(img.Rect.Dy(), y1+overlap))
				tile := img.SubImage(crop.Add(r.Min)).(*image.RGBA)
				core := image.Rect(r.Min.X+x0, r.Min.Y+y0, r.Min.X+x1, r.Min.Y+y1)
				found := shotWordsIn(readShotWordsPicture(tile, "6"), core)
				if len(found) == 0 {
					found = shotWordsIn(readShotWordsPicture(tile, "11"), core)
				}
				for _, wd := range found {
					words = addShotWord(words, wd)
				}
			}
		}
	}
	// The panel is one row of labels at the bottom. Read it in small slices without the picture, so
	// buttons with symbols left of them do not confuse the reading of the labels.
	band := min(70, img.Rect.Dy())
	if band >= 20 {
		y0 := img.Rect.Dy() - band
		const sliceW, gap = 180, 30
		for x0 := 0; x0 < img.Rect.Dx(); x0 += sliceW {
			x1 := min(img.Rect.Dx(), x0+sliceW)
			if x0 >= x1 {
				continue
			}
			crop := image.Rect(max(0, x0-gap), y0, min(img.Rect.Dx(), x1+gap), img.Rect.Dy())
			tile := img.SubImage(crop.Add(r.Min)).(*image.RGBA)
			core := image.Rect(r.Min.X+x0, r.Min.Y+y0, r.Min.X+x1, r.Min.Y+img.Rect.Dy())
			for _, wd := range shotWordsIn(readShotWordsPicture(tile, "6"), core) {
				words = addShotWord(words, wd)
			}
		}
	}
	return words
}

func shotWordsIn(words []shotWordBox, core image.Rectangle) []shotWordBox {
	var out []shotWordBox
	for _, wd := range words {
		if mid(wd.rect).In(core) {
			out = append(out, wd)
		}
	}
	return out
}

func addShotWord(words []shotWordBox, wd shotWordBox) []shotWordBox {
	for _, o := range words {
		if norm(o.text) == norm(wd.text) && abs(mid(o.rect).X-mid(wd.rect).X) <= 8 && abs(mid(o.rect).Y-mid(wd.rect).Y) <= 8 {
			return words
		}
	}
	return append(words, wd)
}

// readShotWordsPicture reads the words of one picture, enlarged four times for tesseract.
func readShotWordsPicture(img *image.RGBA, psm string) []shotWordBox {
	big := image.NewRGBA(image.Rect(0, 0, img.Rect.Dx()*4, img.Rect.Dy()*4))
	for y := 0; y < big.Rect.Dy(); y++ {
		for x := 0; x < big.Rect.Dx(); x++ {
			big.SetRGBA(x, y, img.RGBAAt(img.Rect.Min.X+x/4, img.Rect.Min.Y+y/4))
		}
	}
	var picture bytes.Buffer
	_ = png.Encode(&picture, big)
	cmd := exec.Command("tesseract", "stdin", "stdout", "--psm", psm, "tsv")
	cmd.Stdin = &picture
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	var words []shotWordBox
	for _, row := range strings.Split(string(out), "\n") {
		f := strings.SplitN(row, "\t", 12)
		if len(f) < 12 || f[0] != "5" || strings.TrimSpace(f[11]) == "" {
			continue
		}
		if conf, _ := strconv.Atoi(f[10]); conf < 0 {
			continue
		}
		left, _ := strconv.Atoi(f[6])
		top, _ := strconv.Atoi(f[7])
		width, _ := strconv.Atoi(f[8])
		height, _ := strconv.Atoi(f[9])
		rect := image.Rect(img.Rect.Min.X+left/4, img.Rect.Min.Y+top/4,
			img.Rect.Min.X+(left+width)/4, img.Rect.Min.Y+(top+height)/4)
		// A word that fills most of a tile is a block of picture taken for a letter.
		if rect.Dx() > img.Rect.Dx()*3/4 || rect.Dy() > img.Rect.Dy()/2 {
			continue
		}
		words = append(words, shotWordBox{strings.TrimSpace(f[11]), rect})
	}
	return words
}

// shotLabel is a word of the editor, such as OK or Undo.
func shotLabel(d *desktop, w xproto.Window, label string) *thing {
	return &thing{d: d, desc: fmt.Sprintf("the %s label of the editor", label), find: func() (image.Rectangle, bool) {
		for _, b := range readShotWords(d, w) {
			if norm(b.text) == norm(label) {
				return b.rect, true
			}
		}
		return image.Rectangle{}, false
	}}
}

// still waits until the picture of r stops changing, and returns it.
func still(d *desktop, r image.Rectangle) *image.RGBA {
	d.Helper()
	var prev *image.RGBA
	return waitFor(d, "the screen comes to rest", func() (*image.RGBA, string, bool) {
		time.Sleep(150 * time.Millisecond)
		now := d.Grab(r)
		same := prev != nil && pixelsDifferent(prev, now) == 0
		prev = now
		return now, "still changing", same
	})
}

func shotGreenIn(d *desktop, r image.Rectangle) image.Rectangle {
	return colorBounds(d.Grab(r), shotGreen, 24)
}

func waitShotGreen(d *desktop, editor xproto.Window) image.Rectangle {
	d.Helper()
	return waitFor(d, "the picture is shown in the editor", func() (image.Rectangle, string, bool) {
		b := shotGreenIn(d, d.Rect(editor))
		return b, "no green picture", !b.Empty()
	})
}

func savedGreen(img *image.RGBA) image.Rectangle {
	return colorBounds(img, shotGreen, 24)
}

func shotPoint(shown image.Rectangle, fx, fy float64) image.Point {
	return image.Pt(shown.Min.X+int(float64(shown.Dx())*fx), shown.Min.Y+int(float64(shown.Dy())*fy))
}

func savedFromShown(shown, saved image.Rectangle, p image.Point) image.Point {
	fx := float64(saved.Dx()) / float64(shown.Dx())
	fy := float64(saved.Dy()) / float64(shown.Dy())
	return image.Pt(
		saved.Min.X+int(math.Round(float64(p.X-shown.Min.X)*fx)),
		saved.Min.Y+int(math.Round(float64(p.Y-shown.Min.Y)*fy)))
}

func drawShotLine(d *desktop, shown image.Rectangle, fy float64) {
	d.Helper()
	drag(d, shotPoint(shown, 0.15, fy), shotPoint(shown, 0.85, fy))
}

func colorDiff(a, b color.RGBA) int {
	d := 0
	for _, v := range []int{int(a.R) - int(b.R), int(a.G) - int(b.G), int(a.B) - int(b.B)} {
		if v < 0 {
			v = -v
		}
		if v > d {
			d = v
		}
	}
	return d
}

func commonColor(img *image.RGBA) color.RGBA {
	counts := map[color.RGBA]int{}
	var best color.RGBA
	most := 0
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			c := img.RGBAAt(x, y)
			c.A = 255
			counts[c]++
			if counts[c] > most {
				most, best = counts[c], c
			}
		}
	}
	return best
}

// lineRuns are the non-green pieces of one column of the picture: the lines that cross it.
func lineRuns(img *image.RGBA, green image.Rectangle, x int) []image.Rectangle {
	var runs []image.Rectangle
	start := -1
	for y := green.Min.Y; y < green.Max.Y; y++ {
		lit := colorDiff(img.RGBAAt(x, y), shotGreen) > 28
		if lit && start < 0 {
			start = y
		}
		if !lit && start >= 0 {
			runs = append(runs, image.Rect(x, start, x+1, y))
			start = -1
		}
	}
	if start >= 0 {
		runs = append(runs, image.Rect(x, start, x+1, green.Max.Y))
	}
	return runs
}

func runNear(runs []image.Rectangle, y, tol int) (image.Rectangle, bool) {
	for _, r := range runs {
		if abs((r.Min.Y+r.Max.Y)/2-y) <= tol {
			return r, true
		}
	}
	return image.Rectangle{}, false
}

func redBoundsIn(img *image.RGBA, r image.Rectangle, tol int) image.Rectangle {
	r = r.Intersect(img.Rect)
	if r.Empty() {
		return image.Rectangle{}
	}
	return colorBounds(img.SubImage(r).(*image.RGBA), shotRed, tol)
}

// markBoundsIn is where the picture of r is not green any more: the marks on it, also when it is scaled.
func markBoundsIn(img *image.RGBA, r image.Rectangle) image.Rectangle {
	r = r.Intersect(img.Rect)
	var out image.Rectangle
	found := false
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			if colorDiff(img.RGBAAt(x, y), shotGreen) <= 32 {
				continue
			}
			p := image.Pt(x, y)
			if !found {
				out, found = image.Rectangle{Min: p, Max: p.Add(image.Pt(1, 1))}, true
			} else {
				out = out.Union(image.Rectangle{Min: p, Max: p.Add(image.Pt(1, 1))})
			}
		}
	}
	return out
}

func expectShotLines(d *desktop, img *image.RGBA, has, hasNot []float64) {
	d.Helper()
	green := savedGreen(img)
	if green.Empty() {
		d.fail("the green test window in the saved picture", "no green")
	}
	runs := lineRuns(img, green, green.Min.X+green.Dx()/2)
	want := len(has)
	if len(runs) != want {
		d.fail(fmt.Sprintf("%d lines, not %d (%v)", want, len(runs), runs), fmt.Sprint(runs))
	}
	for _, fy := range has {
		y := green.Min.Y + int(math.Round(fy*float64(green.Dy())))
		if _, ok := runNear(runs, y, 4); !ok {
			d.fail(fmt.Sprintf("a line at %d", y), fmt.Sprint(runs))
		}
	}
	for _, fy := range hasNot {
		y := green.Min.Y + int(math.Round(fy*float64(green.Dy())))
		if _, ok := runNear(runs, y, 4); ok {
			d.fail(fmt.Sprintf("no line at %d", y), fmt.Sprint(runs))
		}
	}
}

func panelRow(d *desktop, editor xproto.Window) (image.Rectangle, image.Rectangle) {
	d.Helper()
	undo := shotLabel(d, editor, "Undo").wait()
	er := d.Rect(editor)
	return undo, image.Rect(er.Min.X, undo.Min.Y-undo.Dy(), er.Max.X, undo.Max.Y+undo.Dy())
}

// colourButton is the patch of the current colour at the left of the panel.
func colourButton(d *desktop, editor xproto.Window) image.Rectangle {
	d.Helper()
	undo, band := panelRow(d, editor)
	var best image.Rectangle
	waitFor(d, "the colour button shows the colour", func() (bool, string, bool) {
		regs := colorRegions(d.Grab(image.Rect(band.Min.X, band.Min.Y, undo.Min.X, band.Max.Y)), shotRed, 18, 20)
		if len(regs) == 0 {
			return false, "no red button", false
		}
		best = regs[0]
		for _, r := range regs[1:] {
			if r.Min.X < best.Min.X {
				best = r
			}
		}
		return true, "", true
	})
	return best
}

// thicknessButtons are the three buttons between the colour and Undo, from left to right: thin, middle, thick.
func thicknessButtons(d *desktop, editor xproto.Window) []image.Rectangle {
	d.Helper()
	undo, band := panelRow(d, editor)
	colour := colourButton(d, editor)
	minX, maxX := colour.Max.X, undo.Min.X
	if maxX-minX < 12 {
		d.fail("three thickness buttons left of Undo", fmt.Sprint(minX, maxX))
	}
	scan := image.Rect(minX, band.Min.Y, maxX, band.Max.Y)
	img := d.Grab(scan)
	er := d.Rect(editor)
	corner := image.Pt(er.Min.X+4, er.Max.Y-32)
	bc := d.Grab(image.Rect(corner.X, corner.Y, corner.X+1, corner.Y+1)).RGBAAt(corner.X, corner.Y)
	bg := color.RGBA{bc.R, bc.G, bc.B, 255}
	var cols []bool
	for x := minX; x < maxX; x++ {
		lit := false
		for y := band.Min.Y; y < band.Max.Y; y++ {
			if colorDiff(img.RGBAAt(x, y), bg) > 24 {
				lit = true
				break
			}
		}
		cols = append(cols, lit)
	}
	var runs [][2]int
	for i := 0; i < len(cols); {
		if !cols[i] {
			i++
			continue
		}
		start, end, j, gap := i, i+1, i+1, 0
		for j < len(cols) {
			if cols[j] {
				end, gap = j+1, 0
				j++
				continue
			}
			gap++
			if gap > 2 {
				break
			}
			j++
		}
		a, b := minX+start, minX+end
		if b-a >= 4 && a > minX && b < maxX {
			runs = append(runs, [2]int{a, b})
		}
		i = j
	}
	if len(runs) != 3 {
		d.fail("three thickness buttons between the colour and Undo", fmt.Sprint(runs))
	}
	var boxes []image.Rectangle
	for _, run := range runs {
		minY, maxY := band.Max.Y, band.Min.Y
		for x := run[0]; x < run[1]; x++ {
			for y := band.Min.Y; y < band.Max.Y; y++ {
				if colorDiff(img.RGBAAt(x, y), bg) > 24 {
					minY = min(minY, y)
					maxY = max(maxY, y)
				}
			}
		}
		boxes = append(boxes, image.Rect(run[0], minY, run[1], maxY+1))
	}
	return boxes
}

func wordContrast(img *image.RGBA, r image.Rectangle) int {
	r = r.Intersect(img.Rect)
	if r.Empty() {
		return 0
	}
	around := r.Inset(-4).Intersect(img.Rect)
	bg := commonColor(img.SubImage(around).(*image.RGBA))
	most := 0
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			c := img.RGBAAt(x, y)
			d := abs(int(c.R)-int(bg.R)) + abs(int(c.G)-int(bg.G)) + abs(int(c.B)-int(bg.B))
			if d > most {
				most = d
			}
		}
	}
	return most
}

func movePointerAway(d *desktop, shown image.Rectangle) {
	p := shotPoint(shown, 0.5, 0.5)
	d.Move(p.X, p.Y)
}

// spec: shot/editor
func TestShotEditor(t *testing.T) {
	p := newShotDesk(t, image.Pt(300, 220))
	d, w := p.d, p.w
	client := d.Rect(w)

	d.step("When the user takes a picture, the chosen part opens in the middle of the screen before anything is saved.")
	clearShots(d)
	from := client.Min.Add(image.Pt(30, 30))
	to := from.Add(image.Pt(120, 100))
	before := d.Grab(d.Rect(w))
	run := launchShot(d)
	d.until("the screen darkens to choose a part", func() bool {
		return pixelsDifferent(before, d.Grab(d.Rect(w))) > 0
	})
	drag(d, from, to)
	ed := waitEditor(d)
	shown := waitShotGreen(d, ed)
	if abs(shown.Dx()-120) > 2 || abs(shown.Dy()-100) > 2 {
		d.fail("the chosen part 120x100, shown at its size", fmt.Sprint(shown.Size()))
	}
	whole := d.X.Whole()
	frame := outside(d.Rect(ed))
	if abs((frame.Min.X+frame.Max.X)/2-whole.Max.X/2) > 2 || abs((frame.Min.Y+frame.Max.Y)/2-whole.Max.Y/2) > 2 {
		d.fail("the editor in the middle of the screen", fmt.Sprint(frame))
	}
	if files := shotFiles(d); len(files) != 0 {
		d.fail("no file before OK", fmt.Sprint(files))
	}
	if clipOwner(d) != 0 {
		d.fail("no clipboard offer before OK", "the clipboard has an owner")
	}
	cancelEditorEsc(d, run)

	d.step("When the picture is too large to fit in the editor, the editor stays on the screen and shows it smaller to fit, and a small picture keeps its size.")
	clearShots(d)
	run = launchShot(d, "-screen")
	ed = waitEditor(d)
	shown = waitShotGreen(d, ed)
	if shown.Dx() >= client.Dx() || shown.Dy() >= client.Dy() {
		d.fail("the whole-screen picture smaller than the screen", fmt.Sprintf("%v, screen %v", shown.Size(), client.Size()))
	}
	fx, fy := float64(shown.Dx())/float64(client.Dx()), float64(shown.Dy())/float64(client.Dy())
	if math.Abs(fx-fy) > 0.02 {
		d.fail("one factor for both sides", fmt.Sprintf("%.3f and %.3f", fx, fy))
	}
	frame = outside(d.Rect(ed))
	if !frame.In(d.X.Whole()) {
		d.fail("the editor on the screen", fmt.Sprintf("%v outside %v", frame, d.X.Whole()))
	}
	cancelEditorEsc(d, run)

	p.activate()
	clearShots(d)
	run = launchShot(d, "-window")
	ed = waitEditor(d)
	shown = waitShotGreen(d, ed)
	if abs(shown.Dx()-client.Dx()) > 1 || abs(shown.Dy()-client.Dy()) > 1 {
		d.fail("the small picture at its size", fmt.Sprintf("%v, want %v", shown.Size(), client.Size()))
	}
	cancelEditorEsc(d, run)

	d.step("When the user clicks OK, the picture is saved and copied as before.")
	p.activate()
	clearShots(d)
	run = launchShot(d, "-window")
	ed = waitEditor(d)
	waitShotGreen(d, ed)
	if files := shotFiles(d); len(files) != 0 {
		d.fail("no file before OK", fmt.Sprint(files))
	}
	if clipOwner(d) != 0 {
		d.fail("no clipboard offer before OK", "the clipboard has an owner")
	}
	shotLabel(d, ed, "OK").click()
	waitEditorClosed(d)
	img := waitSavedShot(d)
	e := d.X.Prop32(w, "_NET_FRAME_EXTENTS")
	if len(e) != 4 {
		d.fail("the window with its frame", fmt.Sprint(e))
	}
	want := client.Size().Add(image.Pt(int(e[0]+e[1]), int(e[2]+e[3])))
	if img.Rect.Size() != want {
		d.fail(fmt.Sprintf("the saved picture of the window with its frame, %v", want), fmt.Sprint(img.Rect.Size()))
	}
	waitFor(d, "the picture is copied to the clipboard", func() (bool, string, bool) {
		return clipOwner(d) != 0, "no clipboard owner", clipOwner(d) != 0
	})
	run.kill()
	d.until("the clipboard is empty again", func() bool { return clipOwner(d) == 0 })

	d.step("When the user clicks Cancel, presses Escape while the picker is closed, or closes the window, no file is saved and nothing is copied.")
	for _, how := range []string{"Cancel", "Escape", "close"} {
		p.activate()
		clearShots(d)
		if clipOwner(d) != 0 {
			d.fail("no clipboard before a cancelled shot", "the clipboard has an owner")
		}
		run = launchShot(d, "-window")
		ed = waitEditor(d)
		waitShotGreen(d, ed)
		switch how {
		case "Cancel":
			shotLabel(d, ed, "Cancel").click()
		case "Escape":
			d.Key("Escape")
		case "close":
			closeShotWindow(d, ed)
		}
		waitEditorClosed(d)
		d.until("aura-shot ends after "+how, run.exited)
		if files := shotFiles(d); len(files) != 0 {
			d.fail("no file after "+how, fmt.Sprint(files))
		}
		if clipOwner(d) != 0 {
			d.fail("no clipboard offer after "+how, "the clipboard has an owner")
		}
	}

	d.step("When the picture is of the active window or of the whole screen, it opens for marking too.")
	for _, arg := range []string{"-window", "-screen"} {
		if arg == "-window" {
			p.activate()
		}
		clearShots(d)
		run = launchShot(d, arg)
		ed = waitEditor(d)
		waitShotGreen(d, ed)
		cancelEditorEsc(d, run)
	}

	d.step("When `-o` is given, the picture is saved without the editor.")
	clearShots(d)
	out := filepath.Join(d.home, "shot.png")
	run = launchShot(d, "-screen", "-o", out)
	d.patience(10 * time.Second)
	var saved *image.RGBA
	waitFor(d, "the picture is saved to the given file without an editor", func() (*image.RGBA, string, bool) {
		if _, ok := editorWindow(d); ok {
			return nil, "an editor window", false
		}
		got, err := readShot(out)
		if err != nil {
			return nil, "no complete file", false
		}
		saved = got
		return got, "", true
	})
	if saved.Rect.Size() != d.X.Whole().Size() {
		d.fail("the whole screen picture", fmt.Sprint(saved.Rect.Size()))
	}
	if files := shotFiles(d); len(files) != 0 {
		d.fail("no file in the screenshot folder", fmt.Sprint(files))
	}
	if _, ok := editorWindow(d); ok {
		d.fail("no editor window", "an editor is open")
	}
	run.kill()
}

// spec: shot/marks
func TestShotMarks(t *testing.T) {
	p := newShotDesk(t, image.Pt(300, 220))
	d := p.d
	open := func() (*shotRun, xproto.Window, image.Rectangle) {
		p.activate()
		clearShots(d)
		run := launchShot(d, "-window")
		ed := waitEditor(d)
		shown := waitShotGreen(d, ed)
		return run, ed, shown
	}
	middleWidth := 0

	d.step("When the editor opens, red and the middle of the three thicknesses are chosen first.")
	run, ed, shown := open()
	colourButton(d, ed)
	drawShotLine(d, shown, 0.5)
	img := finishEditorOK(d, run, ed)
	green := savedGreen(img)
	runs := lineRuns(img, green, green.Min.X+green.Dx()/2)
	if len(runs) != 1 {
		d.fail("one line across the picture", fmt.Sprint(runs))
	}
	middleWidth = runs[0].Dy()
	yc := (runs[0].Min.Y + runs[0].Max.Y) / 2
	if !colorNear(img.RGBAAt(green.Min.X+green.Dx()/2, yc), shotRed, 24) {
		d.fail("a line in the red of the first swatch", fmt.Sprintf("%v", img.RGBAAt(green.Min.X+green.Dx()/2, yc)))
	}

	d.step("When the user drags over the picture, a line follows the pointer in the chosen colour and thickness.")
	run, ed, shown = open()
	from, to := shotPoint(shown, 0.15, 0.3), shotPoint(shown, 0.85, 0.3)
	drag(d, from, to)
	img = finishEditorOK(d, run, ed)
	green = savedGreen(img)
	wantFrom, wantTo := savedFromShown(shown, green, from), savedFromShown(shown, green, to)
	red := redBoundsIn(img, green, 30)
	if red.Empty() {
		d.fail("the red line in the picture", "none")
	}
	tol := middleWidth + 4
	if red.Min.X < wantFrom.X-tol || red.Max.X-1 > wantTo.X+tol || abs((red.Min.Y+red.Max.Y)/2-wantFrom.Y) > tol {
		d.fail(fmt.Sprintf("a line from %v to %v", wantFrom, wantTo), fmt.Sprint(red))
	}
	for _, fx := range []float64{0.25, 0.5, 0.75} {
		x := wantFrom.X + int(float64(wantTo.X-wantFrom.X)*fx)
		if _, ok := runNear(lineRuns(img, green, x), wantFrom.Y, tol); !ok {
			d.fail(fmt.Sprintf("the line under the pointer at x %d", x), fmt.Sprint(lineRuns(img, green, x)))
		}
	}
	if runs := lineRuns(img, green, green.Min.X+green.Dx()/2); len(runs) != 1 || runs[0].Dy() != middleWidth {
		d.fail(fmt.Sprintf("the line %d pixels thick", middleWidth), fmt.Sprint(runs))
	}

	d.step("When the user clicks the picture without moving, a small dot is drawn.")
	run, ed, shown = open()
	at := shotPoint(shown, 0.5, 0.5)
	d.Click(at.X, at.Y, left)
	img = finishEditorOK(d, run, ed)
	green = savedGreen(img)
	want := savedFromShown(shown, green, at)
	red = redBoundsIn(img, green, 34)
	if red.Empty() {
		d.fail("a dot where the picture was clicked", "none")
	}
	if !image.Pt(want.X, want.Y).In(red.Inset(-4)) {
		d.fail(fmt.Sprintf("a dot at %v", want), fmt.Sprint(red))
	}
	if max(red.Dx(), red.Dy()) > max(24, middleWidth*4) {
		d.fail("a small dot, not a line", fmt.Sprint(red))
	}

	d.step("When a line goes at an angle, its edge is softened, not a stair of solid steps.")
	run, ed, shown = open()
	drag(d, shotPoint(shown, 0.1, 0.15), shotPoint(shown, 0.9, 0.85))
	img = finishEditorOK(d, run, ed)
	green = savedGreen(img)
	red = redBoundsIn(img, green, 34)
	if red.Empty() {
		d.fail("a diagonal line", "none")
	}
	if red.Dx() < green.Dx()/2 || red.Dy() < green.Dy()/2 {
		d.fail("a line across the picture at an angle", fmt.Sprint(red))
	}
	blend := 0
	inner := green.Inset(3)
	for y := inner.Min.Y; y < inner.Max.Y; y++ {
		for x := inner.Min.X; x < inner.Max.X; x++ {
			c := img.RGBAAt(x, y)
			if colorNear(c, shotGreen, 12) || colorNear(c, shotRed, 12) {
				continue
			}
			blend++
		}
	}
	if blend < 20 {
		d.fail("softened pixels along the edge of the diagonal", fmt.Sprint(blend))
	}

	d.step("When the user changes the thickness, the next line gets it and older lines keep theirs.")
	run, ed, shown = open()
	boxes := thicknessButtons(d, ed)
	drawShotLine(d, shown, 0.2)
	d.Click(mid(boxes[0]).X, mid(boxes[0]).Y, left)
	still(d, d.Rect(ed))
	drawShotLine(d, shown, 0.5)
	d.Click(mid(boxes[2]).X, mid(boxes[2]).Y, left)
	still(d, d.Rect(ed))
	drawShotLine(d, shown, 0.8)
	img = finishEditorOK(d, run, ed)
	green = savedGreen(img)
	runs = lineRuns(img, green, green.Min.X+green.Dx()/2)
	if len(runs) != 3 {
		d.fail("three lines of different thickness", fmt.Sprint(runs))
	}
	for i := 0; i < len(runs); i++ {
		for j := i + 1; j < len(runs); j++ {
			if runs[j].Min.Y < runs[i].Min.Y {
				runs[i], runs[j] = runs[j], runs[i]
			}
		}
	}
	midW, thinW, thickW := runs[0].Dy(), runs[1].Dy(), runs[2].Dy()
	if !(thinW < midW && midW < thickW) {
		d.fail("thin, middle and thick lines one under another", fmt.Sprintf("middle %d, thin %d, thick %d", midW, thinW, thickW))
	}
	if midW != middleWidth {
		d.fail(fmt.Sprintf("the first line %d pixels thick, the middle one", middleWidth), fmt.Sprint(midW))
	}

	d.step("When the picture is shown smaller, the line starts under the pointer and has the same look in the saved file.")
	clearShots(d)
	run = launchShot(d, "-screen")
	ed = waitEditor(d)
	shown = waitShotGreen(d, ed)
	client := d.Rect(p.w)
	if shown.Dx() >= client.Dx() || shown.Dy() >= client.Dy() {
		d.fail("the whole-screen picture shown smaller", fmt.Sprintf("%v, the screen window %v", shown.Size(), client.Size()))
	}
	from, to = shotPoint(shown, 0.25, 0.4), shotPoint(shown, 0.75, 0.4)
	drag(d, from, to)
	screenImg := still(d, d.Rect(ed))
	shownRed := markBoundsIn(screenImg, shown.Inset(2))
	if shownRed.Empty() {
		d.fail("the line on the scaled picture", "none")
	}
	img = finishEditorOK(d, run, ed)
	green = savedGreen(img)
	wantFrom, wantTo = savedFromShown(shown, green, from), savedFromShown(shown, green, to)
	red = redBoundsIn(img, green, 30)
	if red.Empty() {
		d.fail("the line in the saved picture", "none")
	}
	tol = middleWidth + 5
	if red.Min.X < wantFrom.X-tol || red.Max.X-1 > wantTo.X+tol || abs((red.Min.Y+red.Max.Y)/2-wantFrom.Y) > tol {
		d.fail(fmt.Sprintf("the line starting under the pointer at %v and ending at %v", wantFrom, wantTo), fmt.Sprint(red))
	}
	mappedMin := savedFromShown(shown, green, image.Pt(shownRed.Min.X, shownRed.Min.Y))
	mappedMax := savedFromShown(shown, green, image.Pt(shownRed.Max.X-1, shownRed.Max.Y-1))
	if abs(red.Min.X-mappedMin.X) > 5 || abs(red.Min.Y-mappedMin.Y) > 5 || abs(red.Max.X-1-mappedMax.X) > 5 || abs(red.Max.Y-1-mappedMax.Y) > 5 {
		d.fail(fmt.Sprintf("the same line in the saved file as on the scaled picture, %v to %v", mappedMin, mappedMax), fmt.Sprint(red))
	}
	if runs := lineRuns(img, green, green.Min.X+green.Dx()/2); len(runs) != 1 || abs(runs[0].Dy()-middleWidth) > 1 {
		d.fail(fmt.Sprintf("the same line %d pixels thick, within one pixel", middleWidth), fmt.Sprint(runs))
	}
}

// spec: shot/history
func TestShotHistory(t *testing.T) {
	p := newShotDesk(t, image.Pt(300, 300))
	d := p.d
	open := func() (*shotRun, xproto.Window, image.Rectangle) {
		p.activate()
		clearShots(d)
		run := launchShot(d, "-window")
		ed := waitEditor(d)
		shown := waitShotGreen(d, ed)
		return run, ed, shown
	}
	lines := []float64{0.18, 0.4, 0.62}
	drawThree := func(shown image.Rectangle) {
		for _, fy := range lines {
			drawShotLine(d, shown, fy)
		}
	}

	d.step("When the picker is closed, clicking Undo or pressing Ctrl+Z takes away the last line and keeps the earlier lines.")
	run, ed, shown := open()
	drawThree(shown)
	shotLabel(d, ed, "Undo").click()
	still(d, d.Rect(ed))
	img := finishEditorOK(d, run, ed)
	expectShotLines(d, img, lines[:2], lines[2:])

	run, ed, shown = open()
	drawThree(shown)
	d.Key("Control", "z")
	still(d, d.Rect(ed))
	img = finishEditorOK(d, run, ed)
	expectShotLines(d, img, lines[:2], lines[2:])

	d.step("When the user clicks Undo again, one more line goes away, in the order they were drawn.")
	run, ed, shown = open()
	drawThree(shown)
	for range 2 {
		shotLabel(d, ed, "Undo").click()
		still(d, d.Rect(ed))
	}
	img = finishEditorOK(d, run, ed)
	expectShotLines(d, img, lines[:1], lines[1:])

	run, ed, shown = open()
	drawThree(shown)
	for range 2 {
		d.Key("Control", "z")
		still(d, d.Rect(ed))
	}
	img = finishEditorOK(d, run, ed)
	expectShotLines(d, img, lines[:1], lines[1:])

	d.step("When the picker is closed, clicking Redo or pressing Ctrl+Shift+Z brings the line taken back again.")
	run, ed, shown = open()
	drawThree(shown)
	shotLabel(d, ed, "Undo").click()
	still(d, d.Rect(ed))
	shotLabel(d, ed, "Redo").click()
	still(d, d.Rect(ed))
	img = finishEditorOK(d, run, ed)
	expectShotLines(d, img, lines, nil)

	run, ed, shown = open()
	drawThree(shown)
	d.Key("Control", "z")
	still(d, d.Rect(ed))
	d.Key("Control", "Shift", "z")
	still(d, d.Rect(ed))
	img = finishEditorOK(d, run, ed)
	expectShotLines(d, img, lines, nil)

	d.step("When the user draws after an undo, the lines taken back cannot come again.")
	fresh := 0.84
	run, ed, shown = open()
	drawThree(shown)
	shotLabel(d, ed, "Undo").click()
	still(d, d.Rect(ed))
	drawShotLine(d, shown, fresh)
	shotLabel(d, ed, "Redo").click()
	still(d, d.Rect(ed))
	d.Key("Control", "Shift", "z")
	still(d, d.Rect(ed))
	img = finishEditorOK(d, run, ed)
	expectShotLines(d, img, []float64{lines[0], lines[1], fresh}, []float64{lines[2]})

	d.step("When there is nothing to take back or bring again, the button is faded and does nothing.")
	run, ed, shown = open()
	undoRect := shotLabel(d, ed, "Undo").wait()
	redoRect := shotLabel(d, ed, "Redo").wait()
	movePointerAway(d, shown)
	empty := still(d, d.Rect(ed))
	undoOff, redoOff := wordContrast(empty, undoRect), wordContrast(empty, redoRect)
	shotLabel(d, ed, "Undo").click()
	shotLabel(d, ed, "Redo").click()
	movePointerAway(d, shown)
	empty = still(d, d.Rect(ed))
	green := shotGreenIn(d, d.Rect(ed))
	if !redBoundsIn(empty, green, 30).Empty() {
		d.fail("no line from the faded buttons", fmt.Sprint(redBoundsIn(empty, green, 30)))
	}

	drawShotLine(d, shown, 0.4)
	movePointerAway(d, shown)
	one := still(d, d.Rect(ed))
	undoOn, redoStill := wordContrast(one, undoRect), wordContrast(one, redoRect)
	if undoOn < undoOff+20 {
		d.fail("Undo darker than when it was faded", fmt.Sprintf("%d, was %d", undoOn, undoOff))
	}
	if redoStill > undoOn-20 {
		d.fail("Redo still faded while there is nothing to bring again", fmt.Sprintf("%d, Undo %d", redoStill, undoOn))
	}
	shotLabel(d, ed, "Undo").click()
	movePointerAway(d, shown)
	one = still(d, d.Rect(ed))
	undoStill, redoOn := wordContrast(one, undoRect), wordContrast(one, redoRect)
	if undoStill > undoOn-20 {
		d.fail("Undo faded again when there is nothing to take back", fmt.Sprintf("%d, was %d", undoStill, undoOn))
	}
	if redoOn < redoOff+20 {
		d.fail("Redo darker when there is a line to bring again", fmt.Sprintf("%d, was %d", redoOn, redoOff))
	}
	shotLabel(d, ed, "Redo").click()
	still(d, d.Rect(ed))
	img = finishEditorOK(d, run, ed)
	expectShotLines(d, img, []float64{0.4}, nil)
}

var (
	shotSwatches = []color.RGBA{
		{0xff, 0xff, 0xff, 0xff}, {0xd0, 0xd0, 0xd0, 0xff}, {0x80, 0x80, 0x80, 0xff},
		{0x40, 0x40, 0x40, 0xff}, {0x00, 0x00, 0x00, 0xff}, {0xe5, 0x48, 0x4d, 0xff},
		{0xf7, 0x6b, 0x15, 0xff}, {0xff, 0xc5, 0x3d, 0xff}, {0x46, 0xa7, 0x58, 0xff},
		{0x12, 0xa5, 0x94, 0xff}, {0x8f, 0xc7, 0xff, 0xff}, {0x3e, 0x63, 0xdd, 0xff},
		{0x8e, 0x4e, 0xc6, 0xff}, {0xd6, 0x40, 0x9f, 0xff},
	}
	shotBlue   = color.RGBA{0x3e, 0x63, 0xdd, 0xff}
	shotOrange = color.RGBA{0xf7, 0x6b, 0x15, 0xff}
	shotTyped  = color.RGBA{0xff, 0x00, 0xff, 0xff}
)

// shotSwatchRowNow finds the row of small swatch squares of the open picker; false when it is closed.
func shotSwatchRowNow(d *desktop, editor xproto.Window) (image.Rectangle, bool) {
	img := d.Grab(d.Rect(editor))
	type hit struct {
		c color.RGBA
		r image.Rectangle
	}
	var hits []hit
	for _, c := range shotSwatches {
		for _, r := range colorRegions(img, c, 4, 100) {
			if r.Dx() >= 10 && r.Dx() <= 26 && r.Dy() >= 10 && r.Dy() <= 26 && abs(r.Dx()-r.Dy()) <= 4 {
				hits = append(hits, hit{c, r})
			}
		}
	}
	var best image.Rectangle
	bestColors, bestHits := 0, 0
	for i := range hits {
		cy := mid(hits[i].r).Y
		seen := map[color.RGBA]bool{}
		var box image.Rectangle
		n := 0
		for _, h := range hits {
			if abs(mid(h.r).Y-cy) <= 4 {
				seen[h.c] = true
				box = box.Union(h.r)
				n++
			}
		}
		if len(seen) > bestColors || len(seen) == bestColors && n > bestHits {
			bestColors, bestHits, best = len(seen), n, box
		}
	}
	return best, bestColors >= 5
}

func waitPickerOpen(d *desktop, editor xproto.Window) image.Rectangle {
	d.Helper()
	return waitFor(d, "the colour picker opens", func() (image.Rectangle, string, bool) {
		r, ok := shotSwatchRowNow(d, editor)
		return r, "no swatches", ok
	})
}

func waitPickerGone(d *desktop, editor xproto.Window) {
	d.Helper()
	waitFor(d, "the colour picker closes", func() (bool, string, bool) {
		_, ok := shotSwatchRowNow(d, editor)
		return true, "the swatches are still there", !ok
	})
}

func shotPickerText(d *desktop, editor xproto.Window) string {
	var b strings.Builder
	for _, w := range readShotWords(d, editor) {
		b.WriteString(norm(w.text))
	}
	return b.String()
}

// waitPickerHex waits until the hex field of the picker shows want.
func waitPickerHex(d *desktop, editor xproto.Window, sw image.Rectangle, want string) string {
	d.Helper()
	var text string
	waitFor(d, "the picker hex field shows "+want, func() (bool, string, bool) {
		text = shotPickerText(d, editor)
		field := image.Rect(sw.Min.X, sw.Min.Y+28, sw.Min.X+126, sw.Min.Y+60).Intersect(d.Rect(editor))
		if crop := shotCropText(d, field); crop != "" {
			text += "|" + crop
		}
		return true, text, strings.Contains(text, want)
	})
	return text
}

// shotCropText reads text from one part of the screen, with the same enlargement as readShotWords.
func shotCropText(d *desktop, r image.Rectangle) string {
	img := d.Grab(r)
	if img.Rect.Empty() {
		return ""
	}
	big := image.NewRGBA(image.Rect(0, 0, img.Rect.Dx()*4, img.Rect.Dy()*4))
	for y := 0; y < big.Rect.Dy(); y++ {
		for x := 0; x < big.Rect.Dx(); x++ {
			big.SetRGBA(x, y, img.RGBAAt(img.Rect.Min.X+x/4, img.Rect.Min.Y+y/4))
		}
	}
	var picture bytes.Buffer
	_ = png.Encode(&picture, big)
	cmd := exec.Command("tesseract", "stdin", "stdout", "--psm", "7")
	cmd.Stdin = &picture
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return norm(string(out))
}

// shotPickerWord finds a word of the picker by OCR: Done is unique, and Undo is the one next to it.
func shotPickerWord(d *desktop, editor xproto.Window, label string) (image.Rectangle, bool) {
	words := readShotWords(d, editor)
	var done *shotWordBox
	for i := range words {
		if norm(words[i].text) == "done" {
			done = &words[i]
			break
		}
	}
	if done == nil {
		return image.Rectangle{}, false
	}
	if norm(label) == "done" {
		return done.rect, true
	}
	var best image.Rectangle
	dist := 1 << 30
	for _, w := range words {
		if norm(w.text) != norm(label) {
			continue
		}
		if abs(mid(w.rect).Y-mid(done.rect).Y) > max(6, done.rect.Dy()) {
			continue
		}
		if w.rect.Min.X >= done.rect.Min.X {
			continue
		}
		if sep := done.rect.Min.X - w.rect.Max.X; sep < dist {
			dist, best = sep, w.rect
		}
	}
	if dist == 1<<30 {
		return image.Rectangle{}, false
	}
	return best, true
}

func clickPickerWord(d *desktop, editor xproto.Window, label string) {
	d.Helper()
	r := waitFor(d, "the "+label+" button of the picker", func() (image.Rectangle, string, bool) {
		r, ok := shotPickerWord(d, editor, label)
		return r, "not found", ok
	})
	d.Click(mid(r).X, mid(r).Y, left)
}

func shotHueBucket(c color.RGBA) (int, bool) {
	r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
	hi, lo := max(r, g, b), min(r, g, b)
	if hi < 0.3 || hi-lo < 0.25*hi {
		return 0, false
	}
	d := hi - lo
	var h float64
	switch hi {
	case r:
		h = math.Mod((g-b)/d+6, 6)
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return int(h/6*12) % 12, true
}

// shotHueBarNow finds the thin rainbow strip above the swatches of the picker.
func shotHueBarNow(d *desktop, editor xproto.Window, sw image.Rectangle) (image.Rectangle, bool) {
	img := d.Grab(d.Rect(editor))
	x0, x1 := sw.Min.X+4, sw.Max.X-4
	if x1-x0 < 20 {
		return image.Rectangle{}, false
	}
	hues := func(y int) int {
		seen := map[int]bool{}
		for x := x0; x < x1; x += 4 {
			if c, ok := shotHueBucket(img.RGBAAt(x, y)); ok {
				seen[c] = true
			}
		}
		return len(seen)
	}
	var best image.Rectangle
	start := -1
	for y := max(img.Rect.Min.Y, sw.Min.Y-120); y < sw.Min.Y; y++ {
		bar := hues(y) >= 6
		if bar && start < 0 {
			start = y
		}
		if !bar && start >= 0 {
			r := image.Rect(x0, start, x1, y)
			if r.Dy() > best.Dy() {
				best = r
			}
			start = -1
		}
	}
	if start >= 0 {
		r := image.Rect(x0, start, x1, sw.Min.Y)
		if r.Dy() > best.Dy() {
			best = r
		}
	}
	return best, best.Dy() >= 4
}

// shotSquareNow finds the large hue and saturation square above the hue bar.
func shotSquareNow(d *desktop, editor xproto.Window, sw image.Rectangle) (image.Rectangle, bool) {
	img := d.Grab(d.Rect(editor))
	x0, x1 := sw.Min.X+4, sw.Max.X-4
	if x1-x0 < 20 {
		return image.Rectangle{}, false
	}
	varied := func(y int) bool {
		rmin, rmax, gmin, gmax, bmin, bmax := 255, 0, 255, 0, 255, 0
		for x := x0; x < x1; x += 4 {
			c := img.RGBAAt(x, y)
			rmin, rmax = min(rmin, int(c.R)), max(rmax, int(c.R))
			gmin, gmax = min(gmin, int(c.G)), max(gmax, int(c.G))
			bmin, bmax = min(bmin, int(c.B)), max(bmax, int(c.B))
		}
		return max(rmax-rmin, gmax-gmin, bmax-bmin) > 40
	}
	var best image.Rectangle
	start := -1
	for y := max(img.Rect.Min.Y, sw.Min.Y-300); y < sw.Min.Y; y++ {
		v := varied(y)
		if v && start < 0 {
			start = y
		}
		if !v && start >= 0 {
			if r := image.Rect(x0, start, x1, y); r.Dy() >= 40 && r.Dy() > best.Dy() {
				best = r
			}
			start = -1
		}
	}
	if start >= 0 {
		if r := image.Rect(x0, start, x1, sw.Min.Y); r.Dy() >= 40 && r.Dy() > best.Dy() {
			best = r
		}
	}
	return best, !best.Empty()
}

// shotPickerBarBelowHue reports a bar that changes across its width between the hue bar and the swatches:
// the transparency bar. Plain picker background is the same across a row.
func shotPickerBarBelowHue(d *desktop, editor xproto.Window, hue, sw image.Rectangle) bool {
	img := d.Grab(d.Rect(editor))
	x0, x1 := sw.Min.X+4, sw.Max.X-4
	for y := max(img.Rect.Min.Y, hue.Max.Y+2); y < min(img.Rect.Max.Y, sw.Min.Y-2); y++ {
		rmin, rmax, gmin, gmax, bmin, bmax := 255, 0, 255, 0, 255, 0
		for x := x0; x < x1; x++ {
			c := img.RGBAAt(x, y)
			rmin, rmax = min(rmin, int(c.R)), max(rmax, int(c.R))
			gmin, gmax = min(gmin, int(c.G)), max(gmax, int(c.G))
			bmin, bmax = min(bmin, int(c.B)), max(bmax, int(c.B))
		}
		if max(rmax-rmin, gmax-gmin, bmax-bmin) > 30 {
			return true
		}
	}
	return false
}

func clickSwatch(d *desktop, editor xproto.Window, sw image.Rectangle, c color.RGBA) {
	d.Helper()
	r := waitFor(d, "the swatch in the picker", func() (image.Rectangle, string, bool) {
		for _, r := range colorRegions(d.Grab(sw.Inset(-2)), c, 5, 80) {
			return r, "", true
		}
		return image.Rectangle{}, "not found", false
	})
	d.Click(mid(r).X, mid(r).Y, left)
}

// shotColourPatch is the button of the current colour at the left of the panel.
func shotColourPatch(d *desktop, editor xproto.Window) image.Rectangle {
	d.Helper()
	undo, band := panelRow(d, editor)
	scan := image.Rect(band.Min.X, band.Min.Y, undo.Min.X, band.Max.Y)
	img := d.Grab(scan)
	bg := commonColor(img)
	lit := func(x, y int) bool { return colorDiff(img.RGBAAt(x, y), bg) > 24 }
	for x := scan.Min.X; x < scan.Max.X; {
		if !lit(x, (scan.Min.Y+scan.Max.Y)/2) {
			// A patch may sit a little off the middle; scan the column too.
			column := false
			for y := scan.Min.Y; y < scan.Max.Y; y++ {
				if lit(x, y) {
					column = true
					break
				}
			}
			if !column {
				x++
				continue
			}
		}
		start, end, gap := x, x, 0
		for x++; x < scan.Max.X; x++ {
			column := false
			for y := scan.Min.Y; y < scan.Max.Y; y++ {
				if lit(x, y) {
					column = true
					break
				}
			}
			if column {
				end, gap = x+1, 0
			} else {
				gap++
				if gap > 2 {
					break
				}
			}
		}
		if end-start >= 6 {
			minY, maxY := scan.Max.Y, scan.Min.Y
			for xx := start; xx < end; xx++ {
				for y := scan.Min.Y; y < scan.Max.Y; y++ {
					if lit(xx, y) {
						minY, maxY = min(minY, y), max(maxY, y)
					}
				}
			}
			return image.Rect(start, minY, end, maxY+1)
		}
	}
	d.fail("the colour button at the left of the panel", "no coloured patch")
	return image.Rectangle{}
}

func shotPanelColour(d *desktop, editor xproto.Window) color.RGBA {
	d.Helper()
	p := shotColourPatch(d, editor)
	c := d.Grab(p).RGBAAt(mid(p).X, mid(p).Y)
	c.A = 255
	return c
}

func expectShotColours(d *desktop, img *image.RGBA, want map[float64]color.RGBA, tol int) {
	d.Helper()
	green := savedGreen(img)
	if green.Empty() {
		d.fail("the green test window in the saved picture", "no green")
	}
	runs := lineRuns(img, green, green.Min.X+green.Dx()/2)
	if len(runs) != len(want) {
		d.fail(fmt.Sprintf("%d lines, not %d", len(want), len(runs)), fmt.Sprint(runs))
	}
	for fy, c := range want {
		y := green.Min.Y + int(math.Round(fy*float64(green.Dy())))
		r, ok := runNear(runs, y, 4)
		if !ok {
			d.fail(fmt.Sprintf("a line at %d", y), fmt.Sprint(runs))
		}
		got := img.RGBAAt(green.Min.X+green.Dx()/2, (r.Min.Y+r.Max.Y)/2)
		if !colorNear(got, c, tol) {
			d.fail(fmt.Sprintf("the line at %d in colour %v", y, c), fmt.Sprint(got))
		}
	}
}

// shotPickerBox is the sheet of the picker around its swatches, as the settings picker lays it out.
func shotPickerBox(sw image.Rectangle) image.Rectangle {
	return image.Rect(sw.Min.X-16, sw.Min.Y-206, sw.Max.X+17, sw.Min.Y+82)
}

// shotOutsidePoint is a point of the shown picture far from the picker.
func shotOutsidePoint(shown, box image.Rectangle) (image.Point, int) {
	grow := box.Inset(-4)
	inner := shown.Inset(4)
	best, bestD := image.Point{}, -1
	for y := inner.Min.Y; y < inner.Max.Y; y += 3 {
		for x := inner.Min.X; x < inner.Max.X; x += 3 {
			p := image.Pt(x, y)
			if p.In(grow) {
				continue
			}
			dx := max(grow.Min.X-p.X, p.X-(grow.Max.X-1), 0)
			dy := max(grow.Min.Y-p.Y, p.Y-(grow.Max.Y-1), 0)
			if d := max(dx, dy); d > bestD {
				bestD, best = d, p
			}
		}
	}
	return best, bestD
}

// spec: shot/colour
func TestShotColour(t *testing.T) {
	clientSize := image.Pt(500, 180) // shorter than the picker, wide enough to click outside it
	p := newShotDesk(t, clientSize)
	d := p.d
	open := func() (*shotRun, xproto.Window, image.Rectangle) {
		p.activate()
		clearShots(d)
		run := launchShot(d, "-window")
		ed := waitEditor(d)
		shown := waitShotGreen(d, ed)
		if abs(shown.Dx()-clientSize.X) > 1 || abs(shown.Dy()-clientSize.Y) > 1 {
			d.fail(fmt.Sprintf("the small picture shown at its own size %v", clientSize), fmt.Sprint(shown.Size()))
		}
		return run, ed, shown
	}
	openPicker := func(ed xproto.Window, shown image.Rectangle) image.Rectangle {
		d.Helper()
		movePointerAway(d, shown)
		cb := shotColourPatch(d, ed)
		d.Click(mid(cb).X, mid(cb).Y, left)
		return waitPickerOpen(d, ed)
	}
	closePickerDone := func(ed xproto.Window) {
		d.Helper()
		clickPickerWord(d, ed, "Done")
		waitPickerGone(d, ed)
	}

	d.step("When the user clicks the colour in the editor, the settings picker opens with the current colour and no transparency.")
	run, ed, shown := open()
	cb := colourButton(d, ed)
	d.Click(mid(cb).X, mid(cb).Y, left)
	sw := waitPickerOpen(d, ed)
	text := waitPickerHex(d, ed, sw, "e5484d")
	if strings.Contains(text, "e5484dff") {
		d.fail("the hex field of the picker without transparency, #e5484d", text)
	}
	hue := waitFor(d, "the hue bar of the picker", func() (image.Rectangle, string, bool) {
		r, ok := shotHueBarNow(d, ed, sw)
		return r, "not found", ok
	})
	if shotPickerBarBelowHue(d, ed, hue, sw) {
		d.fail("no transparency bar in the picker", "a bar below the hue bar")
	}
	d.Key("Escape")
	waitPickerGone(d, ed)
	cancelEditorEsc(d, run)

	d.step("When the user chooses a colour or a swatch in the picker, the next lines get it and older lines keep theirs.")
	run, ed, shown = open()
	drawShotLine(d, shown, 0.22)
	sw = openPicker(ed, shown)
	sq := waitFor(d, "the colour square of the picker", func() (image.Rectangle, string, bool) {
		r, ok := shotSquareNow(d, ed, sw)
		return r, "not found", ok
	})
	pick := image.Pt(sq.Min.X+int(float64(sq.Dx())*0.75), sq.Min.Y+int(float64(sq.Dy())*0.5))
	d.Click(pick.X, pick.Y, left)
	still(d, d.Rect(ed))
	closePickerDone(ed)
	movePointerAway(d, shown)
	still(d, d.Rect(ed))
	chosen := shotPanelColour(d, ed)
	if colorDiff(chosen, shotRed) <= 24 {
		d.fail("the colour button changed from red", fmt.Sprint(chosen))
	}
	drawShotLine(d, shown, 0.5)
	sw = openPicker(ed, shown)
	clickSwatch(d, ed, sw, shotBlue)
	still(d, d.Rect(ed))
	closePickerDone(ed)
	drawShotLine(d, shown, 0.8)
	img := finishEditorOK(d, run, ed)
	expectShotColours(d, img, map[float64]color.RGBA{
		0.22: shotRed,
		0.5:  chosen,
		0.8:  shotBlue,
	}, 26)

	d.step("When the user types a colour in the picker, it works as in the settings.")
	run, ed, shown = open()
	drawShotLine(d, shown, 0.25)
	sw = openPicker(ed, shown)
	keySym(d, keyHome)
	for range 7 {
		keySym(d, keyDelete)
	}
	d.Type("#ff00ff")
	still(d, d.Rect(ed))
	closePickerDone(ed)
	drawShotLine(d, shown, 0.6)
	img = finishEditorOK(d, run, ed)
	expectShotColours(d, img, map[float64]color.RGBA{
		0.25: shotRed,
		0.6:  shotTyped,
	}, 26)

	d.step("When the user clicks Done or presses Escape, the picker closes and the chosen colour stays.")
	run, ed, shown = open()
	drawShotLine(d, shown, 0.2)
	sw = openPicker(ed, shown)
	clickSwatch(d, ed, sw, shotBlue)
	still(d, d.Rect(ed))
	closePickerDone(ed)
	if _, ok := editorWindow(d); !ok {
		d.fail("the editor stays open after Done", "no editor")
	}
	drawShotLine(d, shown, 0.5)
	sw = openPicker(ed, shown)
	clickSwatch(d, ed, sw, shotOrange)
	still(d, d.Rect(ed))
	d.Key("Escape")
	waitPickerGone(d, ed)
	if _, ok := editorWindow(d); !ok {
		d.fail("the editor stays open after Escape closes the picker", "no editor")
	}
	drawShotLine(d, shown, 0.8)
	img = finishEditorOK(d, run, ed)
	expectShotColours(d, img, map[float64]color.RGBA{
		0.2: shotRed,
		0.5: shotBlue,
		0.8: shotOrange,
	}, 26)

	d.step("When the user clicks Undo in the picker, the colour goes back to the one from before it was opened.")
	run, ed, shown = open()
	sw = openPicker(ed, shown)
	clickSwatch(d, ed, sw, shotBlue)
	closePickerDone(ed)
	drawShotLine(d, shown, 0.25)
	sw = openPicker(ed, shown)
	clickSwatch(d, ed, sw, shotOrange)
	still(d, d.Rect(ed))
	clickPickerWord(d, ed, "Undo")
	still(d, d.Rect(ed))
	closePickerDone(ed)
	drawShotLine(d, shown, 0.6)
	img = finishEditorOK(d, run, ed)
	expectShotColours(d, img, map[float64]color.RGBA{
		0.25: shotBlue,
		0.6:  shotBlue,
	}, 26)

	d.step("When the picker is open, a click outside it closes it and does not act on the editor.")
	run, ed, shown = open()
	sw = openPicker(ed, shown)
	at, away := shotOutsidePoint(shown, shotPickerBox(sw))
	if away < 12 {
		d.fail("room on the editor outside the picker", fmt.Sprintf("%d pixels", away))
	}
	d.Click(at.X, at.Y, left)
	waitPickerGone(d, ed)
	if _, ok := editorWindow(d); !ok {
		d.fail("the editor stays open after a click outside the picker", "no editor")
	}
	if files := shotFiles(d); len(files) != 0 {
		d.fail("no file before OK", fmt.Sprint(files))
	}
	img = finishEditorOK(d, run, ed)
	green := savedGreen(img)
	if !markBoundsIn(img, green).Empty() {
		d.fail("no mark from a click outside the picker", fmt.Sprint(markBoundsIn(img, green)))
	}
}
