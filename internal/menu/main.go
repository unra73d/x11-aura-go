// Aura-menu shows the menus of the desktop and of the windows in place of those of the window manager.
package menu

import (
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const usage = `aura-menu opens a menu at the pointer. The session binds it to the mouse in Openbox.

  aura-menu desktop   programs, settings and ways to leave
  aura-menu window    what to do with the active window
  aura-menu windows   the list of windows
`

func Main() {
	log.SetFlags(0)
	log.SetPrefix("aura-menu: ")
	flag.Usage = func() { fmt.Fprint(os.Stderr, usage) }
	flag.Parse()
	if err := ui.Prepare(); err != nil {
		log.Fatal(err)
	}
	x, err := ui.Open()
	if err != nil {
		log.Fatal(err)
	}
	defer x.Close()
	var list []entry
	switch flag.Arg(0) {
	case "desktop":
		list = desktopEntries()
	case "window":
		list = windowEntries(x)
	case "windows":
		list = listEntries(x)
	default:
		flag.Usage()
		x.Close()
		os.Exit(2)
	}
	if len(list) == 0 {
		return
	}
	theme := conf.Logged(conf.LoadTheme())
	m := newMenu(x, theme, list)
	q, err := xproto.QueryPointer(x.Conn, x.Root).Reply()
	if err != nil {
		x.Close()
		log.Fatal(err)
	}
	m.place(int(q.RootX), int(q.RootY))
	if run, t := m.choose(); run != nil {
		if err := run(t); err != nil {
			log.Print(err)
		}
		x.Sync()
	}
}
