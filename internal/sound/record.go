// Package sound asks the sound server for volume, mute, recording and the active audio streams.
package sound

import (
	"bytes"
	"os/exec"
	"strconv"
	"sync"
)

// Recorder is the command that prints 16-bit sound without a header: what is playing, or the microphone.
func Recorder(rate, channels, latency int, playing bool) []string {
	return recorder(rate, channels, latency, playing, hasRaw(), exists("parec"))
}

func exists(name string) bool { _, err := exec.LookPath(name); return err == nil }

// Before PipeWire 1.2 or so pw-record had no --raw. The oldest ones cannot even print the sound, but parec is
// there, and it can talk to PulseAudio too.
var hasRaw = sync.OnceValue(func() bool {
	b, _ := exec.Command("pw-record", "--help").CombinedOutput()
	return bytes.Contains(b, []byte("--raw"))
})

func recorder(rate, channels, latency int, playing, raw, parec bool) []string {
	r, c, l := strconv.Itoa(rate), strconv.Itoa(channels), strconv.Itoa(latency)
	if !raw && parec {
		args := []string{"parec", "--raw", "--rate=" + r, "--channels=" + c, "--format=s16le", "--latency-msec=" + l}
		if playing {
			args = append(args, "--device=@DEFAULT_MONITOR@")
		}
		return args
	}
	args := []string{"pw-record"}
	if raw {
		args = append(args, "--raw")
	}
	args = append(args, "--rate", r, "--channels", c, "--format", "s16", "--latency", l+"ms")
	if playing {
		// Passive: the sound card may still sleep when nothing plays.
		args = append(args, "-P", "{ stream.capture.sink=true node.passive=true }")
	}
	return append(args, "-")
}
