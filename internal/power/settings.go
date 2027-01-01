package power

import (
	"fmt"
	"strconv"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

// The keys of the per-source settings in the session file.
const (
	VolumeBattery     = "volume_battery"
	VolumePlugged     = "volume_plugged"
	BrightnessBattery = "brightness_battery"
	BrightnessPlugged = "brightness_plugged"
	ProfileBattery    = "profile_battery"
	ProfilePlugged    = "profile_plugged"
	LockAfterBattery  = "lock_after_battery"
	LockAfterPlugged  = "lock_after_plugged"
	ScreenOffBattery  = "screen_off_battery"
	ScreenOffPlugged  = "screen_off_plugged"
)

const (
	oldLockAfter     = "lock_after"
	oldScreenOff     = "screen_off"
	defaultLockAfter = 15
	defaultScreenOff = 10
	MaxMinutes       = 480
	MaxPercent       = 100
)

// State is how a key is in the session file.
type State int

const (
	Absent State = iota
	Valid
	Invalid
)

// Reading is the state and value of one per-source key. Int is for volume, brightness and
// timers, and Text for the profile.
type Reading struct {
	State State
	Int   int
	Text  string
}

type settingKind int

const (
	percentKind settingKind = iota
	profileKind
	minutesKind
)

type keyDef struct {
	name   string
	source Source
	kind   settingKind
	oldKey string
}

const noSource Source = -1

var keyDefs = [...]keyDef{
	{name: VolumeBattery, source: BatterySource, kind: percentKind},
	{name: VolumePlugged, source: MainsSource, kind: percentKind},
	{name: BrightnessBattery, source: BatterySource, kind: percentKind},
	{name: BrightnessPlugged, source: MainsSource, kind: percentKind},
	{name: ProfileBattery, source: BatterySource, kind: profileKind},
	{name: ProfilePlugged, source: MainsSource, kind: profileKind},
	{name: LockAfterBattery, source: BatterySource, kind: minutesKind, oldKey: oldLockAfter},
	{name: LockAfterPlugged, source: MainsSource, kind: minutesKind, oldKey: oldLockAfter},
	{name: ScreenOffBattery, source: BatterySource, kind: minutesKind, oldKey: oldScreenOff},
	{name: ScreenOffPlugged, source: MainsSource, kind: minutesKind, oldKey: oldScreenOff},
	{name: oldLockAfter, source: noSource, kind: minutesKind},
	{name: oldScreenOff, source: noSource, kind: minutesKind},
}

var timerDefaults = map[string]int{oldLockAfter: defaultLockAfter, oldScreenOff: defaultScreenOff}

type sourceKeySet struct {
	volume, brightness, profile, lockAfter, screenOff string
}

var sourceKeys = [...]sourceKeySet{
	{VolumeBattery, BrightnessBattery, ProfileBattery, LockAfterBattery, ScreenOffBattery},
	{VolumePlugged, BrightnessPlugged, ProfilePlugged, LockAfterPlugged, ScreenOffPlugged},
}

// Settings are the per-source values read from the session file. The zero value has every key absent.
type Settings struct {
	keys [len(keyDefs)]Reading
}

func keyIndex(key string) (int, keyDef, bool) {
	for i, d := range keyDefs {
		if d.name == key {
			return i, d, true
		}
	}
	return 0, keyDef{}, false
}

func parseKey(d keyDef, value string) (Reading, error) {
	switch d.kind {
	case percentKind:
		var n int
		if err := conf.SetInt(&n, d.name, value, 0, MaxPercent); err != nil {
			return Reading{}, err
		}
		return Reading{State: Valid, Int: n, Text: strconv.Itoa(n)}, nil
	case minutesKind:
		var n int
		if err := conf.SetInt(&n, d.name, value, 0, MaxMinutes); err != nil {
			return Reading{}, err
		}
		return Reading{State: Valid, Int: n, Text: strconv.Itoa(n)}, nil
	case profileKind:
		if err := validProfile(value); err != nil {
			return Reading{}, err
		}
		return Reading{State: Valid, Text: value}, nil
	}
	return Reading{}, fmt.Errorf("unknown kind of setting %q", d.name)
}

// Set reads one line of the session file into the settings. known is false for a key that is not
// a per-source key or the old timer fallback key. A value that is not allowed is recorded as
// invalid and returned as an error.
func (s *Settings) Set(key, value string) (known bool, err error) {
	i, d, ok := keyIndex(key)
	if !ok {
		return false, nil
	}
	r, err := parseKey(d, value)
	if err != nil {
		s.keys[i] = Reading{State: Invalid}
		return true, err
	}
	s.keys[i] = r
	return true, nil
}

// Load reads the per-source keys from the session file. Other keys in the file are ignored.
func Load() Settings {
	var s Settings
	f, err := conf.Open(conf.Path("session"))
	if err != nil {
		return s
	}
	for i, d := range keyDefs {
		vals := f.All(d.name)
		if len(vals) == 0 {
			continue
		}
		r, err := parseKey(d, vals[len(vals)-1])
		if err != nil {
			r = Reading{State: Invalid}
		}
		s.keys[i] = r
	}
	return s
}

// Reading reports whether one key is absent, valid or invalid in the settings, and its value when valid.
func (s Settings) Reading(key string) Reading {
	i, _, ok := keyIndex(key)
	if !ok {
		return Reading{}
	}
	return s.keys[i]
}

// Volume returns the kept volume of one source when its key is valid.
func (s Settings) Volume(source Source) (int, bool) {
	r := s.Reading(sourceKeys[source].volume)
	return r.Int, r.State == Valid
}

// Brightness returns the kept brightness of one source when its key is valid.
func (s Settings) Brightness(source Source) (int, bool) {
	r := s.Reading(sourceKeys[source].brightness)
	return r.Int, r.State == Valid
}

// Profile returns the performance profile of one source: the kept profile, or balanced.
func (s Settings) Profile(source Source) string {
	r := s.Reading(sourceKeys[source].profile)
	if r.State == Valid {
		return r.Text
	}
	return DefaultProfile()
}

func (s Settings) minutes(key string) int {
	_, d, _ := keyIndex(key)
	if r := s.Reading(d.name); r.State == Valid {
		return r.Int
	}
	if d.oldKey == "" {
		return 0
	}
	if r := s.Reading(d.oldKey); r.State == Valid {
		return r.Int
	}
	return timerDefaults[d.oldKey]
}

// LockAfter returns the lock minutes of one source: its own key, the old lock_after, or 15.
func (s Settings) LockAfter(source Source) int { return s.minutes(sourceKeys[source].lockAfter) }

// ScreenOff returns the screen-off minutes of one source: its own key, the old screen_off, or 10.
func (s Settings) ScreenOff(source Source) int { return s.minutes(sourceKeys[source].screenOff) }

// Value returns the effective value of one key as text: the valid value of the key, or for the
// profile balanced, or for a timer the old single key and then its default. For volume and
// brightness without a valid value it returns "".
func (s Settings) Value(key string) string {
	i, d, ok := keyIndex(key)
	if !ok {
		return ""
	}
	switch d.kind {
	case profileKind:
		if s.keys[i].State == Valid {
			return s.keys[i].Text
		}
		return DefaultProfile()
	case minutesKind:
		if d.source != noSource {
			return strconv.Itoa(s.minutes(d.name))
		}
		if s.keys[i].State == Valid {
			return s.keys[i].Text
		}
		return strconv.Itoa(timerDefaults[d.name])
	case percentKind:
		if s.keys[i].State == Valid {
			return s.keys[i].Text
		}
	}
	return ""
}

// Value returns the effective value of one key from the session file as text.
func Value(key string) string { return Load().Value(key) }

// Save writes one key into the session file through conf, keeping comments and other lines, and
// records that value in the settings when it succeeds.
func (s *Settings) Save(key, value string) error {
	i, d, ok := keyIndex(key)
	if !ok {
		return fmt.Errorf("unknown power key %q", key)
	}
	r, err := parseKey(d, value)
	if err != nil {
		return err
	}
	f, err := conf.Open(conf.Path("session"))
	if err != nil {
		return err
	}
	f.Set(key, r.Text)
	if err := f.Save(); err != nil {
		return err
	}
	s.keys[i] = r
	return nil
}

// Save writes one key into the session file through conf.
func Save(key, value string) error { return new(Settings).Save(key, value) }

// VolumeKey is the session key of the volume of a source.
func VolumeKey(source Source) string { return sourceKeys[source].volume }

// BrightnessKey is the session key of the brightness of a source.
func BrightnessKey(source Source) string { return sourceKeys[source].brightness }
