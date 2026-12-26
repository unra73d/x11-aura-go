package sound

import (
	"errors"
	"strings"
	"testing"
)

// fake answers commands and remembers those that change something.
func fake(t *testing.T, answers map[string]string) *[]string {
	var done []string
	old := command
	t.Cleanup(func() { command = old })
	command = func(name string, args ...string) (string, error) {
		s := name + " " + strings.Join(args, " ")
		if strings.Contains(s, " set-") {
			done = append(done, s)
			return "", nil
		}
		if a, ok := answers[s]; ok {
			return a, nil
		}
		return "", errors.New("not found")
	}
	return &done
}

func TestWirePlumber(t *testing.T) {
	done := fake(t, map[string]string{"wpctl get-volume @DEFAULT_AUDIO_SINK@": "Volume: 0.98 [MUTED]\n"})
	if l, err := Speaker.Volume(); err != nil || l != (Level{98, true}) {
		t.Error(l, err)
	}
	Speaker.Change(5)
	Speaker.ToggleMute()
	if got := strings.Join(*done, "; "); got != "wpctl set-volume @DEFAULT_AUDIO_SINK@ 1.00; wpctl set-mute @DEFAULT_AUDIO_SINK@ toggle" {
		t.Error(got)
	}
}

func TestPulseAudio(t *testing.T) {
	done := fake(t, map[string]string{
		"pactl get-source-volume @DEFAULT_SOURCE@": "Volume: front-left: 26214 /  40% / -23.88 dB,   front-right: 26214 /  40% / -23.88 dB\n",
		"pactl get-source-mute @DEFAULT_SOURCE@":   "Mute: yes\n",
	})
	if l, err := Microphone.Volume(); err != nil || l != (Level{40, true}) {
		t.Error(l, err)
	}
	Microphone.Change(-50)
	Microphone.Mute(false)
	if got := strings.Join(*done, "; "); got != "pactl set-source-volume @DEFAULT_SOURCE@ 0%; pactl set-source-mute @DEFAULT_SOURCE@ 0" {
		t.Error(got)
	}
	if _, err := Speaker.Volume(); err != ErrNoMixer {
		t.Error(err)
	}
}
