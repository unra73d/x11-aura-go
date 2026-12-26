package session

import (
	"strings"
	"time"

	"github.com/unra73d/x11-aura-go/internal/ui"
)

// layoutNames are the languages as their speakers write them. Others show the code of the layout.
var layoutNames = map[string]string{
	"us": "English", "gb": "English (UK)", "ua": "Українська", "pl": "Polski", "de": "Deutsch", "fr": "Français",
	"es": "Español", "it": "Italiano", "pt": "Português", "br": "Português (Brasil)", "cz": "Čeština", "sk": "Slovenčina",
	"nl": "Nederlands", "se": "Svenska", "no": "Norsk", "dk": "Dansk", "fi": "Suomi", "ee": "Eesti", "lv": "Latviešu",
	"lt": "Lietuvių", "ro": "Română", "hu": "Magyar", "bg": "Български", "gr": "Ελληνικά", "tr": "Türkçe", "ge": "ქართული",
	"il": "עברית", "rs": "Српски", "hr": "Hrvatski", "si": "Slovenščina",
}

func layoutTitle(layouts []string, group int) string {
	if len(layouts) < 2 || group >= len(layouts) {
		return "" // there is nothing to switch
	}
	if n := layoutNames[layouts[group]]; n != "" {
		return n
	}
	return strings.ToUpper(layouts[group])
}

// layoutChanged tells which layout the user has switched to. Dictation switches layouts too while it types,
// and a click on the dock shows the result there: these do it without a key, so nothing is said.
func (k *keyboard) layoutChanged(e ui.XkbEvent) {
	if e.Kind != ui.XkbStateNotify || e.Key == 0 || !k.tellLayout.Load() {
		return
	}
	if t := layoutTitle(k.x.Layouts(), int(e.Group)); t != "" {
		select { // only the newest one counts
		case <-k.layout:
		default:
		}
		k.layout <- t
	}
}

func (k *keyboard) showLayouts() {
	for t := range k.layout {
		showNote(t, "", "input-keyboard", nil, time.Second)
	}
}
