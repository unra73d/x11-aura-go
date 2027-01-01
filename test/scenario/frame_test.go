package scenario

import (
	"cmp"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/test/desk"
)

// fail stops the scenario with the step, the expectation, and what was there.
func (d *desktop) fail(expected, actual string) {
	d.Helper()
	step := cmp.Or(d.stepName, "(no step)")
	d.Screen.Picture("failed " + step)
	d.Fatalf("%s: expected %s, got %s", step, expected, actual)
}

// file is a file of a fake program, a device, a test widget, or the config.
type file struct {
	d          *desktop
	name, path string
}

func (d *desktop) file(name string) *file {
	return &file{d, name, filepath.Join(d.home, "files", name)}
}

// cfg is a file of ~/.config/aura, such as dock or panel.
func (d *desktop) cfg(name string) *file {
	return &file{d, "config " + name, filepath.Join(d.home, ".config/aura", name)}
}
func (f *file) text() string {
	b, _ := os.ReadFile(f.path)
	return string(b)
}

// expect waits until the text of the file passes ok.
func (f *file) expect(what string, ok func(got string) bool) {
	waitFor(f.d, "file "+f.name+" "+what, func() (bool, string, bool) {
		got := f.text()
		return true, fmt.Sprintf("%q", got), ok(got)
	})
}
func (f *file) is(want string) {
	f.expect(fmt.Sprintf("is %q", want), func(got string) bool { return strings.TrimSpace(got) == want })
}
func (f *file) has(part string) {
	f.expect(fmt.Sprintf("has %q", part), func(got string) bool { return strings.Contains(got, part) })
}
func (f *file) hasNot(part string) {
	f.expect(fmt.Sprintf("has not %q", part), func(got string) bool { return !strings.Contains(got, part) })
}

// replace changes the text of the file, as a person does with an editor.
func (f *file) replace(old, new string) { f.set(strings.ReplaceAll(f.text(), old, new)) }
func (f *file) set(text string) {
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	f.d.write(f.path, []byte(text), 0o644)
}
func (f *file) remove() {
	f.d.must(os.RemoveAll(f.path))
}

// thing is something on the screen: a widget, a row, a tooltip, a bar, or a window.
type thing struct {
	d    *desktop
	desc string
	find func() (image.Rectangle, bool)
}

// waitFor tries until ok, and fails with expected and actual when time runs out.
func waitFor[T any](d *desktop, expected string, try func() (T, string, bool)) T {
	for end := time.Now().Add(cmp.Or(d.limit, 3*time.Second)); ; time.Sleep(100 * time.Millisecond) {
		value, actual, ok := try()
		if ok {
			return value
		}
		if time.Now().After(end) {
			d.fail(expected, actual)
		}
	}
}
func mid(r image.Rectangle) image.Point          { return image.Pt((r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2) }
func (x *thing) locate() (image.Rectangle, bool) { return x.find() }
func (x *thing) wait() image.Rectangle {
	return waitFor(x.d, "thing "+x.desc+" is there", func() (image.Rectangle, string, bool) {
		r, ok := x.locate()
		return r, "not found", ok
	})
}
func (x *thing) isThere() { x.wait() }
func (x *thing) isGone() {
	time.Sleep(500 * time.Millisecond)
	waitFor(x.d, "thing "+x.desc+" is gone", func() (bool, string, bool) {
		r, ok := x.locate()
		return true, "at " + r.String(), !ok
	})
}

// changes does something to the thing, and waits until its picture is not what it was before.
func (x *thing) changes(do func()) {
	before := x.d.Grab(x.wait())
	do()
	waitFor(x.d, "thing "+x.desc+" changes", func() (bool, string, bool) {
		r, ok := x.locate()
		return true, "the same", ok && pixelsDifferent(before, x.d.Grab(r)) > 0
	})
}

// relate waits until x and y are in the relation that ok tells.
func (x *thing) relate(y *thing, what string, ok func(a, b image.Rectangle) bool) {
	waitFor(x.d, x.desc+" "+what+" "+y.desc, func() (bool, string, bool) {
		a, okA := x.locate()
		b, okB := y.locate()
		return true, fmt.Sprintf("%v and %v", a, b), okA && okB && ok(a, b)
	})
}

// isLeftOf: x ends before y begins.
func (x *thing) isLeftOf(y *thing) {
	x.relate(y, "is left of", func(a, b image.Rectangle) bool { return a.Max.X <= b.Min.X })
}

// isAbove: x ends before y begins, from top to bottom.
func (x *thing) isAbove(y *thing) {
	x.relate(y, "is above", func(a, b image.Rectangle) bool { return a.Max.Y <= b.Min.Y })
}

// isInside: x lies wholly inside y.
func (x *thing) isInside(y *thing) {
	x.relate(y, "is inside", func(a, b image.Rectangle) bool { return a.In(b) })
}

const left, middle, right byte = 1, 2, 3

// click presses a button, the left one unless another is given, on the middle of the thing.
func (x *thing) click(button ...byte) {
	p := mid(x.wait())
	x.d.Click(p.X, p.Y, append(button, left)[0])
}

// dragTo holds the thing, moves it to another thing or to a place of the screen, and lets it go there.
func (x *thing) dragTo(y *thing) { drag(x.d, mid(x.wait()), mid(y.wait())) }

// scroll turns the wheel n steps as the hand goes; the button depends on the natural scrolling of the test pointer.
func (x *thing) scroll(up bool, n int) {
	p := mid(x.wait())
	button := byte(5)
	if up != x.d.pointer().natural() {
		button = 4
	}
	for range n {
		x.d.Click(p.X, p.Y, button)
	}
}
func (x *thing) point() {
	p := mid(x.wait())
	x.d.Move(p.X, p.Y)
}

// tipShows points away and back at x until the text s is on the screen: a tooltip comes when the pointer comes in.
func (x *thing) tipShows(s string) {
	away, t := x.d.at(0.5, 0.5), x.d.text(s)
	waitFor(x.d, "the tooltip says "+s, func() (bool, string, bool) {
		away.point()
		x.point()
		_, ok := t.locate()
		return ok, "no such text", ok
	})
}

// between is the place halfway between the middles of x and y.
func (x *thing) between(y *thing) *thing {
	return &thing{d: x.d, desc: "the place between " + x.desc + " and " + y.desc, find: func() (image.Rectangle, bool) {
		a, okA := x.locate()
		b, okB := y.locate()
		return image.Rectangle{Min: mid(a), Max: mid(b)}, okA && okB
	}}
}

// third is the left, centre or right third of x.
func (x *thing) third(zone string) *thing {
	return &thing{d: x.d, desc: zone + " third of " + x.desc, find: func() (image.Rectangle, bool) {
		r, ok := x.locate()
		i := map[string]int{"left": 0, "center": 1, "right": 2}[zone]
		w := r.Dx() / 3
		return image.Rect(r.Min.X+i*w, r.Min.Y, r.Min.X+(i+1)*w, r.Max.Y), ok
	}}
}

// at is a place of the screen, as fractions of its width and height.
func (d *desktop) at(fx, fy float64) *thing {
	return &thing{d: d, desc: "the place", find: func() (image.Rectangle, bool) {
		s := d.Grab(image.Rect(0, 0, 1<<15, 1<<15)).Rect
		p := image.Pt(s.Min.X+int(float64(s.Dx())*fx), s.Min.Y+int(float64(s.Dy())*fy))
		return image.Rectangle{Min: p, Max: p.Add(image.Pt(1, 1))}, true
	}}
}

func (x *thing) clickAt(fx, fy float64) {
	r := x.wait()
	x.d.Click(r.Min.X+int(float64(r.Dx())*fx), r.Min.Y+int(float64(r.Dy())*fy), 1)
}

var palette = map[string]color.RGBA{
	"accent":  {0x8f, 0xc7, 0xff, 255},
	"warning": {0xc8, 0x3c, 0x3c, 255},
	"red":     {0xff, 0x00, 0x00, 255},
	"green":   {0x00, 0xd0, 0x00, 255},
	"blue":    {0x00, 0x60, 0xff, 255},
	"yellow":  {0xff, 0xe0, 0x00, 255},
	"purple":  {0x90, 0x00, 0xe0, 255},
	"cyan":    {0x00, 0xc0, 0xc0, 255},
	"magenta": {0xff, 0x00, 0xff, 255},
	"orange":  {0xff, 0x80, 0x00, 255},
}

// colour finds a patch of a named colour in the bar, a tooltip, a menu or a popup.
func (d *desktop) colour(name string) *thing {
	c := palette[name]
	return &thing{d: d, desc: fmt.Sprintf("colour %q", name), find: func() (image.Rectangle, bool) {
		for _, w := range d.Windows("aura-dock") {
			if r := colorBounds(d.Grab(d.Rect(w)), c, 16); !r.Empty() {
				return r, true
			}
		}
		return image.Rectangle{}, false
	}}
}

// colour finds a patch of a named colour inside this thing, such as one copy of a widget in a bar.
func (x *thing) colour(name string) *thing {
	c := palette[name]
	return &thing{d: x.d, desc: x.desc + " " + name + " patch", find: func() (image.Rectangle, bool) {
		r, ok := x.locate()
		if !ok {
			return image.Rectangle{}, false
		}
		b := colorBounds(x.d.Grab(r), c, 16)
		return b, !b.Empty()
	}}
}

// copies are all the patches of one colour inside a thing: the copies of a widget.
type copies struct {
	x    *thing
	name string
}

func (x *thing) colours(name string) *copies { return &copies{x, name} }

// count waits until there are n patches. With 0 it lets the desktop come to rest first, as isGone does.
func (c *copies) count(n int) {
	if n == 0 {
		time.Sleep(500 * time.Millisecond)
	}
	waitFor(c.x.d, fmt.Sprintf("%d %s patches in %s", n, c.name, c.x.desc), func() (bool, string, bool) {
		got := 0
		if r, ok := c.x.locate(); ok {
			got = len(colorRegions(c.x.d.Grab(r), palette[c.name], 16, 20))
		}
		return true, fmt.Sprint(got), got == n
	})
}

var nonAlnum = regexp.MustCompile("[^a-z0-9]+")

// norm keeps only letters and digits, in lower case, with single spaces.
func norm(s string) string {
	return strings.TrimSpace(nonAlnum.ReplaceAllString(strings.ToLower(s), " "))
}

// text finds a line of text on a bar or in the settings window that contains s. Its box is the whole line.
func (d *desktop) text(s string) *thing {
	return d.read(s, func(l desk.Line) image.Rectangle { return l.Rect })
}

// word is text with the box of its letters only, so that its place on the bar can be told.
func (d *desktop) word(s string) *thing {
	return d.read(s, func(l desk.Line) image.Rectangle { return l.Ink })
}

// faintText is text that is faded or dim, such as a busy row of a menu, so a person can read it while plain OCR
// misses it.
func (d *desktop) faintText(s string) *thing {
	return d.readWith(s, func(l desk.Line) image.Rectangle { return l.Rect }, ocrLinesFaint)
}

// read is the line of text that contains s, without its spaces: OCR often joins or splits words. It reads the dock,
// the panel, the window menu, the settings, the search bar and the swarm of names.
func (d *desktop) read(s string, box func(desk.Line) image.Rectangle) *thing {
	return d.readWith(s, box, ocrLines)
}

func (d *desktop) readWith(s string, box func(desk.Line) image.Rectangle, ocr func(*image.RGBA, string) ([]desk.Line, error)) *thing {
	q := strings.ReplaceAll(norm(s), " ", "")
	return &thing{d: d, desc: fmt.Sprintf("text %q", s), find: func() (image.Rectangle, bool) {
		var windows []xproto.Window
		for _, class := range []string{"aura-dock", "aura-settings", "aura-run", "aura-run-swarm", "aura-menu"} {
			windows = append(windows, d.Windows(class)...)
		}
		for _, w := range windows {
			img := d.Grab(d.Rect(w))
			for _, psm := range []string{"6", "11"} {
				lines, err := ocr(img, psm)
				d.must(err)
				for _, line := range lines {
					if strings.Contains(strings.ReplaceAll(norm(line.Text), " ", ""), q) {
						return box(line), true
					}
				}
			}
		}
		return image.Rectangle{}, false
	}}
}

// edge is the biggest bar window at an edge of the screen: the panel at the top, the dock at the bottom.
func (d *desktop) edge(desc string, atEdge func(r, screen image.Rectangle) bool) *thing {
	return &thing{d: d, desc: desc, find: func() (image.Rectangle, bool) {
		screen := d.Grab(image.Rect(0, 0, 1<<15, 1<<15)).Rect
		var best image.Rectangle
		for _, w := range d.Windows("aura-dock") {
			if r := d.Rect(w); atEdge(r, screen) && r.Dx()*r.Dy() > best.Dx()*best.Dy() {
				best = r
			}
		}
		return best, !best.Empty()
	}}
}

// widget is the biggest bar window at the top or bottom edge of the screen.
func (d *desktop) widget() *thing {
	return d.edge("the widget", func(r, s image.Rectangle) bool { return r.Min.Y <= s.Min.Y+1 || r.Max.Y >= s.Max.Y-1 })
}

// bar is the panel, at the top edge of the screen, or the dock, at the bottom edge.
func (d *desktop) bar(name string) *thing {
	if name == "panel" {
		return d.edge("the panel", func(r, s image.Rectangle) bool { return r.Min.Y <= s.Min.Y+1 })
	}
	return d.edge("the dock", func(r, s image.Rectangle) bool { return r.Max.Y >= s.Max.Y-1 })
}

// place sets the widgets of one place of the panel, as a person does in the file, and makes Aura read it again.
func (d *desktop) place(zone string, items ...string) {
	cfg := d.cfg("panel")
	var lines []string
	for _, line := range strings.Split(cfg.text(), "\n") {
		if key, _, _ := strings.Cut(line, " = "); key != zone && strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	for _, w := range items {
		lines = append(lines, zone+" = "+w)
	}
	cfg.set(strings.Join(lines, "\n"))
	reload(d)
}

// setting sets a list of the settings window, through aura-mcp, as the user does, and lets the desktop come to rest.
func (d *desktop) setting(id string, values ...string) {
	d.Helper()
	d.cfg("mcp").set("access = full")
	d.mcp("settings_set", map[string]any{"id": id, "values": values})
	time.Sleep(500 * time.Millisecond) // the bars take the change after a moment, as isGone waits for the desktop to come to rest
}

// patience lets the expectations of this step wait longer, as a stopped widget takes seconds.
func (d *desktop) patience(max time.Duration) { d.limit = max }

type usage struct {
	d     *desktop
	ticks int64
}

func (d *desktop) load(over time.Duration) usage {
	time.Sleep(500 * time.Millisecond)
	before := sessionCPU(d)
	time.Sleep(over)
	return usage{d, sessionCPU(d) - before}
}

func (u usage) below(max int64) {
	if u.ticks > max {
		u.d.fail(fmt.Sprintf("at most %d ticks", max), fmt.Sprint(u.ticks))
	}
}

const up, down = true, false
