package conf

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// SessionKeys are the hotkeys of the session when its config does not change them.
var SessionKeys = map[string]string{"print": "aura-shot", "shift+print": "aura-shot -window", "super+l": "aura-session lock",
	"super+e": "aura-files"}

// UserFolder finds a folder such as PICTURES, which can have a name in the user's language.
func UserFolder(name, fallback string) string {
	f, err := os.Open(filepath.Join(UserDir(), "user-dirs.dirs"))
	if err == nil {
		defer f.Close()
		for sc := bufio.NewScanner(f); sc.Scan(); {
			k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
			if !ok || k != "XDG_"+name+"_DIR" {
				continue
			}
			v = strings.Trim(v, `"`)
			if rest, ok := strings.CutPrefix(v, "$HOME"); ok {
				v = Home() + rest
			}
			if filepath.IsAbs(v) {
				return filepath.Clean(v)
			}
		}
	}
	return filepath.Join(Home(), fallback)
}
