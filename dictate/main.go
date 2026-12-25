// Dictate types what you say while you hold a key. It works offline.
package main

import (
	"encoding/binary"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
)

const (
	holdTime = 300 * time.Millisecond // shorter presses are left alone
	tailTime = 200 * time.Millisecond // keeps the end of the last word
	pollTime = 30 * time.Millisecond
	maxTime  = 5 * time.Minute
)

var keyNames = map[string]xproto.Keysym{
	"Super_L": 0xffeb, "Super_R": 0xffec, "Control_L": 0xffe3, "Control_R": 0xffe4,
	"Alt_L": 0xffe9, "Alt_R": 0xffea, "Shift_L": 0xffe1, "Shift_R": 0xffe2,
	"ISO_Level3_Shift": 0xfe03,
}

type App struct {
	keys  *Keys
	badge *Badge
	exe   string
	dir   string
	lang  string
	rec   []string
	idle  time.Duration
	tag   string
	level string

	model Model
	live  bool // which model is loaded
	spare *time.Timer
}

func main() {
	log.SetFlags(log.Ltime)
	live := flag.String("live", "Super_L", "key to hold for the fast model; empty to turn off")
	after := flag.String("after", "Control_R", "key to hold for the accurate model; empty to turn off")
	lang := flag.String("lang", "auto", "language for -live, such as uk-UA or en-US")
	idle := flag.Duration("idle", 3*time.Minute, "free the memory after this time without speech")
	rec := flag.String("record", "pw-record --raw --rate 16000 --channels 1 --format s16 --latency 50ms -",
		"command that prints 16 kHz mono 16-bit audio")
	tag := flag.String("tag", "", "put the text between <tag> and </tag>, to mark it as dictated")
	level := flag.String("level", "", "microphone level to set before listening, such as 0.8; other programs change it")
	file := flag.String("file", "", "transcribe a raw audio file with both models and exit")
	flag.Parse()

	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		log.Fatal(err)
	}
	a := &App{exe: exe, dir: filepath.Dir(exe), lang: *lang, rec: strings.Fields(*rec), idle: *idle, tag: *tag, level: *level}
	if *file != "" {
		if err := a.transcribeFile(*file); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := a.run(*live, *after); err != nil {
		log.Fatal(err)
	}
}

func (a *App) run(live, after string) error {
	c, err := xgb.NewConn()
	if err != nil {
		return err
	}
	if a.keys, err = newKeys(c); err != nil {
		return err
	}
	if a.badge, err = newBadge(c); err != nil {
		return err
	}
	bound := map[xproto.Keycode]bool{} // the value is true for live typing
	for _, b := range []struct {
		name string
		live bool
	}{{live, true}, {after, false}} {
		if b.name == "" {
			continue
		}
		sym, ok := keyNames[b.name]
		if !ok {
			return fmt.Errorf("unknown key %q", b.name)
		}
		codes := a.keys.codesOf(sym)
		if len(codes) == 0 {
			return fmt.Errorf("the keyboard has no %s", b.name)
		}
		for _, code := range codes {
			bound[code] = b.live
		}
	}
	events := make(chan keyEvent, 64)
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		for {
			ev, err := c.WaitForEvent()
			if ev == nil && err == nil {
				return
			}
			if k, ok := ev.(keyEvent); ok && k.down {
				select {
				case events <- k:
				default:
				}
			}
		}
	}()
	a.spare = time.NewTimer(time.Hour)
	a.spare.Stop()
	for {
		select {
		case <-gone:
			return fmt.Errorf("the X server is gone")
		case <-a.spare.C:
			if a.model != nil {
				// A fresh start gives back all the memory.
				return syscall.Exec(a.exe, append([]string{a.exe}, os.Args[1:]...), os.Environ())
			}
		case ev := <-events:
			isLive, ok := bound[ev.code]
			if !ok {
				continue
			}
			dev, ok := a.keys.heldOn(ev.code)
			if !ok || !a.heldAlone(dev, ev.code) {
				continue
			}
			a.spare.Stop()
			if err := a.dictate(dev, ev.code, isLive); err != nil {
				log.Print(err)
				a.badge.show(failed, 0)
				time.Sleep(1200 * time.Millisecond)
			}
			a.badge.hide()
			a.spare.Reset(a.idle)
			// Of the keys pressed meanwhile, only the last can still be held.
			for len(events) > 1 {
				<-events
			}
		}
	}
}

func (a *App) heldAlone(dev byte, code xproto.Keycode) bool {
	for end := time.Now().Add(holdTime); time.Now().Before(end); time.Sleep(pollTime) {
		if _, alone := a.keys.hold(dev, code); !alone {
			return false
		}
	}
	return true
}

func (a *App) unload() {
	if a.model != nil {
		a.model.Close()
		a.model = nil
	}
}

func (a *App) load(live bool) error {
	if a.model != nil && a.live == live {
		return nil
	}
	a.unload()
	dir := "model-after"
	if live {
		dir = "model-live"
	}
	m, err := loadModel(filepath.Join(a.dir, dir), live, a.lang)
	if err == nil {
		a.model, a.live = m, live
	}
	return err
}

// dictate records while the key is held, and types the text. Another key
// cancels it: then the user wanted a shortcut.
func (a *App) dictate(dev byte, code xproto.Keycode, live bool) error {
	if a.level != "" {
		if out, err := exec.Command("wpctl", "set-volume", "@DEFAULT_AUDIO_SOURCE@", a.level).CombinedOutput(); err != nil {
			log.Printf("cannot set the microphone level: %v: %s", err, out)
		}
	}
	cmd := exec.Command(a.rec[0], a.rec[1:]...)
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	if err := a.keys.shareLayouts(dev); err != nil {
		log.Print(err)
	}
	audio := make(chan []float32, 20*60*10) // enough for maxTime
	level := make(chan float64, 1)
	recDone := make(chan int, 1)
	go func() {
		recDone <- readAudio(out, audio, level)
		close(audio)
	}()

	type result struct {
		text string
		err  error
	}
	done := make(chan result, 1)
	typed := ""
	var typeErr error
	write := func(text string, final bool) {
		text = wrap(text, a.tag, final)
		back, add := change(typed, text)
		if err := a.keys.typeText(back, add); err != nil {
			typeErr = err
		}
		typed = text
	}
	go func() {
		if err := a.load(live); err != nil {
			for range audio {
			}
			done <- result{err: err}
			return
		}
		done <- result{text: a.model.Transcribe(audio, func(s string) { write(s, false) })}
	}()

	stop := func() {
		cmd.Process.Signal(syscall.SIGTERM)
	}
	canceled, ended := false, false
	samples := 0
	limit := time.After(maxTime)
	tick := time.NewTicker(pollTime)
	defer tick.Stop()
	for held := true; held; {
		select {
		case l := <-level:
			a.badge.show(listening, l)
		case samples = <-recDone:
			held, ended = false, true
		case <-limit:
			held = false
		case <-tick.C:
			down, alone := a.keys.hold(dev, code)
			canceled = down && !alone
			held = alone
		}
	}
	if !ended {
		if !canceled {
			time.Sleep(tailTime)
		}
		stop()
		samples = <-recDone
	}
	cmd.Wait()
	a.badge.show(thinking, 0)
	r := <-done
	switch {
	case r.err != nil:
		return r.err
	case samples == 0:
		return fmt.Errorf("no sound from %q", strings.Join(a.rec, " "))
	case typed == "" && (canceled || r.text == ""):
		return nil
	}
	write(r.text, true)
	return typeErr
}

// wrap puts the text between tags. The closing one, and a space, come only
// when the text is final. Without text there are no tags.
func wrap(text, tag string, final bool) string {
	if text == "" {
		return ""
	}
	if tag != "" {
		text = "<" + tag + ">" + text
		if final {
			text += "</" + tag + ">"
		}
	}
	if final {
		text += " "
	}
	return text
}

// change tells how many characters to delete and what to add, to turn the
// typed text into the wanted one.
func change(typed, want string) (back int, add string) {
	n := 0
	for n < len(typed) && n < len(want) {
		a, size := utf8.DecodeRuneInString(typed[n:])
		b, _ := utf8.DecodeRuneInString(want[n:])
		if a != b {
			break
		}
		n += size
	}
	return utf8.RuneCountInString(typed[n:]), want[n:]
}

// readAudio passes on the sound and its loudness, and counts the samples.
func readAudio(r io.Reader, audio chan<- []float32, level chan<- float64) (samples int) {
	buf := make([]byte, 2*sampleRate/20) // 50 ms
	for {
		n, err := io.ReadFull(r, buf)
		x := make([]float32, n/2)
		sum := 0.0
		for i := range x {
			v := float64(int16(binary.LittleEndian.Uint16(buf[2*i:]))) / 32768
			x[i] = float32(v)
			sum += v * v
		}
		if len(x) > 0 {
			samples += len(x)
			audio <- x
			db := 10 * math.Log10(sum/float64(len(x))+1e-9)
			select {
			case level <- (db + 55) / 40:
			default:
			}
		}
		if err != nil {
			return samples
		}
	}
}

func (a *App) transcribeFile(name string) error {
	for _, live := range []bool{true, false} {
		f, err := os.Open(name)
		if err != nil {
			return err
		}
		audio := make(chan []float32, 1<<14)
		go func() {
			readAudio(f, audio, nil)
			f.Close()
			close(audio)
		}()
		start := time.Now()
		if err := a.load(live); err != nil {
			return err
		}
		loaded := time.Since(start)
		text := a.model.Transcribe(audio, func(string) {})
		fmt.Printf("live=%v load %.1fs, work %.1fs: %s\n", live, loaded.Seconds(), (time.Since(start) - loaded).Seconds(), text)
	}
	a.unload()
	return nil
}
