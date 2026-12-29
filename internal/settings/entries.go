package settings

// Entry is something that can be found in the settings.
type Entry struct {
	Page, Label string
	Words       []string
}

// pageWords are other names for the pages.
var pageWords = map[string][]string{
	"Look":               {"вигляд", "тема", "appearance"},
	"Dock":               {"док"},
	"Panel":              {"панель"},
	"Notifications":      {"сповіщення"},
	"Search and windows": {"пошук", "вікна"},
	"Screens":            {"монітор", "екран", "display", "monitor", "resolution"},
	"Aura":               {"аура", "світло", "glow"},
	"Voice":              {"голос", "диктовка", "dictation"},
	"Hotkeys":            {"клавіші", "shortcuts"},
	"Keyboard":           {"клавіатура", "розкладка", "layout"},
	"Mouse and touchpad": {"миша", "мишка", "тачпад", "вказівник", "pointer", "trackpad"},
	"Power and lock":     {"живлення", "блокування", "сон"},
	"Login":              {"вхід", "автозапуск", "autostart"},
	"AI agents":          {"mcp", "агенти", "ші", "claude"},
}

var labelWords = map[string][]string{
	"Theme":                {"тема"},
	"Picture":              {"шпалери", "wallpaper", "background picture"},
	"Font":                 {"шрифт"},
	"Icons":                {"іконки"},
	"Icon size":            {"розмір іконок"},
	"Accent":               {"акцент", "колір"},
	"Background":           {"фон"},
	"Mouse speed":          {"швидкість миші", "pointer speed"},
	"Touchpad speed":       {"швидкість тачпада", "pointer speed"},
	"Natural scrolling":    {"природне прокручування", "зворотне прокручування", "natural scroll", "scrolling"},
	"Left-handed":          {"ліворукий", "шульга", "left handed", "left handed mouse"},
	"Tap to click":         {"тап", "дотик", "tap", "tapping"},
	"Disable while typing": {"вимкнути під час набору", "блокувати під час друку", "disable while typing", "typing"},
}

// Entries are all pages, and the options that are always there.
func Entries() (list []Entry) {
	for _, p := range pages(&trial{}) {
		list = append(list, Entry{p.name, p.name, pageWords[p.name]})
		options := p.options
		if p.listed {
			options = p.fresh()
		}
		for _, o := range options {
			if o.label != "" && o.kind != heading {
				list = append(list, Entry{p.name, o.label, labelWords[o.label]})
			}
		}
	}
	return list
}
