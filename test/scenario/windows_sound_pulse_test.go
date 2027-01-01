package scenario

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakePulseStream struct {
	index  int
	kind   string // "out" or "in"
	pid    int
	corked bool
	key    string
	muted  bool
}

func (d *desktop) resetPulse() {
	dir := filepath.Join(d.home, "files", "pulse")
	d.must(os.MkdirAll(dir, 0o755))
	for _, name := range []string{"remembered", "calls"} {
		os.Remove(filepath.Join(dir, name))
	}
	d.setPulseStreams()
}

func (d *desktop) setPulseStreams(streams ...fakePulseStream) {
	dir := filepath.Join(d.home, "files", "pulse")
	d.must(os.MkdirAll(dir, 0o755))
	var b strings.Builder
	for _, s := range streams {
		corked := "no"
		if s.corked {
			corked = "yes"
		}
		mute := 0
		if s.muted {
			mute = 1
		}
		fmt.Fprintf(&b, "%d %s %d %s %s %d\n", s.index, s.kind, s.pid, corked, s.key, mute)
	}
	tmp := filepath.Join(dir, fmt.Sprintf(".streams-%d", time.Now().UnixNano()))
	d.write(tmp, []byte(b.String()), 0o644)
	d.must(os.Rename(tmp, filepath.Join(dir, "streams")))
}

func (d *desktop) pulseRemembered(key string) string {
	b, err := os.ReadFile(filepath.Join(d.home, "files", "pulse", "remembered"))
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

func (d *desktop) waitPulseMuted(key, want string) {
	d.until(fmt.Sprintf("the fake PulseAudio server remembers %s = %s", key, want), func() bool {
		return d.pulseRemembered(key) == want
	})
}

func (d *desktop) expectPulseNotMuted(keys ...string) {
	for _, key := range keys {
		if got := d.pulseRemembered(key); got == "1" {
			d.fail("the stream "+key+" untouched", "muted")
		}
	}
}

func (d *desktop) pulseCalls() []string {
	b, err := os.ReadFile(filepath.Join(d.home, "files", "pulse", "calls"))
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

// spec: windows/sound
func TestWindowsSoundPulse(t *testing.T) {
	d := start(t, fake("pactl", "pw-dump", "pw-cli"), config("session", "panel = false\ndock = false\n"))
	d.patience(10 * time.Second)
	d.resetPw()
	d.write(filepath.Join(d.home, "files", "pw", "fail"), []byte("1\n"), 0o644)
	d.start()
	d.resetPulse()
	s := &screen{T: t, x: d.X}

	win := openSoundWindow(t, d, "pulseapp", "one", "normal", 0, true)

	d.step("Each framed window of a program that plays sound has a sound button; a program that holds the microphone has its own microphone button, independently.")
	d.patience(10 * time.Second)
	d.setPulseStreams(fakePulseStream{index: 1, kind: "out", pid: win.child, key: "snd"})
	buttons := showTitleButtons(d, s, win.w, 5)
	soundIcon := buttonCell(d, s, win.w, buttons, 0)
	d.setPulseStreams(fakePulseStream{index: 2, kind: "in", pid: win.pid, key: "mic"})
	buttons = expectButtonIconChanged(d, s, win.w, 5, soundIcon)
	d.setPulseStreams(
		fakePulseStream{index: 1, kind: "out", pid: win.child, key: "snd"},
		fakePulseStream{index: 2, kind: "in", pid: win.pid, key: "mic"},
	)
	buttons = showTitleButtons(d, s, win.w, 6)
	for i := 1; i < len(buttons); i++ {
		if buttons[i].X <= buttons[i-1].X {
			d.fail("the sound and microphone buttons left of the other buttons, in order", fmt.Sprint(buttons))
		}
	}
	if calls := d.pulseCalls(); len(calls) != 0 {
		d.fail("no mute command while only reading streams", fmt.Sprint(calls))
	}

	d.step("Only an icon, no label or hint, is shown, crossed out when muted. Clicking the sound button mutes or unmutes the sound; the microphone button does the same.")
	d.patience(10 * time.Second)
	expectButtonCrossed(d, s, win.w, 6, 0, false)
	expectButtonCrossed(d, s, win.w, 6, 1, false)
	clickTitleButton(d, s, win.w, 6, 0)
	d.waitPulseMuted("snd", "1")
	expectButtonCrossed(d, s, win.w, 6, 0, true)
	d.expectPulseNotMuted("mic")
	clickTitleButton(d, s, win.w, 6, 0)
	d.waitPulseMuted("snd", "0")
	expectButtonCrossed(d, s, win.w, 6, 0, false)
	clickTitleButton(d, s, win.w, 6, 1)
	d.waitPulseMuted("mic", "1")
	expectButtonCrossed(d, s, win.w, 6, 1, true)
	d.expectPulseNotMuted("snd")
	clickTitleButton(d, s, win.w, 6, 1)
	d.waitPulseMuted("mic", "0")
	expectButtonCrossed(d, s, win.w, 6, 1, false)

	d.step("When no stream of that kind remains active for the program, its button disappears; the mute stays and shows crossed again when a stream returns.")
	d.patience(10 * time.Second)
	d.resetPulse()
	d.setPulseStreams(
		fakePulseStream{index: 1, kind: "out", pid: win.child, key: "snd"},
		fakePulseStream{index: 2, kind: "in", pid: win.pid, key: "mic"},
	)
	showTitleButtons(d, s, win.w, 6)
	clickTitleButton(d, s, win.w, 6, 0)
	d.waitPulseMuted("snd", "1")
	expectButtonCrossed(d, s, win.w, 6, 0, true)
	expectButtonCrossed(d, s, win.w, 6, 1, false)
	calls := len(d.pulseCalls())

	d.setPulseStreams(
		fakePulseStream{index: 1, kind: "out", pid: win.child, corked: true, key: "snd"},
		fakePulseStream{index: 2, kind: "in", pid: win.pid, key: "mic"},
	)
	showTitleButtons(d, s, win.w, 5)
	expectButtonCrossed(d, s, win.w, 5, 0, false)
	if got := d.pulseRemembered("snd"); got != "1" {
		d.fail("the mute kept while the sound stream is paused", got)
	}
	if got := len(d.pulseCalls()); got != calls {
		d.fail("no mute command on pause", fmt.Sprint(got))
	}

	d.setPulseStreams(
		fakePulseStream{index: 21, kind: "out", pid: win.child, key: "snd"},
		fakePulseStream{index: 2, kind: "in", pid: win.pid, key: "mic"},
	)
	showTitleButtons(d, s, win.w, 6)
	expectButtonCrossed(d, s, win.w, 6, 0, true)
	expectButtonCrossed(d, s, win.w, 6, 1, false)
	if got := len(d.pulseCalls()); got != calls {
		d.fail("no mute command when the stream returns", fmt.Sprint(got))
	}
	clickTitleButton(d, s, win.w, 6, 0)
	d.waitPulseMuted("snd", "0")
	expectButtonCrossed(d, s, win.w, 6, 0, false)

	clickTitleButton(d, s, win.w, 6, 1)
	d.waitPulseMuted("mic", "1")
	expectButtonCrossed(d, s, win.w, 6, 1, true)
	calls = len(d.pulseCalls())
	d.setPulseStreams(fakePulseStream{index: 21, kind: "out", pid: win.child, key: "snd"})
	showTitleButtons(d, s, win.w, 5)
	expectButtonCrossed(d, s, win.w, 5, 0, false)
	if got := d.pulseRemembered("mic"); got != "1" {
		d.fail("the mute kept while the microphone stream is stopped", got)
	}
	if got := len(d.pulseCalls()); got != calls {
		d.fail("no mute command on stop", fmt.Sprint(got))
	}
	d.setPulseStreams(
		fakePulseStream{index: 21, kind: "out", pid: win.child, key: "snd"},
		fakePulseStream{index: 22, kind: "in", pid: win.pid, key: "mic"},
	)
	showTitleButtons(d, s, win.w, 6)
	expectButtonCrossed(d, s, win.w, 6, 1, true)
	expectButtonCrossed(d, s, win.w, 6, 0, false)
	if got := len(d.pulseCalls()); got != calls {
		d.fail("no mute command when the stopped stream returns", fmt.Sprint(got))
	}
	clickTitleButton(d, s, win.w, 6, 1)
	d.waitPulseMuted("mic", "0")
	expectButtonCrossed(d, s, win.w, 6, 1, false)
}
