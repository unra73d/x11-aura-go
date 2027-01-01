package scenario

import (
	"fmt"
	"image"
	"image/color"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

func init() {
	if os.Getenv("AURA_SOUND_HELPER") == "1" {
		soundWindowHelper()
		os.Exit(0)
	}
}

// soundWindowHelper is another X client process, so that its window has its own process id and a child can hold
// an audio stream under it.
func soundWindowHelper() {
	class := os.Getenv("AURA_SOUND_HELPER_CLASS")
	title := os.Getenv("AURA_SOUND_HELPER_TITLE")
	mode := os.Getenv("AURA_SOUND_HELPER_MODE")
	ready := os.Getenv("AURA_SOUND_HELPER_READY")
	size := image.Pt(420, 260)
	if mode == "fixed" || mode == "dialog" {
		size = image.Pt(360, 180)
	}
	if err := ui.Prepare(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	x, err := ui.Open()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	w, _, _ := x.Normal(class, title, size, image.Pt(80, 80), nil, 0)
	switch mode {
	case "fixed":
		n := make([]uint32, 18)
		n[0] = 16 | 32 // PMinSize | PMaxSize
		n[5], n[6], n[7], n[8] = uint32(size.X), uint32(size.Y), uint32(size.X), uint32(size.Y)
		x.Set32(w, "WM_NORMAL_HINTS", xproto.AtomWmSizeHints, n...)
	case "dialog":
		parent, _ := strconv.ParseUint(os.Getenv("AURA_SOUND_HELPER_PARENT"), 10, 32)
		x.Set32(w, "WM_TRANSIENT_FOR", xproto.AtomWindow, uint32(parent))
		x.Set32(w, "_NET_WM_STATE", xproto.AtomAtom, uint32(x.Atom("_NET_WM_STATE_MODAL")))
		x.SetType(w, "DIALOG")
	}
	child := 0
	if os.Getenv("AURA_SOUND_HELPER_CHILD") == "1" {
		c := exec.Command("sleep", "100000")
		if err := c.Start(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		child = c.Process.Pid
	}
	xproto.MapWindow(x.Conn, w)
	x.Sync()
	events := x.Events()
	data := fmt.Sprintf("%d %d\n", w, child)
	if err := os.WriteFile(ready+".tmp", []byte(data), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.Rename(ready+".tmp", ready); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	for ev := range events {
		if x.Asked(ev) {
			xproto.DestroyWindow(x.Conn, w)
			x.Sync()
			return
		}
	}
}

type helperWin struct {
	d     *desktop
	w     xproto.Window
	cmd   *exec.Cmd
	pid   int
	child int
	once  sync.Once
}

func openSoundWindow(t *testing.T, d *desktop, class, title, mode string, parent xproto.Window, withChild bool) *helperWin {
	t.Helper()
	ready := filepath.Join(d.home, fmt.Sprintf("sound-helper-%d-%d", os.Getpid(), time.Now().UnixNano()))
	cmd := exec.Command(os.Args[0])
	env := append(os.Environ(),
		"AURA_SOUND_HELPER=1",
		"AURA_SOUND_HELPER_CLASS="+class,
		"AURA_SOUND_HELPER_TITLE="+title,
		"AURA_SOUND_HELPER_MODE="+mode,
		"AURA_SOUND_HELPER_READY="+ready,
	)
	if parent != 0 {
		env = append(env, "AURA_SOUND_HELPER_PARENT="+strconv.FormatUint(uint64(parent), 10))
	}
	if withChild {
		env = append(env, "AURA_SOUND_HELPER_CHILD=1")
	}
	cmd.Env = env
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	h := &helperWin{d: d, cmd: cmd, pid: cmd.Process.Pid}
	t.Cleanup(h.stop)
	var w xproto.Window
	var child int
	d.until(fmt.Sprintf("the helper window %q", title), func() bool {
		b, err := os.ReadFile(ready)
		if err != nil {
			return false
		}
		f := strings.Fields(string(b))
		if len(f) != 2 {
			return false
		}
		wid, err := strconv.ParseUint(f[0], 10, 32)
		if err != nil {
			return false
		}
		cpid, err := strconv.Atoi(f[1])
		if err != nil {
			return false
		}
		w, child = xproto.Window(wid), cpid
		return true
	})
	h.w, h.child = w, child
	d.until(fmt.Sprintf("the helper window %q is framed", title), func() bool { return framed(d.X, w) })
	return h
}

func (h *helperWin) stop() {
	h.once.Do(func() {
		if h.child > 0 {
			if p, err := os.FindProcess(h.child); err == nil {
				p.Kill()
			}
		}
		if h.cmd.Process != nil {
			h.cmd.Process.Kill()
		}
		h.cmd.Wait()
	})
}

type fakeStream struct {
	id    int
	kind  string // "out" or "in"
	pid   int
	state string // "running", "paused" or "stopped"
	key   string
	muted bool
}

func (d *desktop) resetPw() {
	dir := filepath.Join(d.home, "files", "pw")
	d.must(os.MkdirAll(dir, 0o755))
	for _, name := range []string{"remembered", "calls", "cli-args", "fail"} {
		os.Remove(filepath.Join(dir, name))
	}
	d.setPwStreams()
}

func (d *desktop) setPwStreams(streams ...fakeStream) {
	dir := filepath.Join(d.home, "files", "pw")
	d.must(os.MkdirAll(dir, 0o755))
	var b strings.Builder
	for _, s := range streams {
		state := s.state
		if state == "" {
			state = "running"
		}
		mute := 0
		if s.muted {
			mute = 1
		}
		fmt.Fprintf(&b, "%d %s %d %s %s %d\n", s.id, s.kind, s.pid, state, s.key, mute)
	}
	tmp := filepath.Join(dir, fmt.Sprintf(".streams-%d", time.Now().UnixNano()))
	d.write(tmp, []byte(b.String()), 0o644)
	d.must(os.Rename(tmp, filepath.Join(dir, "streams")))
}

func (d *desktop) pwRemembered(key string) string {
	b, err := os.ReadFile(filepath.Join(d.home, "files", "pw", "remembered"))
	if err != nil {
		return ""
	}
	val := ""
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) >= 2 && f[0] == key {
			val = f[1]
		}
	}
	return val
}

func (d *desktop) waitPwMuted(key, want string) {
	d.until(fmt.Sprintf("the fake sound server remembers %s = %s", key, want), func() bool {
		return d.pwRemembered(key) == want
	})
}

func (d *desktop) expectPwNotMuted(keys ...string) {
	for _, key := range keys {
		if got := d.pwRemembered(key); got == "1" {
			d.fail("the stream "+key+" untouched", "muted")
		}
	}
}

func (d *desktop) pwCalls() []string {
	b, err := os.ReadFile(filepath.Join(d.home, "files", "pw", "calls"))
	if err != nil {
		return nil
	}
	var lines []string
	for _, line := range strings.Split(string(b), "\n") {
		if strings.TrimSpace(line) != "" {
			lines = append(lines, line)
		}
	}
	return lines
}

func (d *desktop) expectNoCallsFor(keys ...string) {
	for _, line := range d.pwCalls() {
		f := strings.Fields(line)
		if len(f) < 2 {
			continue
		}
		for _, key := range keys {
			if f[1] == key {
				d.fail("no mute command for "+key, line)
			}
		}
	}
}

func (d *desktop) setPwTools(on bool) {
	for _, name := range []string{"pw-dump", "pw-cli"} {
		dir := filepath.Join(d.home, "files", name)
		live, off := filepath.Join(dir, name), filepath.Join(dir, name+".off")
		var err error
		if on {
			err = os.Rename(off, live)
		} else {
			err = os.Rename(live, off)
		}
		d.must(err)
	}
}

func bringWin(d *desktop, s *screen, w xproto.Window) {
	d.X.Ask(w, "_NET_ACTIVE_WINDOW", 2, 0, 0)
	d.until("the window is active", func() bool { return s.active() == w })
}

func showTitleButtons(d *desktop, s *screen, w xproto.Window, want int) []image.Point {
	bringWin(d, s, w)
	d.Move(0, 0)
	return s.expectTitleButtons(d, w, want)
}

func clickTitleButton(d *desktop, s *screen, w xproto.Window, want, index int) {
	buttons := showTitleButtons(d, s, w, want)
	s.button(1, buttons[index])
}

func buttonCell(d *desktop, s *screen, w xproto.Window, buttons []image.Point, index int) *image.RGBA {
	r := s.rect(w)
	p := buttons[index]
	return d.Grab(image.Rect(p.X-buttonW/2+1, r.Min.Y-titleH+2, p.X+buttonW/2-1, r.Min.Y-2))
}

// buttonCrossed tells whether the button has a diagonal stroke across its icon.
func buttonCrossed(d *desktop, s *screen, w xproto.Window, buttons []image.Point, index int) bool {
	img := buttonCell(d, s, w, buttons, index)
	if img.Rect.Empty() {
		return false
	}
	counts := map[color.RGBA]int{}
	for y := img.Rect.Min.Y; y < img.Rect.Max.Y; y++ {
		for x := img.Rect.Min.X; x < img.Rect.Max.X; x++ {
			c := img.RGBAAt(x, y)
			c.A = 255
			counts[c]++
		}
	}
	var bg color.RGBA
	best := -1
	for c, n := range counts {
		if n > best {
			bg, best = c, n
		}
	}
	wpx, hpx := img.Rect.Dx(), img.Rect.Dy()
	ink := make([][]bool, hpx)
	for y := 0; y < hpx; y++ {
		ink[y] = make([]bool, wpx)
		for x := 0; x < wpx; x++ {
			c := img.RGBAAt(img.Rect.Min.X+x, img.Rect.Min.Y+y)
			if abs(int(c.R)-int(bg.R))+abs(int(c.G)-int(bg.G))+abs(int(c.B)-int(bg.B)) > 45 {
				ink[y][x] = true
			}
		}
	}
	longest := 0
	for _, sign := range []int{1, -1} {
		for c0 := -hpx; c0 < wpx+hpx; c0++ {
			run := 0
			for y := 0; y < hpx; y++ {
				c := c0 + sign*y
				hit := false
				for dx := -2; dx <= 2; dx++ {
					x := c + dx
					if x >= 0 && x < wpx && ink[y][x] {
						hit = true
						break
					}
				}
				if hit {
					run++
					if run > longest {
						longest = run
					}
				} else {
					run = 0
				}
			}
		}
	}
	return longest >= 10
}

// expectButtonIconChanged waits until the window has want title buttons and the first button has another icon
// than before.
func expectButtonIconChanged(d *desktop, s *screen, w xproto.Window, want int, before *image.RGBA) []image.Point {
	bringWin(d, s, w)
	var buttons []image.Point
	waitFor(d, fmt.Sprintf("%d title buttons with a changed first icon", want), func() (bool, string, bool) {
		d.Move(0, 0)
		buttons = s.titleButtons(d, w)
		if len(buttons) != want {
			return true, fmt.Sprint(buttons), false
		}
		diff := pixelsDifferent(before, buttonCell(d, s, w, buttons, 0))
		return true, fmt.Sprintf("first icon differs by %d pixels, buttons=%v", diff, buttons), diff > 0
	})
	return buttons
}

func expectButtonCrossed(d *desktop, s *screen, w xproto.Window, want, index int, crossed bool) []image.Point {
	bringWin(d, s, w)
	var buttons []image.Point
	waitFor(d, fmt.Sprintf("%d title buttons with button %d crossed %v", want, index, crossed), func() (bool, string, bool) {
		d.Move(0, 0)
		buttons = s.titleButtons(d, w)
		if len(buttons) != want {
			return true, fmt.Sprint(buttons), false
		}
		got := buttonCrossed(d, s, w, buttons, index)
		return true, fmt.Sprintf("crossed=%v buttons=%v", got, buttons), got == crossed
	})
	return buttons
}

func checkNoButtonText(d *desktop, s *screen, w xproto.Window, p image.Point) {
	tree, err := xproto.QueryTree(d.X.Conn, d.X.Root).Reply()
	d.must(err)
	before := len(tree.Children)
	d.Move(p.X, p.Y)
	time.Sleep(600 * time.Millisecond)
	tree, err = xproto.QueryTree(d.X.Conn, d.X.Root).Reply()
	d.must(err)
	if len(tree.Children) != before {
		d.fail("no hint or tooltip window", fmt.Sprintf("%d windows, was %d", len(tree.Children), before))
	}
	screen := d.Grab(image.Rect(0, 0, 1<<15, 1<<15)).Rect
	area := outside(s.rect(w)).Inset(-120).Intersect(screen)
	img := d.Grab(area)
	for _, psm := range []string{"6", "11"} {
		lines, err := ocrLines(img, psm)
		if err != nil {
			continue
		}
		for _, l := range lines {
			t := norm(l.Text)
			for _, word := range []string{"sound", "micro", "mute"} {
				if strings.Contains(t, word) {
					d.fail("no label or hint saying "+word, l.Text)
				}
			}
		}
	}
	d.Move(0, 0)
}

func windowGone(d *desktop, w xproto.Window) bool {
	a, err := xproto.GetWindowAttributes(d.X.Conn, w).Reply()
	return err != nil || a.MapState != xproto.MapStateViewable
}

func clickMenuButton(d *desktop, s *screen, w xproto.Window, want, index int) {
	clickTitleButton(d, s, w, want, index)
	d.until("the menu button opens the window menu", func() bool { return len(d.Windows("aura-menu")) > 0 })
	closeMenu(d, s)
}

func checkLimitedWindow(d *desktop, s *screen, class, title string, parent xproto.Window) xproto.Window {
	tmp := openSoundWindow(d.T, d, class, title, map[bool]string{true: "dialog", false: "fixed"}[parent != 0], parent, false)
	buttons := showTitleButtons(d, s, tmp.w, 4)
	for i := 1; i < len(buttons); i++ {
		if buttons[i].X <= buttons[i-1].X {
			d.fail("the title buttons from left to right", fmt.Sprint(buttons))
		}
	}
	// sound, microphone, menu, close
	clickTitleButton(d, s, tmp.w, 4, 0)
	d.waitPwMuted("snd", "1")
	d.expectPwNotMuted("mic")
	clickTitleButton(d, s, tmp.w, 4, 0)
	d.waitPwMuted("snd", "0")
	clickTitleButton(d, s, tmp.w, 4, 1)
	d.waitPwMuted("mic", "1")
	d.expectPwNotMuted("snd")
	clickTitleButton(d, s, tmp.w, 4, 1)
	d.waitPwMuted("mic", "0")
	clickMenuButton(d, s, tmp.w, 4, 2)
	clickTitleButton(d, s, tmp.w, 4, 3)
	d.until("the close button closes "+title, func() bool { return windowGone(d, tmp.w) })
	tmp.stop()
	return tmp.w
}

// spec: windows/sound
func TestWindowsSound(t *testing.T) {
	d := start(t, fake("pw-dump", "pw-cli"), config("session", "panel = false\ndock = false\n"))
	d.patience(10 * time.Second)
	s := &screen{T: t, x: d.X}
	d.resetPw()

	win1 := openSoundWindow(t, d, "soundapp", "one", "normal", 0, true)
	win2 := openSoundWindow(t, d, "soundapp", "two", "normal", 0, false)
	other := openSoundWindow(t, d, "otherapp", "other", "normal", 0, false)
	if win1.pid == win2.pid {
		d.fail("two windows of one program from different processes", fmt.Sprintf("both pid %d", win1.pid))
	}

	d.step("Each framed window of a program that plays sound has a sound button; a program that holds the microphone has its own microphone button, independently.")
	d.patience(10 * time.Second)
	d.setPwStreams(fakeStream{id: 1, kind: "out", pid: win1.child, key: "snd"})
	buttons := showTitleButtons(d, s, win1.w, 5)
	soundIcon := buttonCell(d, s, win1.w, buttons, 0)
	clickTitleButton(d, s, win1.w, 5, 0)
	d.waitPwMuted("snd", "1")
	clickTitleButton(d, s, win1.w, 5, 0)
	d.waitPwMuted("snd", "0")

	d.setPwStreams(fakeStream{id: 2, kind: "in", pid: win1.pid, key: "mic"})
	buttons = expectButtonIconChanged(d, s, win1.w, 5, soundIcon)
	clickTitleButton(d, s, win1.w, 5, 0)
	d.waitPwMuted("mic", "1")
	clickTitleButton(d, s, win1.w, 5, 0)
	d.waitPwMuted("mic", "0")

	d.setPwStreams(
		fakeStream{id: 1, kind: "out", pid: win1.child, key: "snd"},
		fakeStream{id: 2, kind: "in", pid: win1.pid, key: "mic"},
	)
	buttons = showTitleButtons(d, s, win1.w, 6)
	for i := 1; i < len(buttons); i++ {
		if buttons[i].X <= buttons[i-1].X {
			d.fail("the sound and microphone buttons left of the other buttons, in order", fmt.Sprint(buttons))
		}
	}

	d.step("A muted stream still counts as active. With no active stream, no traceable window program, or no supported sound server, a framed window has neither button.")
	d.patience(10 * time.Second)
	d.resetPw()
	showTitleButtons(d, s, win1.w, 4)
	d.setPwStreams(fakeStream{id: 1, kind: "out", pid: win1.child, key: "muted", muted: true})
	showTitleButtons(d, s, win1.w, 5)
	expectButtonCrossed(d, s, win1.w, 5, 0, true)
	if calls := d.pwCalls(); len(calls) != 0 {
		d.fail("no mute command while only reading streams", fmt.Sprint(calls))
	}
	d.setPwTools(false)
	showTitleButtons(d, s, win1.w, 4)
	if calls := d.pwCalls(); len(calls) != 0 {
		d.fail("no mute command without a sound server", fmt.Sprint(calls))
	}
	d.setPwTools(true)
	showTitleButtons(d, s, win1.w, 5)
	expectButtonCrossed(d, s, win1.w, 5, 0, true)

	d.resetPw()
	showTitleButtons(d, s, win1.w, 4)
	d.setPwStreams(
		fakeStream{id: 1, kind: "out", pid: os.Getpid(), key: "free"},
		fakeStream{id: 2, kind: "out", pid: other.pid, key: "other-snd"},
	)
	showTitleButtons(d, s, other.w, 5)
	showTitleButtons(d, s, win1.w, 4)
	if calls := d.pwCalls(); len(calls) != 0 {
		d.fail("no mute command for an unowned stream", fmt.Sprint(calls))
	}

	d.step("On the right are sound, microphone, menu, minimize, maximize, close; a fixed-size window or dialog belonging to a window has sound, microphone, menu, close.")
	d.patience(10 * time.Second)
	d.resetPw()
	d.setPwStreams(
		fakeStream{id: 1, kind: "out", pid: win1.child, key: "snd"},
		fakeStream{id: 2, kind: "in", pid: win1.pid, key: "mic"},
	)
	buttons = showTitleButtons(d, s, win1.w, 6)
	for i := 1; i < len(buttons); i++ {
		if buttons[i].X <= buttons[i-1].X {
			d.fail("six title buttons from left to right", fmt.Sprint(buttons))
		}
	}
	clickTitleButton(d, s, win1.w, 6, 0)
	d.waitPwMuted("snd", "1")
	d.expectPwNotMuted("mic")
	clickTitleButton(d, s, win1.w, 6, 0)
	d.waitPwMuted("snd", "0")
	clickTitleButton(d, s, win1.w, 6, 1)
	d.waitPwMuted("mic", "1")
	d.expectPwNotMuted("snd")
	clickTitleButton(d, s, win1.w, 6, 1)
	d.waitPwMuted("mic", "0")
	clickMenuButton(d, s, win1.w, 6, 2)

	clickTitleButton(d, s, win1.w, 6, 3)
	d.until("the minimize button minimizes", func() bool { return s.has(win1.w, "HIDDEN") })
	bringWin(d, s, win1.w)
	clickTitleButton(d, s, win1.w, 6, 4)
	d.until("the maximize button maximizes", func() bool { return s.has(win1.w, "MAXIMIZED_VERT") })
	d.X.Ask(win1.w, "_NET_WM_STATE", 2, uint32(d.X.Atom("_NET_WM_STATE_MAXIMIZED_VERT")), uint32(d.X.Atom("_NET_WM_STATE_MAXIMIZED_HORZ")))
	d.until("it is restored", func() bool { return !s.has(win1.w, "MAXIMIZED_VERT") })

	closing := openSoundWindow(t, d, "soundapp", "closing", "normal", 0, false)
	clickTitleButton(d, s, closing.w, 6, 5)
	d.until("the close button closes the window", func() bool { return windowGone(d, closing.w) })
	closing.stop()

	checkLimitedWindow(d, s, "soundapp", "fixed", 0)
	checkLimitedWindow(d, s, "soundapp", "dialog", win1.w)

	d.step("Only an icon, no label or hint, is shown, crossed out when muted. Clicking the sound button mutes or unmutes the sound; the microphone button does the same.")
	d.patience(10 * time.Second)
	d.resetPw()
	d.setPwStreams(
		fakeStream{id: 1, kind: "out", pid: win1.child, key: "snd"},
		fakeStream{id: 2, kind: "in", pid: win1.pid, key: "mic"},
	)
	buttons = showTitleButtons(d, s, win1.w, 6)
	expectButtonCrossed(d, s, win1.w, 6, 0, false)
	expectButtonCrossed(d, s, win1.w, 6, 1, false)
	buttons = showTitleButtons(d, s, win1.w, 6)
	checkNoButtonText(d, s, win1.w, buttons[0])
	checkNoButtonText(d, s, win1.w, buttons[1])

	clickTitleButton(d, s, win1.w, 6, 0)
	d.waitPwMuted("snd", "1")
	expectButtonCrossed(d, s, win1.w, 6, 0, true)
	expectButtonCrossed(d, s, win1.w, 6, 1, false)
	clickTitleButton(d, s, win1.w, 6, 0)
	d.waitPwMuted("snd", "0")
	expectButtonCrossed(d, s, win1.w, 6, 0, false)

	clickTitleButton(d, s, win1.w, 6, 1)
	d.waitPwMuted("mic", "1")
	expectButtonCrossed(d, s, win1.w, 6, 1, true)
	expectButtonCrossed(d, s, win1.w, 6, 0, false)
	clickTitleButton(d, s, win1.w, 6, 1)
	d.waitPwMuted("mic", "0")
	expectButtonCrossed(d, s, win1.w, 6, 1, false)

	d.resetPw()
	d.setPwStreams(
		fakeStream{id: 1, kind: "out", pid: win1.child, key: "multi-a", muted: true},
		fakeStream{id: 2, kind: "out", pid: win1.pid, key: "multi-b"},
	)
	showTitleButtons(d, s, win1.w, 5)
	expectButtonCrossed(d, s, win1.w, 5, 0, false)
	clickTitleButton(d, s, win1.w, 5, 0)
	d.waitPwMuted("multi-b", "1")
	expectButtonCrossed(d, s, win1.w, 5, 0, true)
	clickTitleButton(d, s, win1.w, 5, 0)
	d.waitPwMuted("multi-a", "0")
	d.waitPwMuted("multi-b", "0")
	expectButtonCrossed(d, s, win1.w, 5, 0, false)

	d.step("When a program has several windows, every framed window of it shows the buttons, and a click on one of them mutes or unmutes the whole program.")
	d.patience(10 * time.Second)
	d.resetPw()
	d.setPwStreams(
		fakeStream{id: 1, kind: "out", pid: win1.child, key: "app-snd"},
		fakeStream{id: 2, kind: "in", pid: win1.pid, key: "app-mic"},
		fakeStream{id: 3, kind: "out", pid: other.pid, key: "other-snd"},
		fakeStream{id: 4, kind: "out", pid: os.Getpid(), key: "free"},
		fakeStream{id: 5, kind: "out", pid: win1.pid, state: "paused", key: "paused"},
	)
	showTitleButtons(d, s, win1.w, 6)
	showTitleButtons(d, s, win2.w, 6)
	showTitleButtons(d, s, other.w, 5)
	expectButtonCrossed(d, s, other.w, 5, 0, false)

	clickTitleButton(d, s, win2.w, 6, 0)
	d.waitPwMuted("app-snd", "1")
	expectButtonCrossed(d, s, win2.w, 6, 0, true)
	expectButtonCrossed(d, s, win2.w, 6, 1, false)
	expectButtonCrossed(d, s, win1.w, 6, 0, true)
	expectButtonCrossed(d, s, win1.w, 6, 1, false)
	d.expectPwNotMuted("app-mic", "other-snd", "free", "paused")
	expectButtonCrossed(d, s, other.w, 5, 0, false)
	d.expectNoCallsFor("free", "paused", "other-snd", "app-mic")

	clickTitleButton(d, s, win1.w, 6, 1)
	d.waitPwMuted("app-mic", "1")
	expectButtonCrossed(d, s, win1.w, 6, 1, true)
	expectButtonCrossed(d, s, win2.w, 6, 1, true)
	expectButtonCrossed(d, s, win2.w, 6, 0, true)
	if d.pwRemembered("app-snd") != "1" {
		d.fail("sound still muted", d.pwRemembered("app-snd"))
	}
	d.expectPwNotMuted("other-snd", "free", "paused")
	d.expectNoCallsFor("free", "paused", "other-snd")

	clickTitleButton(d, s, other.w, 5, 0)
	d.waitPwMuted("other-snd", "1")
	expectButtonCrossed(d, s, other.w, 5, 0, true)
	if d.pwRemembered("app-snd") != "1" || d.pwRemembered("app-mic") != "1" {
		d.fail("the other program's streams untouched", d.pwRemembered("app-snd")+", "+d.pwRemembered("app-mic"))
	}
	d.expectPwNotMuted("free", "paused")
	d.expectNoCallsFor("free", "paused")

	clickTitleButton(d, s, win2.w, 6, 0)
	d.waitPwMuted("app-snd", "0")
	expectButtonCrossed(d, s, win2.w, 6, 0, false)
	expectButtonCrossed(d, s, win1.w, 6, 0, false)

	d.step("When no stream of that kind remains active for the program, its button disappears; the mute stays and shows crossed again when a stream returns.")
	d.patience(10 * time.Second)
	d.resetPw()
	d.setPwStreams(
		fakeStream{id: 1, kind: "out", pid: win1.child, key: "snd"},
		fakeStream{id: 2, kind: "in", pid: win1.pid, key: "mic"},
	)
	showTitleButtons(d, s, win1.w, 6)
	clickTitleButton(d, s, win1.w, 6, 0)
	d.waitPwMuted("snd", "1")
	expectButtonCrossed(d, s, win1.w, 6, 0, true)
	expectButtonCrossed(d, s, win1.w, 6, 1, false)
	calls := len(d.pwCalls())

	d.setPwStreams(
		fakeStream{id: 1, kind: "out", pid: win1.child, state: "paused", key: "snd"},
		fakeStream{id: 2, kind: "in", pid: win1.pid, key: "mic"},
	)
	showTitleButtons(d, s, win1.w, 5)
	expectButtonCrossed(d, s, win1.w, 5, 0, false)
	if got := d.pwRemembered("snd"); got != "1" {
		d.fail("the mute kept while the sound stream is paused", got)
	}
	if got := len(d.pwCalls()); got != calls {
		d.fail("no mute command on pause", fmt.Sprint(got))
	}

	d.setPwStreams(
		fakeStream{id: 21, kind: "out", pid: win1.child, key: "snd"},
		fakeStream{id: 2, kind: "in", pid: win1.pid, key: "mic"},
	)
	showTitleButtons(d, s, win1.w, 6)
	expectButtonCrossed(d, s, win1.w, 6, 0, true)
	expectButtonCrossed(d, s, win1.w, 6, 1, false)
	if got := len(d.pwCalls()); got != calls {
		d.fail("no mute command when the stream returns", fmt.Sprint(got))
	}
	clickTitleButton(d, s, win1.w, 6, 0)
	d.waitPwMuted("snd", "0")
	expectButtonCrossed(d, s, win1.w, 6, 0, false)

	clickTitleButton(d, s, win1.w, 6, 1)
	d.waitPwMuted("mic", "1")
	expectButtonCrossed(d, s, win1.w, 6, 1, true)
	calls = len(d.pwCalls())
	d.setPwStreams(
		fakeStream{id: 21, kind: "out", pid: win1.child, key: "snd"},
		fakeStream{id: 2, kind: "in", pid: win1.pid, state: "stopped", key: "mic"},
	)
	showTitleButtons(d, s, win1.w, 5)
	expectButtonCrossed(d, s, win1.w, 5, 0, false)
	if got := d.pwRemembered("mic"); got != "1" {
		d.fail("the mute kept while the microphone stream is stopped", got)
	}
	if got := len(d.pwCalls()); got != calls {
		d.fail("no mute command on stop", fmt.Sprint(got))
	}
	d.setPwStreams(
		fakeStream{id: 21, kind: "out", pid: win1.child, key: "snd"},
		fakeStream{id: 22, kind: "in", pid: win1.pid, key: "mic"},
	)
	showTitleButtons(d, s, win1.w, 6)
	expectButtonCrossed(d, s, win1.w, 6, 1, true)
	expectButtonCrossed(d, s, win1.w, 6, 0, false)
	if got := len(d.pwCalls()); got != calls {
		d.fail("no mute command when the stopped stream returns", fmt.Sprint(got))
	}
	clickTitleButton(d, s, win1.w, 6, 1)
	d.waitPwMuted("mic", "0")
	expectButtonCrossed(d, s, win1.w, 6, 1, false)

	d.step("After Aura starts again, a stream muted before still shows a crossed button, and a click unmutes it.")
	d.patience(10 * time.Second)
	d.resetPw()
	d.setPwStreams(fakeStream{id: 1, kind: "out", pid: win1.child, key: "restart"})
	showTitleButtons(d, s, win1.w, 5)
	expectButtonCrossed(d, s, win1.w, 5, 0, false)
	clickTitleButton(d, s, win1.w, 5, 0)
	d.waitPwMuted("restart", "1")
	expectButtonCrossed(d, s, win1.w, 5, 0, true)
	calls = len(d.pwCalls())
	d.start()
	d.until("the window has its frame again", func() bool { return framed(d.X, win1.w) })
	showTitleButtons(d, s, win1.w, 5)
	expectButtonCrossed(d, s, win1.w, 5, 0, true)
	if got := len(d.pwCalls()); got != calls {
		d.fail("no mute command when Aura starts again", fmt.Sprint(got))
	}
	clickTitleButton(d, s, win1.w, 5, 0)
	d.waitPwMuted("restart", "0")
	expectButtonCrossed(d, s, win1.w, 5, 0, false)
}
