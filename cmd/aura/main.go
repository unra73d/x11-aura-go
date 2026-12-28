// Aura is the whole desktop in one program. Links to it, such as aura-dock, run a part of it.
package main

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/unra73d/x11-aura-go/internal/auth"
	"github.com/unra73d/x11-aura-go/internal/calc"
	"github.com/unra73d/x11-aura-go/internal/clip"
	"github.com/unra73d/x11-aura-go/internal/dock"
	"github.com/unra73d/x11-aura-go/internal/files"
	"github.com/unra73d/x11-aura-go/internal/get"
	"github.com/unra73d/x11-aura-go/internal/glow"
	"github.com/unra73d/x11-aura-go/internal/greeter"
	"github.com/unra73d/x11-aura-go/internal/key"
	"github.com/unra73d/x11-aura-go/internal/mcp"
	"github.com/unra73d/x11-aura-go/internal/menu"
	"github.com/unra73d/x11-aura-go/internal/notes"
	"github.com/unra73d/x11-aura-go/internal/notify"
	"github.com/unra73d/x11-aura-go/internal/ring"
	"github.com/unra73d/x11-aura-go/internal/run"
	"github.com/unra73d/x11-aura-go/internal/session"
	"github.com/unra73d/x11-aura-go/internal/settings"
	"github.com/unra73d/x11-aura-go/internal/shot"
	"github.com/unra73d/x11-aura-go/internal/switcher"
	"github.com/unra73d/x11-aura-go/internal/view"
	"github.com/unra73d/x11-aura-go/internal/wm"
)

var programs = map[string]func(){
	"session": session.Main, "desktop": session.Desktop, "auth": auth.Main, "dock": dock.Main, "notify": notify.Main,
	"run": run.Main, "switch": switcher.Main, "clip": clip.Main, "glow": glow.Main, "shot": shot.Main, "menu": menu.Main,
	"settings": settings.Main, "files": files.Main, "view": view.Main, "get": get.Main, "key": key.Main, "notes": notes.Main, "calc": calc.Main, "wm": wm.Main, "greeter": greeter.Main, "ring": ring.Main,
	"mcp": mcp.Main,
}

func main() {
	session.Agents = mcp.Serve
	if name, ok := strings.CutPrefix(filepath.Base(os.Args[0]), "aura-"); ok && programs[name] != nil {
		programs[name]()
		return
	}
	if len(os.Args) > 1 && programs[os.Args[1]] != nil {
		name := os.Args[1]
		os.Args = append([]string{"aura-" + name}, os.Args[2:]...)
		programs[name]()
		return
	}
	names := slices.Sorted(maps.Keys(programs))
	fmt.Fprintf(os.Stderr, "usage: aura PROGRAM [options]\nThe programs are: %s\n", strings.Join(names, ", "))
	os.Exit(2)
}
