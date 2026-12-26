package session

import (
	"cmp"
	"log"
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

// userConfig reads the config of Openbox, and tells whether it is the user's own one.
func userConfig() (rc []byte, own bool, err error) {
	dirs := append([]string{conf.UserDir()}, filepath.SplitList(cmp.Or(os.Getenv("XDG_CONFIG_DIRS"), "/etc/xdg"))...)
	for i, d := range append(dirs, "/etc/xdg") { // the last one is where Openbox itself looks last
		if rc, err = os.ReadFile(filepath.Join(d, "openbox", "rc.xml")); err == nil {
			return rc, i == 0, nil
		}
	}
	return nil, false, err
}

// ourFrames tells whether the frames are ours: when they are chosen, or when the user has no config of Openbox.
func ourFrames(frames string) bool {
	_, own, err := userConfig()
	return err == nil && (frames == "aura" || frames == "auto" && !own)
}

// openboxConfig writes the copy and returns its path. The frames are a theme of Openbox, aura for ours, or auto.
func openboxConfig(frames string) (string, error) {
	rc, _, err := userConfig()
	if err != nil {
		return "", err
	}
	p := conf.StatePath("openbox.xml")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return "", err
	}
	text := withOurMenus(string(rc), program("aura-menu"))
	switch {
	case ourFrames(frames):
		theme, err := conf.LoadTheme()
		if err != nil {
			log.Print(err) // what could be read is used
		}
		if dir, err := writeFrames(theme); err != nil {
			log.Print("frames: ", err)
		} else {
			text = withFrames(text, dir, true)
		}
	case frames != "auto":
		text = withFrames(text, frames, false)
	}
	return p, conf.WriteFile(p, []byte(text))
}
