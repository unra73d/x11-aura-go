package session

import (
	"cmp"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

// The menus of Openbox look foreign and offer things that belong to the session, so it runs
// with a copy of its config in which our own menus take their place.

var (
	showMenu = regexp.MustCompile(`<action\s+name="ShowMenu"\s*>\s*<menu>\s*([^<\s]+)\s*</menu>\s*</action>`)
	menuFile = regexp.MustCompile(`[ \t]*<file>\s*(/[^<]*?)\s*</file>\n?`)
	ourMenus = map[string]string{"root-menu": "desktop", "client-menu": "window",
		"client-list-menu": "windows", "client-list-combined-menu": "windows"}
)

func withOurMenus(rc, program string) string {
	rc = showMenu.ReplaceAllStringFunc(rc, func(s string) string {
		if which := ourMenus[showMenu.FindStringSubmatch(s)[1]]; which != "" {
			program := strings.NewReplacer("&", "&amp;", "<", "&lt;").Replace(program)
			return `<action name="Execute"><command>` + program + " " + which + `</command></action>`
		}
		return s
	})
	return menuFile.ReplaceAllStringFunc(rc, func(s string) string { // Openbox complains about missing ones
		if exists(menuFile.FindStringSubmatch(s)[1]) {
			return s
		}
		return ""
	})
}

// openboxConfig writes the copy and returns its path.
func openboxConfig() (string, error) {
	var rc []byte
	err := os.ErrNotExist
	dirs := append([]string{conf.UserDir()}, filepath.SplitList(cmp.Or(os.Getenv("XDG_CONFIG_DIRS"), "/etc/xdg"))...)
	for _, d := range dirs {
		if rc, err = os.ReadFile(filepath.Join(d, "openbox", "rc.xml")); err == nil {
			break
		}
	}
	if err != nil {
		return "", err
	}
	p := conf.StatePath("openbox.xml")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return "", err
	}
	return p, conf.WriteFile(p, []byte(withOurMenus(string(rc), program("aura-menu"))))
}
