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
	"Power and lock":     {"живлення", "блокування", "сон"},
	"Login":              {"вхід", "автозапуск", "autostart"},
	"AI agents":          {"mcp", "агенти", "ші", "claude"},
}

var labelWords = map[string][]string{
	"Theme":      {"тема"},
	"Picture":    {"шпалери", "wallpaper", "background picture"},
	"Font":       {"шрифт"},
	"Icons":      {"іконки"},
	"Icon size":  {"розмір іконок"},
	"Accent":     {"акцент", "колір"},
	"Background": {"фон"},
}

// Entries are all pages, and the options that are always there.
func Entries() (list []Entry) {
	for _, p := range pages(&trial{}) {
		list = append(list, Entry{p.name, p.name, pageWords[p.name]})
		for _, o := range p.options {
			if o.label != "" && o.kind != heading {
				list = append(list, Entry{p.name, o.label, labelWords[o.label]})
			}
		}
	}
	return list
}
