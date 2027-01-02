package scenario

import "testing"

// spec: dictation/language
func TestDictationLanguage(t *testing.T) {
	d := start(t, config("listen", "model = after\nlanguage = uk-UA\n"))

	d.step("When the model is By phrases, the settings still let you choose the language.")
	if got := settingText(settingOf(d, d.settings(""), "listen.language")); got != "uk-UA" {
		d.fail("the settings to offer the language uk-UA", got)
	}
	d.setting("listen.language", "en-US")
	file := d.cfg("listen")
	d.until("the dictation config keeps language = en-US", func() bool { return hasConfig(file.text(), "language", "en-US") })
	if !hasConfig(file.text(), "model", "after") {
		d.fail("the model still after", file.text())
	}
}
