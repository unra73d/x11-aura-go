package session

import (
	"errors"
	"fmt"
	"log"
	"strconv"
	"time"

	"github.com/unra73d/x11-aura-go/internal/power"
	"github.com/unra73d/x11-aura-go/internal/sound"
)

// powerWorker owns the current source and the per-source values. Everything that reads or changes
// them goes through its goroutine in order, and it calls the hardware and file functions itself.
type powerWorker struct {
	s        *Session
	reqs     chan powerRequest
	end      chan struct{}
	done     chan struct{}
	watchEnd chan struct{}
	source   power.Source
	settings power.Settings
}

type powerOp int

const (
	powerStart powerOp = iota
	powerReload
	powerSourceChange
	powerVolumeStep
	powerVolumeSet
	powerMuteToggle
	powerMuteSet
	powerBrightnessStep
	powerBrightnessSet
)

type powerRequest struct {
	op       powerOp
	settings power.Settings
	source   power.Source
	dir      int
	percent  int
	on       bool
	reply    chan powerReply
}

const (
	sourcePollInterval = time.Second
	volumeStep         = 5
)

type powerReply struct {
	err     error
	volume  sound.Level
	percent int
}

var errPowerEnded = errors.New("the session has ended")

func newPowerWorker(s *Session) *powerWorker {
	return &powerWorker{s: s, reqs: make(chan powerRequest), end: make(chan struct{}), done: make(chan struct{}), watchEnd: make(chan struct{})}
}

func (w *powerWorker) loop() {
	defer close(w.done)
	for {
		select {
		case req := <-w.reqs:
			w.handle(req)
		case <-w.end:
			return
		}
	}
}

// watchSource reads the power source once a second and tells the worker when it changes.
func (w *powerWorker) watchSource() {
	defer close(w.watchEnd)
	ticker := time.NewTicker(sourcePollInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			select {
			case w.reqs <- powerRequest{op: powerSourceChange, source: power.CurrentSource()}:
			case <-w.end:
				return
			}
		case <-w.end:
			return
		}
	}
}

func (w *powerWorker) stop() {
	close(w.end)
	<-w.done
	<-w.watchEnd
}

func (w *powerWorker) ask(req powerRequest) powerReply {
	req.reply = make(chan powerReply, 1)
	select {
	case w.reqs <- req:
	case <-w.end:
		return powerReply{err: errPowerEnded}
	}
	select {
	case r := <-req.reply:
		return r
	case <-w.end:
		return powerReply{err: errPowerEnded}
	}
}

func (w *powerWorker) start(settings power.Settings) error {
	return w.ask(powerRequest{op: powerStart, settings: settings}).err
}

func (w *powerWorker) reload(settings power.Settings) error {
	return w.ask(powerRequest{op: powerReload, settings: settings}).err
}

func (w *powerWorker) volumeStep(dir int) (sound.Level, error) {
	r := w.ask(powerRequest{op: powerVolumeStep, dir: dir})
	return r.volume, r.err
}

func (w *powerWorker) volumeSet(percent int) (sound.Level, error) {
	r := w.ask(powerRequest{op: powerVolumeSet, percent: percent})
	return r.volume, r.err
}

func (w *powerWorker) muteToggle() (sound.Level, error) {
	r := w.ask(powerRequest{op: powerMuteToggle})
	return r.volume, r.err
}

func (w *powerWorker) muteSet(on bool) (sound.Level, error) {
	r := w.ask(powerRequest{op: powerMuteSet, on: on})
	return r.volume, r.err
}

func (w *powerWorker) brightnessStep(dir int) (int, error) {
	r := w.ask(powerRequest{op: powerBrightnessStep, dir: dir})
	return r.percent, r.err
}

func (w *powerWorker) brightnessSet(percent int) (int, error) {
	r := w.ask(powerRequest{op: powerBrightnessSet, percent: percent})
	return r.percent, r.err
}

func (w *powerWorker) handle(req powerRequest) {
	var reply powerReply
	switch req.op {
	case powerStart:
		w.source = power.CurrentSource()
		w.settings = req.settings
		w.apply()
	case powerReload:
		w.settings = req.settings
		w.apply()
	case powerSourceChange:
		w.changeSource(req.source)
	case powerVolumeStep:
		reply.volume, reply.err = w.changeVolume(req.dir)
	case powerVolumeSet:
		reply.volume, reply.err = w.setVolume(req.percent)
	case powerMuteToggle:
		reply.volume, reply.err = w.changeMute(sound.Speaker.ToggleMute)
	case powerMuteSet:
		on := req.on
		reply.volume, reply.err = w.changeMute(func() error { return sound.Speaker.Mute(on) })
	case powerBrightnessStep:
		reply.percent, reply.err = w.changeBrightness(req.dir)
	case powerBrightnessSet:
		reply.percent, reply.err = w.setBrightness(req.percent)
	}
	if req.reply != nil {
		req.reply <- reply
	}
}

// changeSource saves the leaving source's current volume and brightness, then applies the new
// source's values. A missing or invalid volume or brightness leaves them as they are.
func (w *powerWorker) changeSource(to power.Source) {
	if to == w.source {
		return
	}
	if l, err := sound.Speaker.Volume(); err != nil {
		log.Printf("power: volume: %v", err)
	} else if err := w.save(power.VolumeKey(w.source), l.Percent); err != nil {
		log.Printf("power: volume: %v", err)
	}
	if pct, err := power.Brightness(); err != nil {
		log.Printf("power: brightness: %v", err)
	} else if err := w.save(power.BrightnessKey(w.source), pct); err != nil {
		log.Printf("power: brightness: %v", err)
	}
	w.source = to
	w.apply()
}

// apply puts the current source's values on the computer. A missing or invalid volume or
// brightness leaves them as they are; a missing profile is balanced, and timers use their fallback.
func (w *powerWorker) apply() {
	if v, ok := w.settings.Volume(w.source); ok {
		if err := sound.Speaker.SetVolume(v); err != nil {
			log.Printf("power: volume %d%%: %v", v, err)
		}
	}
	if v, ok := w.settings.Brightness(w.source); ok {
		if _, err := power.SetBrightness(v); err != nil {
			log.Printf("power: brightness %d%%: %v", v, err)
		}
	}
	profile := w.settings.Profile(w.source)
	if err := power.SetProfile(profile); err != nil {
		log.Printf("power: profile %s: %v", profile, err)
	}
	if w.s.idle != nil {
		w.s.idle.set(time.Duration(w.settings.LockAfter(w.source))*time.Minute,
			time.Duration(w.settings.ScreenOff(w.source))*time.Minute)
	}
}

func validPercent(percent int) error {
	if percent < 0 || percent > power.MaxPercent {
		return fmt.Errorf("percent %d is not from 0 to %d", percent, power.MaxPercent)
	}
	return nil
}

// changeVolume changes the volume by dir, unmuting first when raising it, and keeps the new value
// for the current source.
func (w *powerWorker) changeVolume(dir int) (sound.Level, error) {
	var err error
	if dir > 0 {
		err = errors.Join(sound.Speaker.Mute(false), sound.Speaker.Change(dir))
	} else {
		err = sound.Speaker.Change(dir)
	}
	if err != nil {
		return sound.Level{}, err
	}
	return w.keepVolume()
}

// setVolume sets the volume to a percentage and keeps the new value for the current source.
func (w *powerWorker) setVolume(percent int) (sound.Level, error) {
	if err := validPercent(percent); err != nil {
		return sound.Level{}, err
	}
	if err := sound.Speaker.SetVolume(percent); err != nil {
		return sound.Level{}, err
	}
	return w.keepVolume()
}

// keepVolume reads the resulting level and saves a changed volume for the current source.
func (w *powerWorker) keepVolume() (sound.Level, error) {
	l, err := sound.Speaker.Volume()
	if err != nil {
		return sound.Level{}, err
	}
	if err := w.save(power.VolumeKey(w.source), l.Percent); err != nil {
		return l, err
	}
	return l, nil
}

// changeMute toggles or sets the mute. Mute is global and keeps no value.
func (w *powerWorker) changeMute(do func() error) (sound.Level, error) {
	if err := do(); err != nil {
		return sound.Level{}, err
	}
	return sound.Speaker.Volume()
}

// changeBrightness changes the brightness by a step and keeps the new value for the current source.
func (w *powerWorker) changeBrightness(dir int) (int, error) {
	pct, err := power.StepBrightness(dir)
	if err != nil {
		return 0, err
	}
	return w.keepBrightness(pct)
}

// setBrightness sets the brightness to a percentage and keeps the new value for the current source.
func (w *powerWorker) setBrightness(percent int) (int, error) {
	if err := validPercent(percent); err != nil {
		return 0, err
	}
	pct, err := power.SetBrightness(percent)
	if err != nil {
		return 0, err
	}
	return w.keepBrightness(pct)
}

func (w *powerWorker) keepBrightness(pct int) (int, error) {
	if err := w.save(power.BrightnessKey(w.source), pct); err != nil {
		return pct, err
	}
	return pct, nil
}

func (w *powerWorker) save(key string, value int) error {
	if r := w.settings.Reading(key); r.State == power.Valid && r.Int == value {
		return nil
	}
	return w.settings.Save(key, strconv.Itoa(value))
}
