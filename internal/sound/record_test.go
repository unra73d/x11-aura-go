package sound

import (
	"strings"
	"testing"
)

func TestRecorder(t *testing.T) {
	for _, c := range []struct {
		playing, raw, parec bool
		want                string
	}{
		{true, true, true, "pw-record --raw --rate 24000 --channels 2 --format s16 --latency 40ms -P { stream.capture.sink=true node.passive=true } -"},
		{false, true, false, "pw-record --raw --rate 24000 --channels 2 --format s16 --latency 40ms -"},
		{true, false, true, "parec --raw --rate=24000 --channels=2 --format=s16le --latency-msec=40 --device=@DEFAULT_MONITOR@"},
		{false, false, true, "parec --raw --rate=24000 --channels=2 --format=s16le --latency-msec=40"},
		{false, false, false, "pw-record --rate 24000 --channels 2 --format s16 --latency 40ms -"},
	} {
		if got := strings.Join(recorder(24000, 2, 40, c.playing, c.raw, c.parec), " "); got != c.want {
			t.Errorf("%s\nnot %s", got, c.want)
		}
	}
}
