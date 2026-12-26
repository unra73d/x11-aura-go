// Package listen waits for the key of the dictation. Aura-listen, which hears and types, runs only while it is
// needed: it is a process of its own because its library is written in C++.
package listen

import (
	"errors"
	"log"
	"math"
	"math/bits"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/part"
	"github.com/unra73d/x11-aura-go/internal/sound"
	"github.com/unra73d/x11-aura-go/internal/speech"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// shortcut is how long to wait before a start, as the key may belong to a shortcut. Aura-listen needs less than the
// rest of the time after which it listens, so nothing is lost.
const shortcut = 150 * time.Millisecond

func Run(p *part.Part) error {
	cfg, err := ReadConfig(conf.Path("listen"))
	if err != nil {
		log.Print("listen: the usual settings are used: ", err)
		cfg = NewConfig()
	}
	x, err := p.Open()
	if err != nil {
		return err
	}
	if err := ui.WatchModifiers(x.Conn); err != nil {
		return err
	}
	p.Go(func() { Settle(cfg.Level, p.Done()) })
	events := p.Events(x)
	ended := make(chan error)
	var child *exec.Cmd
	p.Defer(func() {
		if child != nil {
			child.Process.Signal(syscall.SIGTERM)
		}
	})
	start := func(code xproto.Keycode, since time.Time) {
		dir := speech.Dir(speech.Listen)
		cmd := exec.Command(speech.Program(speech.Listen, "aura-listen"), "-dir", dir,
			"-held", strconv.Itoa(int(code)), "-since", strconv.FormatInt(since.UnixMilli(), 10))
		cmd.Env = append(os.Environ(), "LD_LIBRARY_PATH="+filepath.Join(dir, "lib"))
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			log.Print("listen: ", err)
			return
		}
		child = cmd
		p.Go(func() { part.Post(p, ended, cmd.Wait()) })
	}
	for {
		select {
		case <-p.Done():
			return p.Err()
		case <-p.Reload:
			if child != nil {
				child.Process.Signal(syscall.SIGHUP) // it ends, and starts with the new config
			}
			if c, err := ReadConfig(conf.Path("listen")); err != nil {
				log.Print("listen: config not reloaded: ", err)
			} else {
				cfg = c
			}
		case err := <-ended:
			if err != nil {
				log.Print("aura-listen: ", err)
			}
			child = nil
			if code := down(x, cfg.Key); err == nil && code != 0 {
				start(code, time.Now()) // pressed while it was ending
			}
		case ev, ok := <-events:
			if !ok {
				return errors.New("lost the X connection")
			}
			// While it runs, it looks for the key by itself.
			if k, ok := ev.(ui.XkbEvent); ok && k.Down && child == nil && uint32(x.PlainSym(k.Key)) == uint32(KeyNames[cfg.Key]) {
				if since := time.Now(); heldAlone(x, k.Key, since.Add(shortcut)) {
					start(k.Key, since)
				}
			}
		}
	}
}

func heldAlone(x *ui.X, code xproto.Keycode, until time.Time) bool {
	for ; time.Now().Before(until); time.Sleep(10 * time.Millisecond) {
		q, err := xproto.QueryKeymap(x.Conn).Reply()
		if err != nil {
			return false
		}
		n := 0
		for _, b := range q.Keys {
			n += bits.OnesCount8(b)
		}
		if n != 1 || q.Keys[code/8]&(1<<(code%8)) == 0 {
			return false
		}
	}
	return true
}

// down returns the code of the key if it is held.
func down(x *ui.X, name string) xproto.Keycode {
	q, err := xproto.QueryKeymap(x.Conn).Reply()
	if err != nil {
		return 0
	}
	for code := 8; code < 256; code++ {
		if q.Keys[code/8]&(1<<(code%8)) != 0 && uint32(x.PlainSym(xproto.Keycode(code))) == uint32(KeyNames[name]) {
			return xproto.Keycode(code)
		}
	}
	return 0
}

// Settle sets the level of the microphone at login. The sound server may still be starting then, and
// can bring back an old level late, so the new one has to stay for a while.
func Settle(level string, stop <-chan struct{}) {
	if level == "" {
		return
	}
	want := Percent(level)
	for ok, n := 0, 0; ok < 5 && n < 60; n++ {
		if now, err := sound.Microphone.Volume(); err == nil && now.Percent == want {
			ok++
		} else {
			ok = 0
			sound.Microphone.SetVolume(want)
		}
		select {
		case <-time.After(time.Second):
		case <-stop:
			return
		}
	}
}

// Percent reads a level from the config, where 1 is 100%.
func Percent(level string) int {
	v, _ := strconv.ParseFloat(level, 64)
	return int(math.Round(v * 100))
}
