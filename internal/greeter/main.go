// Aura-greeter is the login window of LightDM. LightDM starts it as a user without rights, checks the passwords
// itself, and ends this program when a session begins.
package greeter

import (
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/part"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const usage = `aura-greeter is the login window for LightDM, which starts it.

  aura-greeter demo [NUMBER]    see it on this screen, with so many more users; Escape ends it
  aura-greeter window [NUMBER]  the same in a window
  sudo aura-greeter setup       use it from the next login on
  sudo aura-greeter setup undo  use the one from before again
`

func Main() {
	log.SetFlags(0)
	log.SetPrefix("aura-greeter: ")
	var err error
	switch args := os.Args[1:]; {
	case len(args) == 0:
		run()
		return
	case (len(args) == 1 || len(args) == 2) && (args[0] == "demo" || args[0] == "window"):
		n, e := strconv.Atoi(append(args, "0")[1])
		if e != nil || n < 0 || n > 1000 {
			log.Fatalf("%q is not a number of users", args[1])
		}
		err = demo(n, args[0] == "window")
	case len(args) == 1 && args[0] == "setup":
		err = setup(false)
	case len(args) == 2 && args[0] == "setup" && args[1] == "undo":
		err = setup(true)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		log.Fatal(err)
	}
}

// run must never leave the user without a login window. When this one has just failed, another one takes its place.
func run() {
	mark := filepath.Join(conf.Home(), ".cache", "aura-greeter", "failed")
	if st, err := os.Stat(mark); err == nil && time.Since(st.ModTime()).Abs() < time.Minute {
		other(errors.New("it has failed a moment ago"))
	}
	s, err := openServer()
	if err != nil {
		log.Fatal(err)
	}
	cfg := conf.Logged(loadConfig(configPath))
	failed := func() {
		if err := os.MkdirAll(filepath.Dir(mark), 0o700); err == nil {
			os.WriteFile(mark, nil, 0o600)
			os.Chtimes(mark, time.Now(), time.Now())
		}
	}
	part.Main(func(p *part.Part) (err error) {
		defer func() {
			if r := recover(); r != nil {
				failed()
				panic(r)
			}
			if err != nil {
				failed()
			}
		}()
		if err := ui.Prepare(); err != nil {
			other(err) // nothing was said to LightDM yet
			return err
		}
		x, err := p.Open()
		if err != nil {
			other(err) // nothing was said to LightDM yet
			return err
		}
		return newWindow(p, x, cfg, s, false, false).run()
	})
}

// demo shows the window on this desktop, with a stand-in for LightDM.
func demo(more int, small bool) error {
	cfg := conf.Logged(loadConfig(configPath))
	if _, err := os.Stat(configPath); errors.Is(err, fs.ErrNotExist) {
		cfg.Theme = conf.Logged(conf.LoadTheme())
		cfg.AuraShape = "cloud" // as setup writes it
		cfg.Users = "list"
	}
	part.Main(func(p *part.Part) error {
		if err := ui.Prepare(); err != nil {
			return err
		}
		x, err := p.Open()
		if err != nil {
			return err
		}
		s, done := pretend(nil)
		p.Go(func() { <-done; os.Exit(0) })
		w := newWindow(p, x, cfg, s, true, small)
		for i := range more {
			w.extra = append(w.extra, somebody(i))
		}
		return w.run()
	})
	return nil
}

// other becomes the login window of somebody else, if there is one.
func other(why error) {
	for _, name := range []string{"lightdm-gtk-greeter", "slick-greeter", "/usr/sbin/lightdm-gtk-greeter"} {
		if path, err := exec.LookPath(name); err == nil {
			log.Print(why, "; starting ", path)
			log.Print(syscall.Exec(path, []string{path}, os.Environ()))
		}
	}
}
