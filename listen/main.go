// Dictate types what you say while you hold a key. It works offline.
package main

import (
	"encoding/binary"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/listen"
	"github.com/unra73d/x11-aura-go/internal/sound"
	"github.com/unra73d/x11-aura-go/internal/typist"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const (
	holdTime = 300 * time.Millisecond // shorter presses are left alone
	tailTime = 200 * time.Millisecond // keeps the end of the last word
	pollTime = 30 * time.Millisecond
	maxTime  = 5 * time.Minute
	failShow = 1200 * time.Millisecond
)

type App struct {
	keys  *typist.Keys
	badge *Badge
	exe   string
	dir   string
	lang  string
	rec   []string
	idle  time.Duration
	tag   string
	level string
	held  int // the key that Aura has started this program for, or 0
	since time.Time

	config string
	hup    chan os.Signal

	model  Model
	loaded string // the folder of the model
	spare  *time.Timer
}

func main() {
	log.SetFlags(log.Ltime)
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP) // early, as the default is to end
	path := flag.String("config", conf.Path("listen"), "config file; the options below come before it")
	dir := flag.String("dir", "", "folder with the models, instead of that of the program")
	key := flag.String("key", "", "key to hold")
	live := flag.String("live", "", "key to hold for the fast model, when there are two")
	after := flag.String("after", "", "key to hold for the accurate model, when there are two")
	model := flag.String("model", "", "live, after, or a folder with a model")
	lang := flag.String("lang", "", "language, such as uk-UA or en-US, or auto; for the model after only Ukrainian matters")
	idle := flag.Duration("idle", 0, "free the memory after this time without speech")
	rec := flag.String("record", "", "command that prints 16 kHz mono 16-bit audio, instead of pw-record")
	tag := flag.String("tag", "", "put the text between <tag> and </tag>, to mark it as dictated")
	level := flag.String("level", "", "microphone level to set before listening, such as 0.8; other programs change it")
	file := flag.String("file", "", "transcribe a raw audio file with both models and exit")
	held := flag.Int("held", 0, "code of a key that is down already; ends when the memory is freed")
	since := flag.Int64("since", 0, "when it was pressed, in milliseconds")
	flag.Parse()
	recorder := strings.Fields(*rec)
	if len(recorder) == 0 {
		recorder = sound.Recorder(16000, 1, 50, false)
	}

	exe, err := os.Executable()
	if err == nil {
		exe, err = filepath.EvalSymlinks(exe)
	}
	if err != nil {
		log.Fatal(err)
	}
	c := conf.Logged(listen.ReadConfig(*path))
	given := map[string]bool{}
	flag.Visit(func(f *flag.Flag) { given[f.Name] = true })
	for name, to := range map[string]struct{ from, to *string }{"key": {key, &c.Key}, "model": {model, &c.Model},
		"lang": {lang, &c.Language}, "tag": {tag, &c.Tag}, "level": {level, &c.Level}} {
		if given[name] {
			*to.to = *to.from
		}
	}
	if given["idle"] {
		c.Idle = *idle
	}
	a := &App{exe: exe, dir: filepath.Dir(exe), lang: c.Language, rec: recorder, idle: c.Idle, tag: c.Tag, level: c.Level,
		config: *path, hup: hup, held: *held}
	if *since != 0 {
		a.since = time.UnixMilli(*since)
	}
	if *dir != "" {
		a.dir = *dir
	}
	binds := []bind{{c.Key, c.Model}}
	if given["live"] || given["after"] {
		binds = []bind{{*live, "live"}, {*after, "after"}}
	}
	if *file != "" {
		if err := a.transcribeFile(*file); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := a.run(binds); err != nil {
		log.Fatal(err)
	}
}

// bind is a key and the model that hears while it is held.
type bind struct{ key, model string }

func (a *App) run(binds []bind) error {
	if err := ui.Prepare(); err != nil {
		return err
	}
	// The name of the socket belongs to the first one that runs on this display.
	one, err := net.Listen("unix", "@aura-listen-"+strconv.Itoa(os.Getuid())+os.Getenv("DISPLAY"))
	if err != nil {
		return errors.New("it is already running")
	}
	defer one.Close()
	if os.Getenv(again) == "" && a.held == 0 {
		go listen.Settle(a.level, nil)
	}
	badge, err := newBadge()
	if err != nil {
		return err
	}
	a.badge = badge

	c, err := ui.Connect()
	if err != nil {
		return err
	}
	if a.keys, err = typist.New(c); err != nil {
		return err
	}
	bound := map[xproto.Keycode]string{} // the folders of the models
	for _, b := range binds {
		if b.key == "" {
			continue
		}
		sym, ok := listen.KeyNames[b.key]
		if !ok {
			return fmt.Errorf("unknown key %q", b.key)
		}
		codes := a.keys.CodesOf(sym)
		if len(codes) == 0 {
			return fmt.Errorf("the keyboard has no %s", b.key)
		}
		for _, code := range codes {
			bound[code] = modelDir(a.dir, b.model)
		}
	}
	events := make(chan ui.XkbEvent, 64)
	gone := make(chan struct{})
	go func() {
		defer close(gone)
		for {
			ev, err := c.WaitForEvent()
			if ev == nil && err == nil {
				return
			}
			if k, ok := ev.(ui.XkbEvent); ok && k.Down {
				select {
				case events <- k:
				default:
				}
			}
		}
	}()
	a.spare = time.NewTimer(time.Hour)
	a.spare.Stop()
	if a.held != 0 {
		events <- ui.XkbEvent{Key: xproto.Keycode(a.held), Down: true}
	}
	for {
		select {
		case <-gone:
			return fmt.Errorf("the X server is gone")
		case <-a.spare.C:
			if a.held != 0 {
				return nil // Aura starts it again
			}
			if a.model != nil {
				return a.restart() // gives back all the memory
			}
		case <-a.hup:
			if _, err := listen.ReadConfig(a.config); err != nil {
				log.Print(err) // the new start uses what can be read
			}
			if a.held != 0 {
				return nil
			}
			return a.restart()
		case ev := <-events:
			model, ok := bound[ev.Key]
			if !ok {
				continue
			}
			since := time.Now()
			if !a.since.IsZero() {
				since, a.since = a.since, time.Time{}
			}
			dev, ok := a.keys.HeldOn(ev.Key)
			if !ok || !a.heldAlone(dev, ev.Key, since) {
				if a.held != 0 && a.model == nil && len(events) == 0 {
					return nil // it was only a shortcut
				}
				continue
			}
			a.spare.Stop()
			if err := a.dictate(dev, ev.Key, model); err != nil {
				log.Print(err)
				a.badge.show(failed, 0)
				time.Sleep(failShow)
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

func (a *App) restart() error {
	os.Setenv(again, "1")
	return syscall.Exec(a.exe, append([]string{a.exe}, os.Args[1:]...), os.Environ())
}

const again = "AURA_DICTATE_AGAIN"

func (a *App) heldAlone(dev byte, code xproto.Keycode, since time.Time) bool {
	for end := since.Add(holdTime); time.Now().Before(end); time.Sleep(pollTime) {
		if _, alone := a.keys.Hold(dev, code); !alone {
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

func (a *App) load(dir string) error {
	if a.model != nil && a.loaded == dir {
		return nil
	}
	a.unload()
	m, err := loadModel(dir, a.lang)
	if err == nil {
		a.model, a.loaded = m, dir
	}
	return err
}

// dictate records while the key is held, and types the text. Another key
// cancels it: then the user wanted a shortcut.
func (a *App) dictate(dev byte, code xproto.Keycode, model string) error {
	if a.level != "" {
		if err := sound.Microphone.SetVolume(listen.Percent(a.level)); err != nil {
			log.Print("cannot set the microphone level: ", err)
		}
	}
	cmd := exec.Command(a.rec[0], a.rec[1:]...)
	cmd.Stderr = os.Stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	defer out.Close()
	if err := cmd.Start(); err != nil {
		return err
	}
	if err := a.keys.ShareLayouts(dev); err != nil {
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
		if err := a.keys.Type(back, add); err != nil {
			typeErr = err
		}
		typed = text
	}
	go func() {
		if err := a.load(model); err != nil {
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
			down, alone := a.keys.Hold(dev, code)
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

// pcm turns 16-bit little-endian samples into floats from -1 to 1.
func pcm(b []byte) []float32 {
	x := make([]float32, len(b)/2)
	for i := range x {
		x[i] = float32(int16(binary.LittleEndian.Uint16(b[2*i:]))) / 32768
	}
	return x
}

// readAudio passes on the sound and its loudness, and counts the samples.
func readAudio(r io.Reader, audio chan<- []float32, level chan<- float64) (samples int) {
	buf := make([]byte, 2*sampleRate/20) // 50 ms
	for {
		n, err := io.ReadFull(r, buf)
		x := pcm(buf[:n])
		sum := 0.0
		for _, v := range x {
			sum += float64(v) * float64(v)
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
	for _, model := range []string{"live", "after"} {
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
		if err := a.load(modelDir(a.dir, model)); err != nil {
			return err
		}
		loaded := time.Since(start)
		text := a.model.Transcribe(audio, func(string) {})
		fmt.Printf("%s: load %.1fs, work %.1fs: %s\n", model, loaded.Seconds(), (time.Since(start) - loaded).Seconds(), text)
	}
	a.unload()
	return nil
}
