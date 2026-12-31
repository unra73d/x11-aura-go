package scenario

import (
	"bytes"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
	"github.com/unra73d/x11-aura-go/test/desk"
)

const searchFieldH = 56

// searchSetup makes fake programs, a fake xdg-open and a folder for what they ran.
func searchSetup(d *desktop) {
	d.Helper()
	bin := filepath.Join(d.home, "bin")
	d.must(os.MkdirAll(bin, 0o755))
	d.must(os.MkdirAll(filepath.Join(d.home, ".local/share/applications"), 0o755))
	t := d.T
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	write := func(name, body string) {
		d.must(os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755))
	}
	write("xdg-open", "#!/bin/sh\nprintf '%s\\n' \"$*\" >> '"+filepath.Join(d.home, "opened")+"'\n")
}

// addProgram adds a program to the menu. Its script writes id into ran.
func addProgram(d *desktop, id, name string) {
	d.Helper()
	bin := filepath.Join(d.home, "bin")
	d.must(os.MkdirAll(bin, 0o755))
	script := filepath.Join(bin, "prog-"+id)
	body := "#!/bin/sh\nprintf '%s\\n' '" + id + "' >> '" + filepath.Join(d.home, "ran") + "'\n"
	d.must(os.WriteFile(script, []byte(body), 0o755))
	entry := "[Desktop Entry]\nType=Application\nName=" + name + "\nExec=" + script + "\n"
	p := filepath.Join(d.home, ".local/share/applications", id+".desktop")
	d.must(os.WriteFile(p, []byte(entry), 0o644))
}

// addFile puts a file in the home folder.
func addFile(d *desktop, name string) {
	d.Helper()
	d.must(os.WriteFile(filepath.Join(d.home, name), []byte("search test\n"), 0o644))
}

// addWindow opens a window with a title, and waits until it is on the screen.
func addWindow(d *desktop, title string) xproto.Window {
	d.Helper()
	w, _, _ := d.X.Normal("test", title, image.Pt(320, 200), image.Pt(80, 80), nil, 0)
	xproto.MapWindow(d.X.Conn, w)
	d.X.Sync()
	d.until("the window "+title+" is visible", func() bool {
		a, err := xproto.GetWindowAttributes(d.X.Conn, w).Reply()
		return err == nil && a.MapState == xproto.MapStateViewable
	})
	return w
}

func activeWindow(d *desktop) xproto.Window {
	v := d.X.Prop32(d.X.Root, "_NET_ACTIVE_WINDOW")
	if len(v) > 0 {
		return xproto.Window(v[0])
	}
	return 0
}

func readLines(path string) []string {
	b, _ := os.ReadFile(path)
	s := strings.TrimSpace(string(b))
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

// searchTaken counts the lines of each log that were already taken by a step.
var searchTaken = map[string]int{}

func searchLogPath(d *desktop, file string) string {
	return filepath.Join(d.home, file)
}

// takeSearchLogLine takes the first line that was not taken yet, and refuses a log that got two new lines at once.
func takeSearchLogLine(d *desktop, file string) (line, problem string, ready bool) {
	path := searchLogPath(d, file)
	lines := readLines(path)
	taken := searchTaken[path]
	if len(lines) > taken+1 {
		return "", fmt.Sprintf("%s got %d new lines, not one: %v", file, len(lines)-taken, lines[taken:]), true
	}
	if len(lines) > taken {
		searchTaken[path] = taken + 1
		return lines[taken], "", true
	}
	return "", "", false
}

func clearSearchLog(d *desktop, file string) {
	d.Helper()
	path := searchLogPath(d, file)
	lines := readLines(path)
	if taken := searchTaken[path]; len(lines) > taken {
		d.Fatalf("%s still has %d untaken lines before it is cleared: %v", file, len(lines)-taken, lines[taken:])
	}
	os.Remove(path)
	searchTaken[path] = 0
}

func nextSearchLine(d *desktop, file, what string) string {
	d.Helper()
	var got, problem string
	d.until(what, func() bool {
		var ready bool
		got, problem, ready = takeSearchLogLine(d, file)
		return ready
	})
	if problem != "" {
		d.Fatal(problem)
	}
	return got
}

func expectNoSearchLine(d *desktop, file, what string) {
	d.Helper()
	path := searchLogPath(d, file)
	lines := readLines(path)
	if taken := searchTaken[path]; len(lines) > taken {
		d.Fatalf("%s: %s got a line too early: %v", what, file, lines[taken:])
	}
}

func searchBarWindow(d *desktop) xproto.Window {
	d.Helper()
	var best xproto.Window
	var area int
	for _, w := range d.Windows("aura-run") {
		r := rectOf(d, w)
		if a := r.Dx() * r.Dy(); a > area {
			best, area = w, a
		}
	}
	if best == 0 {
		d.Fatal("there is no aura-run window")
	}
	return best
}

func searchBarRect(d *desktop) image.Rectangle {
	d.Helper()
	return rectOf(d, searchBarWindow(d))
}

func waitSearchBar(d *desktop, name string) {
	d.Helper()
	d.must(d.Shows("aura-run", name))
}

func openSearchKey(d *desktop, keys ...string) {
	d.Helper()
	d.Key(keys...)
	waitSearchBar(d, "search")
}

func openSearchShow(d *desktop) {
	d.Helper()
	c := exec.Command("aura-run", "-show")
	d.must(c.Start())
	go c.Wait()
	d.Cleanup(func() { c.Process.Kill() })
	waitSearchBar(d, "search-show")
}

func waitSearchClosed(d *desktop) {
	d.Helper()
	d.until("the bar is closed", func() bool { return len(d.Windows("aura-run")) == 0 })
}

func listArea(d *desktop) image.Rectangle {
	r := searchBarRect(d)
	return image.Rect(r.Min.X, r.Min.Y+searchFieldH, r.Max.X, r.Max.Y)
}

// waitListChangedStill waits until the list differs from before and two grabs in a row are the same.
func waitListChangedStill(d *desktop, before *image.RGBA) *image.RGBA {
	d.Helper()
	return waitListChangedStillFor(d, before, 0)
}

// waitListChangedStillFor waits until the list differs from before and keeps the same pixels for held.
func waitListChangedStillFor(d *desktop, before *image.RGBA, held time.Duration) *image.RGBA {
	d.Helper()
	var prev *image.RGBA
	var since time.Time
	d.until("the list pixels are there and still", func() bool {
		cur := d.Grab(listArea(d))
		if bytes.Equal(before.Pix, cur.Pix) {
			prev = nil
			return false
		}
		if prev != nil && bytes.Equal(prev.Pix, cur.Pix) {
			return time.Since(since) >= held
		}
		since = time.Now()
		prev = cur
		return false
	})
	return d.Grab(listArea(d))
}

func searchPicture(d *desktop, name string, before *image.RGBA) {
	d.Helper()
	waitListChangedStill(d, before)
	d.Picture(name)
}

// tidySearch leaves no bar or swarm behind so that one failed step does not break the next one.
func tidySearch(d *desktop) {
	for range 3 {
		if len(d.Windows("aura-run")) == 0 {
			break
		}
		d.Key("Escape")
		time.Sleep(80 * time.Millisecond)
	}
	if len(d.Windows("aura-run")) > 0 {
		d.Click(20, 20, 1)
		time.Sleep(120 * time.Millisecond)
	}
	end := time.Now().Add(2 * time.Second)
	for time.Now().Before(end) {
		if len(d.Windows("aura-run")) == 0 && len(d.Windows("aura-run-swarm")) == 0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func keySym(d *desktop, syms ...uint32) {
	d.Helper()
	var codes []byte
	for _, y := range syms {
		codes = append(codes, byte(d.X.Code(y)))
	}
	for _, c := range codes {
		d.must(xtest.FakeInputChecked(d.X.Conn, xproto.KeyPress, c, 0, d.X.Root, 0, 0, 0).Check())
	}
	for i := len(codes) - 1; i >= 0; i-- {
		d.must(xtest.FakeInputChecked(d.X.Conn, xproto.KeyRelease, codes[i], 0, d.X.Root, 0, 0, 0).Check())
	}
	d.X.Sync()
	time.Sleep(15 * time.Millisecond)
}

const (
	keyHome      = 0xff50
	keyEnd       = 0xff57
	keyDelete    = 0xffff
	keyBackSpace = 0xff08
)

func keyCodes(d *desktop, codes ...byte) {
	d.Helper()
	for _, c := range codes {
		d.must(xtest.FakeInputChecked(d.X.Conn, xproto.KeyPress, c, 0, d.X.Root, 0, 0, 0).Check())
	}
	for i := len(codes) - 1; i >= 0; i-- {
		d.must(xtest.FakeInputChecked(d.X.Conn, xproto.KeyRelease, codes[i], 0, d.X.Root, 0, 0, 0).Check())
	}
	d.X.Sync()
	time.Sleep(15 * time.Millisecond)
}

// useScreen switches the desktop to a fresh X server of another size.
func useScreen(t *testing.T, d *desktop, size string) {
	d.Helper()
	d.stop()
	d.root.Setenv("DISPLAY", ":"+firstLine(d.root, exec.Command("Xvfb", "-displayfd", "1", "-screen", "0", size+"x24", "-noreset")))
	s, err := desk.Open(filepath.Join(d.Out, t.Name()+"-"+size))
	d.must(err)
	os.MkdirAll(s.Out, 0o755)
	d.keep(func() { s.X.Close() })
	d.Screen = s
}

// serveClipboard offers text as the CLIPBOARD selection until the returned function is called.
func serveClipboard(t *testing.T, d *desktop, text string) func() {
	t.Helper()
	conn, err := xgb.NewConn()
	if err != nil {
		t.Fatal(err)
	}
	setup := xproto.Setup(conn)
	root := setup.DefaultScreen(conn).Root
	win, err := xproto.NewWindowId(conn)
	if err != nil {
		t.Fatal(err)
	}
	if err := xproto.CreateWindowChecked(conn, 0, win, root, 0, 0, 1, 1, 0,
		xproto.WindowClassInputOutput, 0, 0, nil).Check(); err != nil {
		t.Fatal(err)
	}
	atom := func(name string) xproto.Atom { return d.X.Atom(name) }
	clip := atom("CLIPBOARD")
	utf8 := atom("UTF8_STRING")
	targets := atom("TARGETS")
	if err := xproto.SetSelectionOwnerChecked(conn, win, clip, xproto.TimeCurrentTime).Check(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			ev, err := conn.WaitForEvent()
			if err != nil || ev == nil {
				return
			}
			switch e := ev.(type) {
			case xproto.SelectionRequestEvent:
				prop := e.Property
				if prop == 0 {
					prop = e.Target
				}
				if e.Target == targets {
					atoms := []uint32{uint32(utf8), uint32(xproto.AtomString)}
					data := make([]byte, len(atoms)*4)
					for i, a := range atoms {
						xgb.Put32(data[i*4:], a)
					}
					xproto.ChangeProperty(conn, xproto.PropModeReplace, e.Requestor, prop, xproto.AtomAtom, 32,
						uint32(len(atoms)), data)
				} else {
					typ := xproto.Atom(xproto.AtomString)
					if e.Target == utf8 {
						typ = utf8
					}
					xproto.ChangeProperty(conn, xproto.PropModeReplace, e.Requestor, prop, typ, 8,
						uint32(len(text)), []byte(text))
				}
				ev := xproto.SelectionNotifyEvent{
					Time:      e.Time,
					Requestor: e.Requestor,
					Selection: e.Selection,
					Target:    e.Target,
					Property:  prop,
				}
				xproto.SendEvent(conn, false, e.Requestor, 0, string(ev.Bytes()))
				conn.Sync()
			}
		}
	}()
	return func() {
		xproto.SetSelectionOwner(conn, win, clip, xproto.TimeCurrentTime)
		conn.Sync()
		conn.Close()
		<-done
	}
}

func startCompositor(d *desktop) *exec.Cmd {
	d.Helper()
	c := exec.Command("xcompmgr")
	d.must(c.Start())
	d.keep(func() { c.Process.Kill(); c.Wait() })
	d.until("the compositor owns _NET_WM_CM_S0", func() bool {
		r, err := xproto.GetSelectionOwner(d.X.Conn, d.X.Atom("_NET_WM_CM_S0")).Reply()
		return err == nil && r.Owner != 0
	})
	return c
}

// spec: search/groups
func TestSearchGroups(t *testing.T) {
	d := newDesktop(t)
	searchSetup(d)

	addProgram(d, "settings", "settings")
	addProgram(d, "topmatch", "topmatch helper")
	addProgram(d, "calc", "1111+1 calc")
	addProgram(d, "resultprog", "1112")
	for _, n := range []string{"one", "two", "three", "four", "five"} {
		addProgram(d, "portal-"+n, "portal "+n)
	}
	settingsWin := addWindow(d, "settings")
	topmatchWin := addWindow(d, "topmatch")
	addFile(d, "settings")
	addFile(d, "topmatch_notes.txt")
	addFile(d, "onlyfile.txt")
	addFile(d, "zqfile.txt")
	addFile(d, ".xyzhidden.txt")

	d.setConfig("session", "panel", "false")
	d.setConfig("session", "dock", "false")
	d.start()

	step := func(name string, f func(t *testing.T)) {
		t.Run(name, func(t *testing.T) {
			d.T = t
			d.step(name)
			d.patience(8 * time.Second) // the names fly over the bar for a while after each change of the text
			t.Cleanup(func() { tidySearch(d) })
			f(t)
		})
	}
	open := func() {
		openSearchKey(d, "Alt", "space")
	}
	// typed types a text and waits until its rows have landed: the names fly over the bar after each change.
	typed := func(q string) {
		empty := d.Grab(listArea(d))
		d.Type(q)
		waitListChangedStill(d, empty)
	}

	step("Programs, windows, files and actions have their own headings, and an empty group is not there.", func(t *testing.T) {
		open()
		d.Type("settings")
		for _, h := range []string{"Programs", "Windows", "Files", "Actions"} {
			d.text(h).isThere()
		}
		// Each Down goes to the next group: a window, then a file, then an action.
		clearSearchLog(d, "opened")
		d.Key("Down")
		d.Key("Return")
		d.until("the window row activates its window", func() bool {
			return activeWindow(d) == settingsWin
		})
		waitSearchClosed(d)

		open()
		d.Type("settings")
		d.Key("Down")
		d.Key("Down")
		d.Key("Return")
		if line := nextSearchLine(d, "opened", "the file row opens the file"); !strings.Contains(line, "settings") {
			t.Fatalf("the file row opened %q", line)
		}
		waitSearchClosed(d)

		open()
		d.Type("settings")
		d.Key("Down")
		d.Key("Down")
		d.Key("Down")
		d.Key("Return")
		d.until("the action row opens the settings", func() bool {
			return len(d.Windows("aura-settings")) > 0
		})
		exec.Command("pkill", "-x", "aura-settings").Run()
		d.until("the settings window is closed", func() bool { return len(d.Windows("aura-settings")) == 0 })
		waitSearchClosed(d)

		// Only Files has a row, so there is no other heading and its row is the first.
		open()
		d.Type("onlyfile")
		d.text("Files").isThere()
		for _, h := range []string{"Programs", "Windows", "Actions"} {
			d.text(h).isGone()
		}
		clearSearchLog(d, "opened")
		d.Key("Return")
		if line := nextSearchLine(d, "opened", "the lone group's row is first"); !strings.Contains(line, "onlyfile.txt") {
			t.Fatalf("the lone group opened %q", line)
		}
		waitSearchClosed(d)
	})

	step("The group with the best match is on top, the others follow by theirs, and equal ones keep the usual order.", func(t *testing.T) {
		open()
		d.Type("topmatch")
		d.text("Windows").isAbove(d.text("Programs"))
		d.text("Programs").isAbove(d.text("Files"))
		d.Key("Return")
		d.until("the exact window match is first", func() bool {
			return activeWindow(d) == topmatchWin
		})
		waitSearchClosed(d)

		clearSearchLog(d, "ran")
		open()
		d.Type("settings")
		d.text("Programs").isAbove(d.text("Windows"))
		d.text("Windows").isAbove(d.text("Files"))
		d.text("Files").isAbove(d.text("Actions"))
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		if got := nextSearchLine(d, "ran", "the first row starts the program"); got != "settings" {
			t.Fatalf("Enter started %q, not the program settings", got)
		}
		waitSearchClosed(d)
	})

	step("The best few of each group are seen at once, its heading tells how many more there are, and they follow further down.", func(t *testing.T) {
		clearSearchLog(d, "ran")
		open()
		typed("portal")
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		first := nextSearchLine(d, "ran", "the first row starts")
		waitSearchClosed(d)

		open()
		typed("portal")
		d.Key("Down")
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		second := nextSearchLine(d, "ran", "the second row starts")
		waitSearchClosed(d)

		open()
		typed("portal")
		d.Key("Down")
		d.Key("Down")
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		third := nextSearchLine(d, "ran", "the third row starts")
		waitSearchClosed(d)

		open()
		typed("portal")
		d.Key("Down")
		d.Key("Down")
		d.Key("Down")
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		fourth := nextSearchLine(d, "ran", "the fourth row starts")
		waitSearchClosed(d)
		if slices.Contains([]string{first, second, third}, fourth) {
			t.Fatalf("the fourth row repeated one of the seen rows: %v", fourth)
		}

		open()
		typed("portal")
		d.Key("Down")
		d.Key("Down")
		d.Key("Down")
		d.Key("Down")
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		fifth := nextSearchLine(d, "ran", "the fifth row starts")
		waitSearchClosed(d)
		if slices.Contains([]string{first, second, third, fourth}, fifth) {
			t.Fatalf("the fifth row repeated an earlier row: %v", fifth)
		}

		// Three best rows are seen at once, the heading says two more, and the other two follow below them.
		// The first row is the chosen one, and a text on it is not read, so the second and third are looked for.
		name := func(id string) string { return strings.ReplaceAll(id, "-", " ") }
		open()
		typed("portal")
		d.text("2 more").isThere()
		d.text(name(second)).isThere()
		d.text(name(third)).isThere()
		d.text(name(third)).isAbove(d.text(name(fourth)))
		d.text(name(third)).isAbove(d.text(name(fifth)))
		d.text(name(third)).click()
		if got := nextSearchLine(d, "ran", "the third seen row runs"); got != third {
			t.Fatalf("the third seen row started %q, not %q", got, third)
		}
		waitSearchClosed(d)

		open()
		typed("portal")
		d.text(name(second)).click()
		if got := nextSearchLine(d, "ran", "the second seen row runs"); got != second {
			t.Fatalf("the second seen row started %q, not %q", got, second)
		}
		waitSearchClosed(d)
	})

	step("Files are found from two letters on, hidden ones never.", func(t *testing.T) {
		open()
		clearSearchLog(d, "opened")
		d.Type("z")
		d.Key("Return")
		time.Sleep(200 * time.Millisecond)
		if len(readLines(filepath.Join(d.home, "opened"))) > 0 {
			t.Fatal("a file was opened after one letter")
		}
		d.Type("q")
		expectNoSearchLine(d, "opened", "before Return after two letters")
		d.Key("Return")
		if line := nextSearchLine(d, "opened", "two letters open the file"); !strings.Contains(line, "zqfile.txt") {
			t.Fatalf("two letters opened %q", line)
		}
		waitSearchClosed(d)

		clearSearchLog(d, "opened")
		open()
		d.Type("xyz")
		d.Key("Return")
		time.Sleep(200 * time.Millisecond)
		if len(d.Windows("aura-run")) == 0 {
			t.Fatal("the bar closed instead of saying nothing was found")
		}
		d.Key("Down")
		d.Key("Return")
		time.Sleep(200 * time.Millisecond)
		if len(readLines(filepath.Join(d.home, "opened"))) > 0 {
			t.Fatal("a hidden file was found")
		}
		d.Key("Escape")
		waitSearchClosed(d)
	})

	step("A sum has its result above the groups, and choosing it goes on with the result.", func(t *testing.T) {
		clearSearchLog(d, "ran")
		open()
		d.Type("= 1111+1")
		d.Key("Return")
		time.Sleep(200 * time.Millisecond)
		if len(d.Windows("aura-run")) == 0 {
			t.Fatal("Enter on the sum closed the bar")
		}
		if lines := readLines(filepath.Join(d.home, "ran")); len(lines) > 0 {
			t.Fatalf("Enter on the sum ran %v", lines)
		}
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		if got := nextSearchLine(d, "ran", "the result is the text in the field"); got != "resultprog" {
			t.Fatalf("after the sum the field did not hold the result: %q", got)
		}
		waitSearchClosed(d)
	})

	step("Before anything is typed the list is empty, and when nothing fits, it says so.", func(t *testing.T) {
		open()
		for _, h := range []string{"Programs", "Windows", "Files", "Actions"} {
			d.text(h).isGone()
		}
		d.Picture("empty field")
		clearSearchLog(d, "ran")
		clearSearchLog(d, "opened")
		d.Key("Return")
		d.Key("Down")
		d.Key("Up")
		time.Sleep(150 * time.Millisecond)
		if len(d.Windows("aura-run")) == 0 {
			t.Fatal("the bar closed on an empty list")
		}
		if len(readLines(filepath.Join(d.home, "ran"))) > 0 || len(readLines(filepath.Join(d.home, "opened"))) > 0 {
			t.Fatal("something ran without anything typed")
		}
		d.Type("xqzvnomatch")
		d.text("nothing found").isThere()
		d.Key("Return")
		d.Key("Down")
		time.Sleep(150 * time.Millisecond)
		if len(d.Windows("aura-run")) == 0 {
			t.Fatal("the bar closed on Nothing found")
		}
		d.Key("Escape")
		waitSearchClosed(d)
	})
}

// spec: search/choosing
func TestSearchChoosing(t *testing.T) {
	d := newDesktop(t)
	searchSetup(d)

	addProgram(d, "quietest", "quietest")
	addProgram(d, "q-alias", "q quiet")
	addProgram(d, "hello", "hello")
	addProgram(d, "settings", "settings")
	for _, n := range []string{"one", "two", "three"} {
		addProgram(d, "loop-"+n, "loop "+n)
	}
	addProgram(d, "freq-alpha", "freq alpha")
	addProgram(d, "freq-beta", "freq beta")
	for _, n := range []string{"one", "two", "three", "four", "five"} {
		addProgram(d, "overflow-p"+n, "overflow program "+n)
		addWindow(d, "overflow win "+n)
		addFile(d, "overflow_file_"+n+".txt")
	}
	neutralWin := addWindow(d, "neutral")

	d.setConfig("session", "panel", "false")
	d.setConfig("session", "dock", "false")
	d.start()

	step := func(name string, f func(t *testing.T)) {
		t.Run(name, func(t *testing.T) {
			d.T = t
			d.step(name)
			d.patience(8 * time.Second) // the names fly over the bar for a while after each change of the text
			t.Cleanup(func() { tidySearch(d) })
			f(t)
		})
	}
	open := func() { openSearchKey(d, "Alt", "space") }
	// typed types a text and waits until its rows have landed: the names fly over the bar after each change.
	typed := func(q string) {
		empty := d.Grab(listArea(d))
		d.Type(q)
		waitListChangedStill(d, empty)
	}

	step("Enter right after the last letter takes what fits the whole text, however fast it was typed and whatever still moves.", func(t *testing.T) {
		clearSearchLog(d, "ran")
		open()
		d.Type("quietest")
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		if got := nextSearchLine(d, "ran", "the whole text starts"); got != "quietest" {
			t.Fatalf("Enter started %q", got)
		}
		waitSearchClosed(d)
	})

	step("Text in the wrong keyboard layout finds the same things.", func(t *testing.T) {
		// The physical keys for h, e, l, l, o in the US layout.
		var keys []byte
		for _, r := range "hello" {
			c := byte(d.X.Code(uint32(r)))
			if c == 0 {
				t.Fatalf("no key for %q", r)
			}
			keys = append(keys, c)
		}
		d.must(desk.Run("setxkbmap", "-layout", "us,ua", "-option", "grp:alt_shift_toggle"))
		t.Cleanup(func() { desk.Run("setxkbmap", "-layout", "us", "-option", "") })
		keySym(d, 0xffe9, 0xffe1) // Alt+Shift switches to the second layout, ua
		d.until("the second layout is active", func() bool {
			g, err := keyboardGroup(d)
			return err == nil && g == 1
		})
		clearSearchLog(d, "ran")
		d.Key("Alt", "space")
		d.must(d.Shows("aura-run", "search-ua"))
		keyCodes(d, keys...)
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		if got := nextSearchLine(d, "ran", "hello starts from the wrong layout"); got != "hello" {
			t.Fatalf("the wrong layout started %q", got)
		}
		waitSearchClosed(d)
	})

	step("After every change of the text the very first row is chosen, and it is what fits best; what is used often fits better.", func(t *testing.T) {
		// A change of the text chooses the first row again, after two Downs.
		clearSearchLog(d, "ran")
		open()
		typed("loop")
		d.Key("Return")
		first := nextSearchLine(d, "ran", "the first loop starts")
		waitSearchClosed(d)

		open()
		typed("loop")
		d.Key("Down")
		d.Key("Down")
		d.Type(" ")
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		if got := nextSearchLine(d, "ran", "a change of text chose the first row"); got != first {
			t.Fatalf("after a change of text Enter started %q, not %q", got, first)
		}
		waitSearchClosed(d)

		// What is used often fits better.
		clearSearchLog(d, "ran")
		open()
		d.Type("freq")
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		first = nextSearchLine(d, "ran", "one of the two starts")
		waitSearchClosed(d)
		otherID, otherName := "freq-beta", "freq beta"
		if first == "freq-beta" {
			otherID, otherName = "freq-alpha", "freq alpha"
		}
		for range 5 {
			open()
			d.Type(otherName)
			expectNoSearchLine(d, "ran", "before Return")
			d.Key("Return")
			if got := nextSearchLine(d, "ran", "the chosen one starts"); got != otherID {
				t.Fatalf("%q started, not %q", got, otherID)
			}
			waitSearchClosed(d)
		}
		clearSearchLog(d, "ran")
		open()
		d.Type("freq")
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		if got := nextSearchLine(d, "ran", "the often used one starts first"); got != otherID {
			t.Fatalf("%q started, not the often used %q", got, otherID)
		}
		waitSearchClosed(d)
	})

	step("Up and Down go through everything that was found and around the ends. The wheel stops at the ends, and the mouse can choose and start too.", func(t *testing.T) {
		open()
		typed("loop")
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		first := nextSearchLine(d, "ran", "the first loop starts")
		waitSearchClosed(d)
		clearSearchLog(d, "ran")

		open()
		typed("loop")
		d.Key("Up")
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		last := nextSearchLine(d, "ran", "Up from the first reaches the last")
		waitSearchClosed(d)
		if last == first {
			t.Fatal("Up did not wrap to the last row")
		}
		clearSearchLog(d, "ran")

		open()
		typed("loop")
		d.Key("Down")
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		second := nextSearchLine(d, "ran", "Down reaches the second")
		waitSearchClosed(d)
		if second == first || second == last {
			t.Fatalf("Down chose %q", second)
		}
		clearSearchLog(d, "ran")

		open()
		typed("loop")
		d.Key("Down")
		d.Key("Down")
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		if got := nextSearchLine(d, "ran", "Down twice reaches the third"); got != last {
			t.Fatalf("Down twice chose %q, not %q", got, last)
		}
		waitSearchClosed(d)
		clearSearchLog(d, "ran")

		open()
		typed("loop")
		d.Key("Down")
		d.Key("Down")
		d.Key("Down")
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		if got := nextSearchLine(d, "ran", "Down around the end reaches the first"); got != first {
			t.Fatalf("Down around the end chose %q, not %q", got, first)
		}
		waitSearchClosed(d)
		clearSearchLog(d, "ran")

		// Pointing at the second row chooses it without a click.
		open()
		typed("loop")
		d.text(strings.ReplaceAll(second, "-", " ")).point()
		time.Sleep(150 * time.Millisecond)
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		if got := nextSearchLine(d, "ran", "pointing chooses the second row"); got != second {
			t.Fatalf("pointing chose %q, not %q", got, second)
		}
		waitSearchClosed(d)
		clearSearchLog(d, "ran")

		// A click on the third row runs it at once.
		open()
		typed("loop")
		d.text(strings.ReplaceAll(last, "-", " ")).click()
		if got := nextSearchLine(d, "ran", "a click runs the third row"); got != last {
			t.Fatalf("a click ran %q, not %q", got, last)
		}
		waitSearchClosed(d)
		clearSearchLog(d, "ran")

		// A click in the side padding of a row still runs it, on either side.
		open()
		typed("loop")
		row := d.text(strings.ReplaceAll(second, "-", " ")).wait()
		bar := searchBarRect(d)
		d.Click(bar.Min.X+3, mid(row).Y, 1)
		if got := nextSearchLine(d, "ran", "a click in the left padding runs the second row"); got != second {
			t.Fatalf("a click in the left padding ran %q, not %q", got, second)
		}
		waitSearchClosed(d)
		clearSearchLog(d, "ran")

		open()
		typed("loop")
		row = d.text(strings.ReplaceAll(last, "-", " ")).wait()
		bar = searchBarRect(d)
		d.Click(bar.Max.X-3, mid(row).Y, 1)
		if got := nextSearchLine(d, "ran", "a click in the right padding runs the third row"); got != last {
			t.Fatalf("a click in the right padding ran %q, not %q", got, last)
		}
		waitSearchClosed(d)

		// A list taller than the bar: Down reaches rows below it, and the last Down wraps to the first.
		selectNeutral := func() {
			d.X.Ask(neutralWin, "_NET_ACTIVE_WINDOW", 2, 0, 0)
			d.until("the neutral window is active", func() bool { return activeWindow(d) == neutralWin })
		}
		observe := func() string {
			var got, problem string
			d.until("the chosen row does something", func() bool {
				if line, p, ready := takeSearchLogLine(d, "ran"); ready {
					if p != "" {
						problem = p
					} else {
						got = "ran:" + line
					}
					return true
				}
				if line, p, ready := takeSearchLogLine(d, "opened"); ready {
					if p != "" {
						problem = p
					} else {
						got = "opened:" + line
					}
					return true
				}
				if w := activeWindow(d); w != 0 {
					if title := d.X.Title(w); strings.HasPrefix(title, "overflow win ") {
						got = "win:" + title
						return true
					}
				}
				return false
			})
			if problem != "" {
				d.Fatal(problem)
			}
			expectNoSearchLine(d, "ran", "after the chosen row")
			expectNoSearchLine(d, "opened", "after the chosen row")
			return got
		}
		clearSearchLog(d, "ran")
		clearSearchLog(d, "opened")
		selectNeutral()
		open()
		beforeList := d.Grab(listArea(d))
		d.Type("overflow")
		searchPicture(d, "several groups and more", beforeList)
		expectNoSearchLine(d, "ran", "before Return on overflow")
		expectNoSearchLine(d, "opened", "before Return on overflow")
		d.Key("Return")
		firstOver := observe()
		waitSearchClosed(d)

		clearSearchLog(d, "ran")
		clearSearchLog(d, "opened")
		selectNeutral()
		open()
		beforeList = d.Grab(listArea(d))
		d.Type("overflow")
		initialList := waitListChangedStill(d, beforeList)
		for range 12 {
			d.Key("Down")
		}
		searchPicture(d, "list scrolled", initialList)
		expectNoSearchLine(d, "ran", "before Return after Down")
		expectNoSearchLine(d, "opened", "before Return after Down")
		// A click on the field while the list is scrolled starts no row and keeps the chosen row.
		bar = searchBarRect(d)
		d.Click(bar.Min.X+bar.Dx()/2, bar.Min.Y+searchFieldH/2, 1)
		expectNoSearchLine(d, "ran", "after a click on the field")
		expectNoSearchLine(d, "opened", "after a click on the field")
		if len(d.Windows("aura-run")) == 0 {
			t.Fatal("a click on the field closed the bar")
		}
		d.Key("Return")
		row12 := observe()
		waitSearchClosed(d)
		if row12 == "" || row12 == firstOver {
			t.Fatalf("Down to a row below the bar gave %q (first %q)", row12, firstOver)
		}

		// A click on the field while the list is scrolled keeps the caret in it, so keys still edit the text.
		clearSearchLog(d, "ran")
		clearSearchLog(d, "opened")
		selectNeutral()
		open()
		beforeList = d.Grab(listArea(d))
		d.Type("overflow")
		waitListChangedStill(d, beforeList)
		for range 12 {
			d.Key("Down")
		}
		bar = searchBarRect(d)
		d.Click(bar.Min.X+bar.Dx()/2, bar.Min.Y+searchFieldH/2, 1)
		expectNoSearchLine(d, "ran", "after a click on the field")
		expectNoSearchLine(d, "opened", "after a click on the field")
		if len(d.Windows("aura-run")) == 0 {
			t.Fatal("a click on the field closed the bar")
		}
		d.Type("z")
		d.text("nothing found").isThere()
		expectNoSearchLine(d, "ran", "after typing in the field")
		expectNoSearchLine(d, "opened", "after typing in the field")
		d.Key("Escape")
		waitSearchClosed(d)

		clearSearchLog(d, "ran")
		clearSearchLog(d, "opened")
		selectNeutral()
		open()
		d.Type("overflow")
		for range 15 {
			d.Key("Down")
		}
		expectNoSearchLine(d, "ran", "before Return after wrapping")
		expectNoSearchLine(d, "opened", "before Return after wrapping")
		d.Key("Return")
		wrapped := observe()
		waitSearchClosed(d)
		if wrapped != firstOver {
			t.Fatalf("after all 15 rows Down wrapped to %q, not the first %q", wrapped, firstOver)
		}

		// The wheel is over the empty part of the bar, below the rows.
		below := func() image.Point {
			bar := searchBarRect(d)
			return image.Pt(bar.Min.X+bar.Dx()/2, bar.Max.Y-10)
		}
		open()
		typed("loop")
		d.Click(below().X, below().Y, 5)
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		if got := nextSearchLine(d, "ran", "the wheel goes down"); got != second {
			t.Fatalf("the wheel down chose %q, not %q", got, second)
		}
		waitSearchClosed(d)
		clearSearchLog(d, "ran")

		open()
		typed("loop")
		d.Click(below().X, below().Y, 5)
		d.Click(below().X, below().Y, 4)
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		if got := nextSearchLine(d, "ran", "the wheel up goes back to the first row"); got != first {
			t.Fatalf("the wheel down and up chose %q, not %q", got, first)
		}
		waitSearchClosed(d)
		clearSearchLog(d, "ran")

		open()
		typed("loop")
		d.Click(below().X, below().Y, 4)
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		if got := nextSearchLine(d, "ran", "the wheel stops at the first row"); got != first {
			t.Fatalf("the wheel up from the first chose %q, not %q", got, first)
		}
		waitSearchClosed(d)
		clearSearchLog(d, "ran")

		open()
		typed("loop")
		for range 5 {
			d.Click(below().X, below().Y, 5)
		}
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		if got := nextSearchLine(d, "ran", "the wheel stops at the last row"); got != last {
			t.Fatalf("the wheel down stopped at %q, not %q", got, last)
		}
		waitSearchClosed(d)
		clearSearchLog(d, "ran")
	})

	step("Left and Right move in the text, and nothing needs a key that has to be guessed.", func(t *testing.T) {
		clearSearchLog(d, "ran")
		open()
		d.Type("settxings")
		keySym(d, keyHome)
		for range 4 {
			d.Key("Right")
		}
		keySym(d, keyDelete)
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		if got := nextSearchLine(d, "ran", "Left, Right and Delete edit the text"); got != "settings" {
			t.Fatalf("the edited text started %q", got)
		}
		waitSearchClosed(d)

		open()
		d.Type("settingszz")
		keySym(d, keyEnd)
		keySym(d, keyBackSpace)
		keySym(d, keyBackSpace)
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		if got := nextSearchLine(d, "ran", "End and Backspace edit the text"); got != "settings" {
			t.Fatalf("the edited text started %q", got)
		}
		waitSearchClosed(d)

		open()
		d.Type("settingzs")
		d.Key("Left")
		keySym(d, keyBackSpace)
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		if got := nextSearchLine(d, "ran", "Left and Backspace edit the text"); got != "settings" {
			t.Fatalf("the edited text started %q", got)
		}
		waitSearchClosed(d)

		open()
		d.Type("xsettings")
		keySym(d, keyHome)
		keySym(d, keyDelete)
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		if got := nextSearchLine(d, "ran", "Home and Delete edit the text"); got != "settings" {
			t.Fatalf("the edited text started %q", got)
		}
		waitSearchClosed(d)

		stop := serveClipboard(t, d, "settings")
		defer stop()
		open()
		d.Key("Control", "v")
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		if got := nextSearchLine(d, "ran", "Ctrl+V pastes into the field"); got != "settings" {
			t.Fatalf("the pasted text started %q", got)
		}
		waitSearchClosed(d)
	})

	step("Logging out, restarting and shutting down ask first, and Escape goes back to the list.", func(t *testing.T) {
		for _, q := range []string{"log", "restart", "shut"} {
			open()
			empty := d.Grab(listArea(d))
			d.Type(q)
			// The names fly into the list for over a second; wait until the list has really stopped.
			list := waitListChangedStillFor(d, empty, 1500*time.Millisecond)
			d.Key("Return")
			time.Sleep(200 * time.Millisecond)
			if len(d.Windows("aura-run")) == 0 {
				t.Fatalf("%q left at once instead of asking", q)
			}
			d.Key("Escape")
			d.until("Escape on "+q+" goes back to the list", func() bool {
				return bytes.Equal(list.Pix, d.Grab(listArea(d)).Pix)
			})
			if len(d.Windows("aura-run")) == 0 {
				t.Fatalf("Escape on %q closed the bar instead of going back to the list", q)
			}
			d.Key("Escape")
			waitSearchClosed(d)
		}
	})

	step("Escape, the hotkey or a click outside closes it, and nothing is started.", func(t *testing.T) {
		clearSearchLog(d, "ran")
		open()
		d.Type("settings")
		d.Key("Escape")
		waitSearchClosed(d)
		time.Sleep(200 * time.Millisecond)
		if len(readLines(filepath.Join(d.home, "ran"))) > 0 {
			t.Fatal("Escape started something")
		}

		open()
		d.Key("Alt", "space")
		waitSearchClosed(d)

		open()
		d.Type("settings")
		d.Click(20, 20, 1)
		waitSearchClosed(d)
		time.Sleep(200 * time.Millisecond)
		if len(readLines(filepath.Join(d.home, "ran"))) > 0 {
			t.Fatal("a click outside started something")
		}
	})
}

// spec: search/bar
func TestSearchBar(t *testing.T) {
	d := newDesktop(t)
	searchSetup(d)
	addProgram(d, "settings", "settings")
	for _, n := range []string{"one", "two", "three"} {
		addProgram(d, "portal-"+n, "portal "+n)
	}
	for _, l := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		addProgram(d, "fit-"+l, "fit "+l)
	}
	d.setConfig("session", "panel", "false")
	d.setConfig("session", "dock", "false")
	d.setConfig("run", "key", "alt+r")
	d.start()

	step := func(name string, f func(t *testing.T)) {
		t.Run(name, func(t *testing.T) {
			d.T = t
			t.Cleanup(func() { tidySearch(d) })
			f(t)
		})
	}
	bigBar, lowBar := image.Rect(350, 40, 930, 616), image.Rect(350, 40, 930, 480)

	step("It is at the top of the screen that has the pointer, in the middle.", func(t *testing.T) {
		openSearchKey(d, "Alt", "r")
		if got := searchBarRect(d); got != bigBar {
			t.Fatalf("bar: %v, not %v", got, bigBar)
		}
		d.Key("Escape")
		waitSearchClosed(d)

		openSearchShow(d)
		if got := searchBarRect(d); got != bigBar {
			t.Fatalf("bar from aura-run -show: %v, not %v", got, bigBar)
		}
		d.Key("Escape")
		waitSearchClosed(d)
	})

	step("The room for the results is there from the start, so it never changes its size while it is open.", func(t *testing.T) {
		openSearchKey(d, "Alt", "r")
		if got := searchBarRect(d); got != bigBar {
			t.Fatalf("empty bar: %v, not %v", got, bigBar)
		}
		d.Type("settings")
		if got := searchBarRect(d); got != bigBar {
			t.Fatalf("bar with results: %v, not %v", got, bigBar)
		}
		d.Type("zzzzqqqq")
		if got := searchBarRect(d); got != bigBar {
			t.Fatalf("bar with nothing found: %v, not %v", got, bigBar)
		}
		d.Key("Escape")
		waitSearchClosed(d)
	})

	step("Settings of an older version for its look and its rows change nothing.", func(t *testing.T) {
		d.setConfig("run", "look", "list")
		d.setConfig("run", "rows", "5")
		for _, q := range []string{"run.look", "run.rows"} {
			if got := d.settings(q); len(got) != 0 {
				t.Fatalf("%s is still there: %v", q, got)
			}
		}
		openSearchKey(d, "Alt", "r")
		if n := len(d.Windows("aura-run")); n != 1 {
			t.Fatalf("there are %d aura-run windows, not one", n)
		}
		if got := searchBarRect(d); got != bigBar {
			t.Fatalf("bar with the old settings: %v, not %v", got, bigBar)
		}
		d.Type("fit")
		d.text("5 more").isThere() // the same rows as without the old settings: three of the eight programs
		d.text("Show notifications").isThere()
		d.Key("Escape")
		waitSearchClosed(d)
	})

	step("It fits on a low screen too, with fewer rows in each group.", func(t *testing.T) {
		useScreen(t, d, "1280x600")
		d.start()
		openSearchKey(d, "Alt", "r")
		if got := searchBarRect(d); got != lowBar {
			t.Fatalf("bar on a low screen: %v, not %v", got, lowBar)
		}
		d.Type("fit")
		d.text("6 more").isThere()            // Programs: two rows shown, where the big screen shows three
		d.text("Show notifications").isGone() // Actions: the third row that the big screen shows is left out
		d.Key("Escape")
		waitSearchClosed(d)

		clearSearchLog(d, "ran")
		openSearchKey(d, "Alt", "r")
		d.Type("portal")
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		first := nextSearchLine(d, "ran", "the first row starts on the low screen")
		waitSearchClosed(d)

		openSearchKey(d, "Alt", "r")
		d.Type("portal")
		d.Key("Down")
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		second := nextSearchLine(d, "ran", "the second row starts on the low screen")
		waitSearchClosed(d)

		openSearchKey(d, "Alt", "r")
		d.Type("portal")
		d.Key("Down")
		d.Key("Down")
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		third := nextSearchLine(d, "ran", "the third row starts on the low screen")
		waitSearchClosed(d)
		ids := []string{"portal-one", "portal-two", "portal-three"}
		if !slices.Contains(ids, third) || third == first || third == second {
			t.Fatalf("the third row started %q, not a new portal program (first %q, second %q)", third, first, second)
		}
	})
}

// spec: search/swarm
func TestSearchSwarm(t *testing.T) {
	d := newDesktop(t)
	searchSetup(d)
	addProgram(d, "swarm-touch", "swarm touch")
	addWindow(d, "swarm window")
	addFile(d, "swarm file.txt")
	d.setConfig("session", "panel", "false")
	d.setConfig("session", "dock", "false")
	d.setConfig("session", "compositor", "none")
	d.start()

	step := func(name string, f func(t *testing.T)) {
		t.Run(name, func(t *testing.T) {
			d.T = t
			t.Cleanup(func() { tidySearch(d) })
			f(t)
		})
	}
	open := func() { openSearchKey(d, "Alt", "space") }
	ensureSession := func() {
		if d.session == nil || exec.Command("aura-session", "reload").Run() != nil || !d.X.WindowManager() {
			d.start()
		}
	}
	ensureCompositor := func() {
		r, err := xproto.GetSelectionOwner(d.X.Conn, d.X.Atom("_NET_WM_CM_S0")).Reply()
		if err == nil && r.Owner != 0 {
			return
		}
		startCompositor(d)
	}
	bandRect := image.Rect(0, 650, 1280, 800)
	stageRect := image.Rect(0, 40, 1280, 800)
	gap := image.Rect(0, 620, 1280, 649)
	samePixels := func(a, b *image.RGBA) float64 {
		n, same := 0, 0
		for i := 0; i+3 < len(a.Pix) && i+3 < len(b.Pix); i += 4 {
			n++
			if a.Pix[i] == b.Pix[i] && a.Pix[i+1] == b.Pix[i+1] && a.Pix[i+2] == b.Pix[i+2] {
				same++
			}
		}
		if n == 0 {
			return 0
		}
		return float64(same) / float64(n)
	}
	classify := func(list []xproto.Window) (bands, stages int, ok bool) {
		for _, w := range list {
			switch r := rectOf(d, w); r {
			case bandRect:
				bands++
			case stageRect:
				stages++
			default:
				return bands, stages, false
			}
		}
		return bands, stages, true
	}
	waitBand := func() xproto.Window {
		var w xproto.Window
		d.until("exactly the band is open", func() bool {
			list := d.Windows("aura-run-swarm")
			if len(list) != 1 {
				return false
			}
			w = list[0]
			return rectOf(d, w) == bandRect
		})
		return w
	}
	// finishFlight samples the flight until two seconds after the last key, and waits until the flight is gone.
	finishFlight := func(t *testing.T, first, barFirst *image.RGBA, last time.Time, needStage bool, shot string) {
		t.Helper()
		sawStage, sawGap, tookShot, prevStage := false, false, false, false
		end := last.Add(8 * time.Second)
		for time.Now().Before(end) {
			list := d.Windows("aura-run-swarm")
			bands, stages, known := classify(list)
			if !known || bands != 1 || stages > 1 || len(list) > 2 {
				t.Fatalf("during the flight there are %d swarm windows (bands %d, stages %d, known places %v)", len(list), bands, stages, known)
			}
			if stages == 1 {
				sawStage = true
				// The mapping of the stage window and its first picture are two requests; let it be shown once.
				if prevStage {
					if same := samePixels(barFirst, d.Grab(barFirst.Bounds())); same < 0.60 {
						t.Fatalf("the stage hid the bar during the flight: only %.0f%% of the bar looked as without it", same*100)
					}
				}
			}
			prevStage = stages == 1
			if !sawGap && !bytes.Equal(first.Pix, d.Grab(gap).Pix) {
				sawGap = true
			}
			if shot != "" && !tookShot && time.Since(last) >= 400*time.Millisecond {
				d.Picture(shot)
				tookShot = true
			}
			if time.Since(last) >= 2*time.Second && len(list) == 1 && rectOf(d, list[0]) == bandRect && bytes.Equal(first.Pix, d.Grab(gap).Pix) {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if needStage && !sawStage {
			t.Fatal("the stage never appeared while names flew")
		}
		if needStage && !sawGap {
			t.Fatal("the pixels between the bar and the band never changed during the flight")
		}
		list := d.Windows("aura-run-swarm")
		if len(list) != 1 || rectOf(d, list[0]) != bandRect {
			t.Fatalf("after the flight there are %d swarm windows, not only the band", len(list))
		}
		if !bytes.Equal(first.Pix, d.Grab(gap).Pix) {
			t.Fatal("after the flight the pixels between the bar and the band are not as at first")
		}
	}

	step("Names of the user's own programs, windows, files and actions drift in a flat band at the bottom of the screen.", func(t *testing.T) {
		ensureSession()
		ensureCompositor()
		open()
		waitBand()
		band := &thing{d: d, desc: "the band", find: func() (image.Rectangle, bool) {
			list := d.Windows("aura-run-swarm")
			if len(list) != 1 {
				return image.Rectangle{}, false
			}
			r := rectOf(d, list[0])
			return r, r == bandRect
		}}
		for _, name := range []string{"swarm touch", "swarm window", "swarm file", "Lock the screen"} {
			d.text(name).isInside(band)
		}
		before := d.Grab(bandRect)
		d.until("pixels change in the band", func() bool {
			return !bytes.Equal(before.Pix, d.Grab(bandRect).Pix)
		})
		if list := d.Windows("aura-run-swarm"); len(list) != 1 || rectOf(d, list[0]) != bandRect {
			t.Fatalf("after drifting there are %d swarm windows, not only the band", len(list))
		}
		d.Key("Escape")
		waitSearchClosed(d)
		d.Gone("aura-run-swarm")

		// Many programs still give one band, and so does aura-run -show while the bar is open.
		for i := range 70 {
			addProgram(d, fmt.Sprintf("drift-%02d", i), fmt.Sprintf("drift %02d", i))
		}
		d.start()
		ensureCompositor()
		open()
		waitBand()
		d.Type("swarm touch")
		bands, stages, known := classify(d.Windows("aura-run-swarm"))
		if list := d.Windows("aura-run-swarm"); !known || bands != 1 || stages > 1 || len(list) > 2 {
			t.Fatalf("while names fly there are %d swarm windows (bands %d, stages %d, known places %v)", len(list), bands, stages, known)
		}
		d.Key("Escape")
		waitSearchClosed(d)
		d.Gone("aura-run-swarm")

		open()
		waitBand()
		c := exec.Command("aura-run", "-show")
		d.must(c.Start())
		go c.Wait()
		d.Cleanup(func() { c.Process.Kill() })
		start := time.Now()
		for time.Now().Before(start.Add(600 * time.Millisecond)) {
			bars := d.Windows("aura-run")
			list := d.Windows("aura-run-swarm")
			if len(bars) != 1 {
				t.Fatalf("aura-run -show while open gave %d bar windows", len(bars))
			}
			if len(list) != 1 || rectOf(d, list[0]) != bandRect {
				t.Fatalf("aura-run -show while open gave %d swarm windows, not only the band", len(list))
			}
			time.Sleep(15 * time.Millisecond)
		}
		d.Key("Escape")
		waitSearchClosed(d)
		d.Gone("aura-run-swarm")
	})

	step("Only names on their way cover the bar, and all is gone together with it.", func(t *testing.T) {
		ensureSession()
		ensureCompositor()

		// A flight: the stage shows, the bar stays mostly as it was, and two seconds after the last key only the band is left.
		open()
		waitBand()
		first := d.Grab(gap)
		barFirst := d.Grab(searchBarRect(d))
		time.Sleep(150 * time.Millisecond)
		if !bytes.Equal(first.Pix, d.Grab(gap).Pix) {
			t.Fatal("the pixels between the bar and the band already changed before the flight")
		}
		d.Type("drift 01")
		last := time.Now()
		finishFlight(t, first, barFirst, last, true, "")
		d.Key("Escape")
		waitSearchClosed(d)
		d.Gone("aura-run-swarm")

		// A click on the swarm closes the bar and the swarm.
		open()
		w := waitBand()
		r := rectOf(d, w)
		at := r.Min.Add(r.Max).Div(2)
		d.Click(at.X, at.Y, 1)
		waitSearchClosed(d)
		d.Gone("aura-run-swarm")

		// Text that changes quickly while names fly ends the same way.
		open()
		waitBand()
		first = d.Grab(gap)
		barFirst = d.Grab(searchBarRect(d))
		d.Type("drift 0")
		keySym(d, keyBackSpace)
		d.Type("01")
		last = time.Now()
		finishFlight(t, first, barFirst, last, true, "")
		d.Key("Escape")
		waitSearchClosed(d)
		d.Gone("aura-run-swarm")

		// Escape in the middle of a flight leaves nothing, and opening again at once gives one band.
		open()
		waitBand()
		d.Type("drift 01")
		d.Key("Escape")
		waitSearchClosed(d)
		d.until("no swarm window is left after Escape mid-flight", func() bool {
			return len(d.Windows("aura-run-swarm")) == 0
		})
		d.Key("Alt", "space")
		start := time.Now()
		sawBand := false
		for time.Now().Before(start.Add(800 * time.Millisecond)) {
			list := d.Windows("aura-run-swarm")
			if len(list) > 1 {
				t.Fatalf("opening again at once gave %d swarm windows, not one band", len(list))
			}
			if len(list) == 1 {
				if rectOf(d, list[0]) != bandRect {
					t.Fatalf("opening again at once gave a swarm window at %v, not the band", rectOf(d, list[0]))
				}
				sawBand = true
			}
			time.Sleep(15 * time.Millisecond)
		}
		if !sawBand {
			t.Fatal("opening again at once gave no band")
		}
		if len(d.Windows("aura-run")) == 0 {
			t.Fatal("the bar is not open again")
		}
		d.Key("Escape")
		waitSearchClosed(d)
		d.Gone("aura-run-swarm")

		// While the names fly the bar still starts a program, and a row below the bar can be chosen.
		clearSearchLog(d, "ran")
		open()
		waitBand()
		d.Type("swarm touch")
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		if got := nextSearchLine(d, "ran", "rows can be chosen at once"); got != "swarm-touch" {
			t.Fatalf("started %q", got)
		}
		waitSearchClosed(d)
		d.Gone("aura-run-swarm")

		open()
		waitBand()
		clearSearchLog(d, "ran")
		d.Type("drift")
		for range 10 {
			d.Key("Down")
		}
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		if got := nextSearchLine(d, "ran", "a row below the bar starts while names fly"); !strings.HasPrefix(got, "drift-") {
			t.Fatalf("the long list started %q, not a drift program", got)
		}
		waitSearchClosed(d)
		d.Gone("aura-run-swarm")

		// The same flight with rays and with the cloud has the same windows and the same end.
		d.setConfig("theme", "aura_look", "accent")
		t.Cleanup(func() {
			d.setConfig("theme", "aura_shape", "rays")
			d.setConfig("theme", "aura_look", "rainbow")
		})
		for _, shape := range []string{"rays", "cloud"} {
			d.setConfig("theme", "aura_shape", shape)
			open()
			waitBand()
			first := d.Grab(gap)
			barFirst := d.Grab(searchBarRect(d))
			d.Type("drift 01")
			last := time.Now()
			finishFlight(t, first, barFirst, last, true, "flight "+shape)
			d.Key("Escape")
			waitSearchClosed(d)
			d.Gone("aura-run-swarm")
		}

		// A change of the theme while the bar is open closes it and the whole swarm.
		open()
		waitBand()
		d.setConfig("theme", "aura_shape", "rays")
		waitSearchClosed(d)
		d.Gone("aura-run-swarm")
	})

	step("Without a compositor, or without room for it, only the bar is there and does all the same.", func(t *testing.T) {
		// Without a compositor: a new desktop has none.
		useScreen(t, d, "1280x800")
		ensureSession()
		open()
		d.until("no swarm without a compositor", func() bool { return len(d.Windows("aura-run-swarm")) == 0 })
		time.Sleep(250 * time.Millisecond)
		if len(d.Windows("aura-run-swarm")) != 0 {
			t.Fatal("the swarm appeared without a compositor")
		}
		first := d.Grab(bandRect)
		time.Sleep(400 * time.Millisecond)
		if !bytes.Equal(first.Pix, d.Grab(bandRect).Pix) {
			t.Fatal("the band moved without a compositor")
		}
		clearSearchLog(d, "ran")
		d.Type("swarm touch")
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		if got := nextSearchLine(d, "ran", "the bar still starts programs"); got != "swarm-touch" {
			t.Fatalf("started %q", got)
		}
		waitSearchClosed(d)

		// Without room below the bar, with a compositor: no swarm, and the bar works.
		useScreen(t, d, "1280x600")
		ensureSession()
		ensureCompositor()
		open()
		time.Sleep(300 * time.Millisecond)
		if len(d.Windows("aura-run-swarm")) != 0 {
			t.Fatal("the swarm appeared without room for it")
		}
		clearSearchLog(d, "ran")
		d.Type("swarm touch")
		expectNoSearchLine(d, "ran", "before Return")
		d.Key("Return")
		if got := nextSearchLine(d, "ran", "the bar still works without the swarm"); got != "swarm-touch" {
			t.Fatalf("started %q", got)
		}
		waitSearchClosed(d)
	})
}
