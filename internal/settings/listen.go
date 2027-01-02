package settings

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/speech"
)

// speechModels are the usual one, the second one of setup.sh if it is there, and those the user has added.
func speechModels() []string {
	list := []string{"live|Usual"}
	if _, err := os.Stat(filepath.Join(speech.Dir(speech.Listen), "model-after/tokens.txt")); err == nil {
		list = append(list, "after|By phrases")
	}
	found, _ := filepath.Glob(filepath.Join(conf.DataDir(), "aura", "models", "*", "tokens.txt"))
	for _, f := range found {
		list = append(list, filepath.Base(filepath.Dir(f)))
	}
	return list
}

// speechLanguages are the common ones of the live model, which knows more.
var speechLanguages = []string{"auto|Any", "uk-UA|Ukrainian", "en-US|English", "en-GB|English (UK)", "pl-PL|Polish", "de-DE|German",
	"fr-FR|French", "es-ES|Spanish", "it-IT|Italian", "pt-PT|Portuguese", "pt-BR|Portuguese (Brazil)", "nl-NL|Dutch",
	"cs-CZ|Czech", "sk-SK|Slovak", "ro-RO|Romanian", "hu-HU|Hungarian", "lt-LT|Lithuanian", "lv-LV|Latvian", "et-EE|Estonian",
	"fi-FI|Finnish", "sv-SE|Swedish", "tr-TR|Turkish", "ja-JP|Japanese", "ko-KR|Korean", "zh-CN|Chinese"}

// partSwitch turns a part on, which also downloads it.
func partSwitch(part, label, help string) option {
	key, lines := option{file: "session", key: part}, option{file: "session", key: "autostart"}
	if !speech.Ready(part) {
		size := "0.5 GB"
		if part == speech.Frieren {
			size = "0.1 GB"
		}
		help += ". Downloads " + size + " when it is turned on"
		if key.get() == "true" {
			help = "It is being downloaded. A notification comes when it is ready"
		}
	}
	return option{kind: toggle, id: "session." + part, label: label, help: help, value: "false",
		read: func() string {
			return strconv.FormatBool(key.get() == "true" || part == speech.Listen && slices.ContainsFunc(lines.all(), speech.OldStart))
		},
		write: func(v string) error {
			return save("session", func(f *conf.File) {
				f.Set(part, v)
				if part == speech.Listen {
					if all := f.All("autostart"); slices.ContainsFunc(all, speech.OldStart) {
						f.Set("autostart", slices.DeleteFunc(all, speech.OldStart)...)
					}
				}
			}, false)
		}}
}

func voiceOptions() []option {
	list := append([]option{{kind: heading, label: "Dictation"},
		partSwitch(speech.Listen, "Type what you say", "Works offline, while you hold a key")}, listenOptions()...)
	return append(list, option{kind: heading, label: "Frieren"},
		partSwitch(speech.Frieren, "Read text aloud", "For programs and scripts: aura-frieren \"text\""))
}

func listenOptions() []option {
	model := option{kind: pick, file: "listen", key: "model", label: "Model", value: "live", choices: speechModels(),
		help: "Your own ones go into ~/.local/share/aura/models"}
	list := []option{
		{kind: pick, file: "listen", key: "key", label: "Hold this key and speak", value: "Control_R",
			choices: []string{"Control_R|Right Ctrl", "Control_L|Left Ctrl", "Alt_R|Right Alt", "ISO_Level3_Shift|AltGr", "Alt_L|Left Alt",
				"Super_R|Right Super", "Super_L|Left Super", "Shift_R|Right Shift", "Shift_L|Left Shift"}},
		model,
	}
	language := option{kind: pick, file: "listen", key: "language", label: "Language", value: "auto", choices: speechLanguages}
	if model.get() == "after" {
		language.help = "By phrases only Ukrainian changes anything"
	}
	list = append(list, language)
	tag := option{file: "listen", key: "tag"}
	level := option{file: "listen", key: "level"}
	return append(list,
		option{kind: toggle, id: "listen.tag", label: "Mark as dictated", help: "Puts the text between <dictated> and </dictated>, for a chat with an AI", value: "false",
			read: func() string { return strconv.FormatBool(tag.get() != "") },
			write: func(v string) error {
				if v == "true" {
					return tag.set("dictated")
				}
				return tag.set("")
			}},
		option{kind: number, id: "listen.level", label: "Microphone level", help: "Set again before every recording", value: "0", low: 0, high: 1000, step: 5, from: 0, to: 400,
			show: func(n int) string {
				if n == 0 {
					return "Leave alone"
				}
				return percent(n)
			},
			read: func() string {
				f, _ := strconv.ParseFloat(level.get(), 64)
				return strconv.Itoa(int(f*100 + .5))
			},
			write: func(v string) error {
				n, err := strconv.Atoi(v)
				if err != nil || n == 0 {
					return level.set("")
				}
				return level.set(strconv.FormatFloat(float64(n)/100, 'f', 2, 64))
			}},
		option{kind: number, file: "listen", key: "idle", label: "Free the memory after", help: "Without speech. The next time it starts slower", value: "3",
			low: 1, high: 1440, stops: []int{1, 2, 3, 5, 10, 15, 30, 60, 120, 480}, show: minutes})
}
