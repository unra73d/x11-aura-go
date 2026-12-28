package main

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

// These end soon, ignore SIGHUP or have a config of their own, so they are not reloaded.
var once = []string{"auth", "get", "greeter", "key", "mcp", "menu", "session", "settings", "shot"}

func TestProgramLists(t *testing.T) {
	b, err := os.ReadFile("../../build.sh")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`(?m)^for p in (.*); do$`).FindSubmatch(b)
	if m == nil {
		t.Fatal("no loop over the links in build.sh")
	}
	links := strings.Fields(string(m[1]))
	for name := range programs {
		// Session is a program of its own beside aura, and nobody starts desktop by a link.
		if linked := slices.Contains(links, name); linked == (name == "session" || name == "desktop") {
			t.Errorf("%s: a link in build.sh is %v", name, linked)
		}
		if listed := slices.Contains(conf.Programs(), "aura-"+name); listed == slices.Contains(once, name) {
			t.Errorf("%s: say in conf or here whether it reads its config again", name)
		}
	}
	for _, name := range links {
		if programs[name] == nil {
			t.Errorf("build.sh links %s, which is no program", name)
		}
	}
	for _, name := range conf.Programs() {
		if p := strings.TrimPrefix(name, "aura-"); programs[p] == nil && p != "listen" { // it is built from ./listen
			t.Errorf("conf lists %s, which is no program", name)
		}
	}
}
