package sound

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Device is what a volume belongs to.
type Device int

const (
	Speaker Device = iota
	Microphone
)

type Level struct {
	Percent int
	Muted   bool
}

var ErrNoMixer = errors.New("no answer from wpctl or pactl")

// command runs with a limit, as a sound server that is just starting can hang.
var command = func(name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, name, args...)
	c.Env = append(os.Environ(), "LC_ALL=C")
	out, err := c.Output()
	return string(out), err
}

func (d Device) wireplumber() string {
	return [...]string{"@DEFAULT_AUDIO_SINK@", "@DEFAULT_AUDIO_SOURCE@"}[d]
}

// pulse gives the word in the commands of pactl, and the name of the default device.
func (d Device) pulse() (kind, name string) {
	if d == Microphone {
		return "source", "@DEFAULT_SOURCE@"
	}
	return "sink", "@DEFAULT_SINK@"
}

var (
	wpctlLine  = regexp.MustCompile(`Volume: ([0-9.]+)( \[MUTED\])?`)
	pactlLevel = regexp.MustCompile(`([0-9]+)%`)
)

// Volume asks WirePlumber, and then PulseAudio, which has no wpctl.
func (d Device) Volume() (Level, error) {
	l, _, err := d.volume()
	return l, err
}

func (d Device) volume() (l Level, pulse bool, err error) {
	if out, err := command("wpctl", "get-volume", d.wireplumber()); err == nil {
		if m := wpctlLine.FindStringSubmatch(out); m != nil {
			v, _ := strconv.ParseFloat(m[1], 64)
			return Level{int(math.Round(v * 100)), m[2] != ""}, false, nil
		}
	}
	kind, name := d.pulse()
	out, err := command("pactl", "get-"+kind+"-volume", name)
	m := pactlLevel.FindStringSubmatch(out)
	if err != nil || m == nil {
		return l, false, ErrNoMixer
	}
	l.Percent, _ = strconv.Atoi(m[1])
	mute, _ := command("pactl", "get-"+kind+"-mute", name)
	l.Muted = strings.Contains(mute, "yes")
	return l, true, nil
}

// SetVolume takes a percentage. More than 100 is a boost, for quiet microphones.
func (d Device) SetVolume(percent int) error {
	_, pulse, err := d.volume()
	if err != nil {
		return err
	}
	return d.set(pulse, percent)
}

func (d Device) set(pulse bool, percent int) error {
	kind, name := d.pulse()
	var err error
	if pulse {
		_, err = command("pactl", "set-"+kind+"-volume", name, fmt.Sprintf("%d%%", percent))
	} else {
		_, err = command("wpctl", "set-volume", d.wireplumber(), fmt.Sprintf("%.2f", float64(percent)/100))
	}
	return err
}

// Change moves the volume by some percent, but not above 100, where it would distort.
func (d Device) Change(by int) error {
	l, pulse, err := d.volume()
	if err != nil {
		return err
	}
	return d.set(pulse, min(max(l.Percent+by, 0), 100))
}

func (d Device) Mute(on bool) error { return d.mute(map[bool]string{true: "1", false: "0"}[on]) }

func (d Device) ToggleMute() error { return d.mute("toggle") }

func (d Device) mute(to string) error {
	_, pulse, err := d.volume()
	if err != nil {
		return err
	}
	kind, name := d.pulse()
	if pulse {
		_, err = command("pactl", "set-"+kind+"-mute", name, to)
	} else {
		_, err = command("wpctl", "set-mute", d.wireplumber(), to)
	}
	return err
}
