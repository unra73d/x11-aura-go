package scenario

import (
	"encoding/json"
	"fmt"
	"image"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/test/desk"
)

// spec: keyboard/languages
func TestKeyboardLanguages(t *testing.T) {
	const session = "dock = true\npanel = false\nkeyboard = us,cz,mn\n"
	d := start(t, dock("keyboard"), config("session", session))
	expectXkbLayouts(d, []string{"us", "cz", "mn"})

	// The widget of the plain Czech layout is what Czech with a variant must look like too.
	english := widgetShot(d)
	setGroupByScroll(d, 1, 3)
	waitFor(d, "the keyboard widget changes for Czech", func() (bool, string, bool) {
		now := d.Grab(d.widget().wait())
		return true, fmt.Sprintf("%d pixels differ", pixelsDifferent(english, now)), pixelsDifferent(english, now) > 0
	})
	plainCzech := widgetShot(d)
	setGroupByScroll(d, 0, 3)

	d.must(d.With("aura-settings", []string{"-page", "Keyboard"}, func() error {
		d.step("When the user opens the settings of a language, Aura offers the layout variants that the system lists for that language.")
		clickSettingsRow(d, "Czech")
		d.word("Czech (QWERTY)").isThere()

		d.step("When the user chooses a variant, Aura uses it for that layout at once and keeps it.")
		d.text("Czech (QWERTY)").click()
		expectConfigLayouts(d, "keyboard", []string{"us", "cz(qwerty)", "mn"})
		expectXkbLayouts(d, []string{"us", "cz(qwerty)", "mn"})
		reload(d)
		expectConfigLayouts(d, "keyboard", []string{"us", "cz(qwerty)", "mn"})
		expectXkbLayouts(d, []string{"us", "cz(qwerty)", "mn"})

		d.step("When a language has no variants, its settings offer only its default layout.")
		clickSettingsRow(d, "Mongolian")
		for _, l := range settingsLines(d) {
			if strings.Contains(strings.ToLower(l.Text), "mongolian") && strings.Contains(l.Text, "(") {
				d.fail("only the default layout of Mongolian", l.Text)
			}
		}
		d.Key("Down")
		d.Key("Return")
		time.Sleep(500 * time.Millisecond)
		expectConfigLayouts(d, "keyboard", []string{"us", "cz(qwerty)", "mn"})
		expectXkbLayouts(d, []string{"us", "cz(qwerty)", "mn"})
		return nil
	}))

	d.step("When Aura shows a layout in a notification, it shows the language name, such as Čeština.")
	setGroupByScroll(d, 0, 3)
	d.Key("Control", "space")
	waitFor(d, "the layout group 1", func() (bool, string, bool) {
		g, err := keyboardGroup(d)
		return true, fmt.Sprint(g), err == nil && g == 1
	})
	var shown string
	waitFor(d, "the layout notification says Čeština", func() (bool, string, bool) {
		text := notificationText(d)
		ok := strings.Contains(foldText(text), foldText("Čeština"))
		if ok {
			shown = text
		}
		return true, text, ok
	})
	if strings.Contains(foldText(shown), "qwerty") {
		d.fail("the language name in the notification", shown)
	}

	d.step("When the keyboard widget shows a layout, it shows the language, not the variant.")
	d.Move(0, 0)
	waitFor(d, "the keyboard widget shows Czech as for the plain layout", func() (bool, string, bool) {
		now := d.Grab(d.widget().wait())
		diff := pixelsDifferent(plainCzech, now)
		return true, fmt.Sprintf("%d pixels differ", diff), diff == 0
	})

	d.step("When the settings list layouts, they show the language, such as Czech, not the variant or the raw entry.")
	d.must(d.With("aura-settings", []string{"-page", "Keyboard"}, func() error {
		var text string
		waitFor(d, "the settings list Czech", func() (bool, string, bool) {
			text = settingsText(d)
			return true, text, strings.Contains(foldText(text), "czech")
		})
		if strings.Contains(foldText(text), "qwerty") || rawToken.MatchString(text) {
			d.fail("the language name Czech, without the variant or raw entry", text)
		}
		return nil
	}))
}

// spec: keyboard/sections
func TestKeyboardSections(t *testing.T) {
	d := start(t, config("session", ""))
	d.must(desk.Run("setxkbmap", "-layout", "us"))
	expectXkbLayouts(d, []string{"us"})

	d.must(d.With("aura-settings", []string{"-page", "Keyboard"}, func() error {
		d.step("When the user adds a layout to the main list or to the secondary list, it goes into that list.")
		if got := layoutEntries(d, "keyboard"); len(got) != 0 {
			d.fail("no keyboard line before the first add", d.config("session"))
		}
		addLayout(d, 0, "czech", "Czech")
		expectConfigLayouts(d, "keyboard", []string{"us", "cz"})
		expectConfigLayouts(d, "keyboard_secondary", nil)
		expectXkbLayouts(d, []string{"us", "cz"})
		addLayout(d, 1, "german", "German")
		expectConfigLayouts(d, "keyboard", []string{"us", "cz"})
		expectConfigLayouts(d, "keyboard_secondary", []string{"de"})
		expectXkbLayouts(d, []string{"us", "cz", "de"})

		d.step("When the user removes a layout from a list, it leaves that list only.")
		removeLayout(d, "Czech")
		expectConfigLayouts(d, "keyboard", []string{"us"})
		expectConfigLayouts(d, "keyboard_secondary", []string{"de"})
		expectXkbLayouts(d, []string{"us", "de"})
		removeLayout(d, "German")
		expectConfigLayouts(d, "keyboard", []string{"us"})
		expectConfigLayouts(d, "keyboard_secondary", nil)
		expectXkbLayouts(d, []string{"us"})

		d.step("When the user changes the order of a list, Aura uses the new order.")
		addLayout(d, 0, "czech", "Czech")
		expectConfigLayouts(d, "keyboard", []string{"us", "cz"})
		expectXkbLayouts(d, []string{"us", "cz"})
		czech, english := d.text("Czech").wait(), d.text("English (US)").wait()
		drag(d, mid(czech), image.Pt(mid(english).X, english.Min.Y+1))
		var mainOrder []string
		waitFor(d, "the main list changes order", func() (bool, string, bool) {
			mainOrder = layoutEntries(d, "keyboard")
			return true, strings.Join(mainOrder, ","), !slices.Equal(mainOrder, []string{"us", "cz"})
		})
		reload(d)
		expectXkbLayouts(d, mainOrder)
		expectConfigLayouts(d, "keyboard", mainOrder)
		d.Key("Delete") // the row that was dragged has the focus
		expectConfigLayouts(d, "keyboard", []string{"us"})
		expectXkbLayouts(d, []string{"us"})

		addLayout(d, 1, "czech", "Czech")
		expectConfigLayouts(d, "keyboard_secondary", []string{"cz"})
		addLayout(d, 1, "german", "German")
		expectConfigLayouts(d, "keyboard_secondary", []string{"cz", "de"})
		expectXkbLayouts(d, []string{"us", "cz", "de"})
		german, czech := d.text("German").wait(), d.text("Czech").wait()
		drag(d, mid(german), image.Pt(mid(czech).X, czech.Min.Y+1))
		var order []string
		waitFor(d, "the secondary list changes order", func() (bool, string, bool) {
			order = layoutEntries(d, "keyboard_secondary")
			return true, strings.Join(order, ","), !slices.Equal(order, []string{"cz", "de"})
		})
		reload(d)
		expectXkbLayouts(d, append([]string{"us"}, order...))
		expectConfigLayouts(d, "keyboard_secondary", order)

		d.step("When the main list has one layout, Aura keeps it and does not let the user remove it.")
		d.text("English (US)").clickAt(0.92, 0.5)
		time.Sleep(500 * time.Millisecond)
		expectConfigLayouts(d, "keyboard", []string{"us"})
		expectConfigLayouts(d, "keyboard_secondary", []string{"de", "cz"})
		expectXkbLayouts(d, []string{"us", "de", "cz"})
		return nil
	}))

	d.step("When the two lists together have four layouts, Aura offers no fifth.")
	d.must(d.With("aura-settings", []string{"-page", "Keyboard"}, func() error {
		addLayout(d, 1, "ukr", "Ukrainian")
		expectConfigLayouts(d, "keyboard", []string{"us"})
		expectConfigLayouts(d, "keyboard_secondary", []string{"de", "cz", "ua"})
		expectXkbLayouts(d, []string{"us", "de", "cz", "ua"})
		before := settingsLines(d)
		if rows := addLayoutRows(d); len(rows) > 0 {
			clickAddRow(d, rows[len(rows)-1])
			if newSettingsLineWithin(d, before, 1500*time.Millisecond) {
				d.Type("armen")
				d.Key("Return")
				time.Sleep(500 * time.Millisecond)
			} else {
				time.Sleep(300 * time.Millisecond)
			}
		} else {
			time.Sleep(300 * time.Millisecond)
		}
		expectConfigLayouts(d, "keyboard", []string{"us"})
		expectConfigLayouts(d, "keyboard_secondary", []string{"de", "cz", "ua"})
		expectXkbLayouts(d, []string{"us", "de", "cz", "ua"})
		return nil
	}))
}

// spec: keyboard/agents
func TestKeyboardAgents(t *testing.T) {
	d := start(t, config("session", "keyboard = us,cz(qwerty)\n"))
	expectXkbLayouts(d, []string{"us", "cz(qwerty)"})

	d.step("When an agent asks for the status, it gets each layout as the X server names it, with its variant.")
	var status struct {
		Layouts []string `json:"layouts"`
	}
	d.must(json.Unmarshal([]byte(d.mcpBasic("status", map[string]any{})), &status))
	if !slices.Equal(status.Layouts, []string{"us", "cz(qwerty)"}) {
		d.fail("layouts us,cz(qwerty)", fmt.Sprint(status.Layouts))
	}
	if got := xkbLayouts(d); !slices.Equal(status.Layouts, got) {
		d.fail("the X server's layout list", fmt.Sprint(status.Layouts)+" vs "+fmt.Sprint(got))
	}

	d.step("When an agent switches to a layout, it can name one with a variant and Aura switches to it.")
	d.mcpBasic("keyboard_layout", map[string]any{"layout": "cz(qwerty)"})
	waitFor(d, "the layout group of cz(qwerty)", func() (bool, string, bool) {
		g, err := keyboardGroup(d)
		return true, fmt.Sprint(g), err == nil && g == 1
	})

	d.step("When an agent changes the main or the secondary layouts in the settings, the change applies.")
	d.setting("keyboard.layouts", "us", "ua", "cz(qwerty)")
	expectXkbLayouts(d, []string{"us", "ua", "cz(qwerty)"})
	d.setting("keyboard.secondary", "de")
	expectConfigLayouts(d, "keyboard", []string{"us", "ua", "cz(qwerty)"})
	expectConfigLayouts(d, "keyboard_secondary", []string{"de"})
	expectXkbLayouts(d, []string{"us", "ua", "cz(qwerty)", "de"})
}

// spec: keyboard/switch
func TestKeyboardMainHotkey(t *testing.T) {
	d := start(t, config("session", "keyboard = us,ua\nkeyboard_secondary = de,cz\n"))
	expectXkbLayouts(d, []string{"us", "ua", "de", "cz"})

	d.step("When the user presses the main hotkey, the next main layout comes; after the last main comes the first.")
	setGroup(d, "us", 0)
	pressExpectGroup(d, 1, "Super", "space")
	pressExpectGroup(d, 0, "Super", "space")

	d.step("When the current layout is secondary, the main hotkey goes to the first main layout.")
	setGroup(d, "de", 2)
	pressExpectGroup(d, 0, "Super", "space")
	setGroup(d, "cz", 3)
	pressExpectGroup(d, 0, "Super", "space")

	d.step("When the user changes the main hotkey or the full-cycle hotkey in the settings, Aura uses the new keys at once and keeps them.")
	d.must(d.With("aura-settings", []string{"-page", "Keyboard"}, func() error {
		clickSettingsRight(d, "Super+Space")
		time.Sleep(200 * time.Millisecond)
		d.Key("Control", "Alt", "k")
		expectConfigHotkey(d, "keyboard_key", "Control", "Alt", "k")
		return nil
	}))
	setGroup(d, "us", 0)
	d.until("the session takes the new main hotkey from the file", func() bool {
		d.Key("Control", "Alt", "k")
		time.Sleep(300 * time.Millisecond)
		g, err := keyboardGroup(d)
		return err == nil && g == 1
	})
	setGroup(d, "us", 0)
	pressExpectGroup(d, 1, "Control", "Alt", "k")
	expectGroupStays(d, 1, "Super", "space")
	reload(d)
	setGroup(d, "us", 0)
	pressExpectGroup(d, 1, "Control", "Alt", "k")
	expectConfigHotkey(d, "keyboard_key", "Control", "Alt", "k")

	d.step("When layout notifications are on and the main hotkey changes the layout, Aura shows the notification once; when the layout does not change, it shows nothing.")
	writeSession(d, "keyboard = us,ua\nkeyboard_secondary = de,cz\nlayout_note = true\n")
	expectXkbLayouts(d, []string{"us", "ua", "de", "cz"})
	setGroup(d, "us", 0)
	expectOneNotification(d, "the main hotkey changes the layout", func() {
		d.Key("Super", "space")
	})
	expectGroup(d, 1)

	writeSession(d, "keyboard = us\nkeyboard_secondary = de,cz\nlayout_note = true\n")
	expectXkbLayouts(d, []string{"us", "de", "cz"})
	setGroup(d, "us", 0)
	expectNoNotification(d, "the main hotkey does not change the layout", func() {
		d.Key("Super", "space")
	})
	expectGroup(d, 0)

	writeSession(d, "keyboard = us,ua\nkeyboard_secondary = de,cz\nlayout_note = false\n")
	expectXkbLayouts(d, []string{"us", "ua", "de", "cz"})
	setGroup(d, "us", 0)
	expectNoNotification(d, "the main hotkey with layout_note off", func() {
		d.Key("Super", "space")
	})
	expectGroup(d, 1)
}

// spec: keyboard/switch
func TestKeyboardFullCycle(t *testing.T) {
	d := start(t, config("session", "keyboard = us,ua\nkeyboard_secondary = de,cz\n"))
	expectXkbLayouts(d, []string{"us", "ua", "de", "cz"})

	d.step("When the file names layouts but neither hotkey, Super+Space switches the main layouts and Ctrl+Space switches all layouts.")
	text := d.config("session")
	if sessionValue(text, "keyboard_key") != "" || sessionValue(text, "keyboard_switch") != "" {
		d.fail("a file without keyboard_key and keyboard_switch", text)
	}
	setGroup(d, "us", 0)
	pressExpectGroup(d, 1, "Super", "space")
	pressExpectGroup(d, 0, "Super", "space")
	pressExpectGroup(d, 1, "Control", "space")
	pressExpectGroup(d, 2, "Control", "space")

	d.step("When the user presses the full-cycle hotkey, the next layout comes, main layouts first and then secondary; after the last comes the first.")
	setGroup(d, "us", 0)
	pressExpectGroup(d, 1, "Control", "space")
	pressExpectGroup(d, 2, "Control", "space")
	pressExpectGroup(d, 3, "Control", "space")
	pressExpectGroup(d, 0, "Control", "space")

	d.step("When the user changes the main hotkey or the full-cycle hotkey in the settings, Aura uses the new keys at once and keeps them.")
	d.must(d.With("aura-settings", []string{"-page", "Keyboard"}, func() error {
		clickSettingsRight(d, "Ctrl+Space")
		clickSettingsChoice(d, "Left Shift")
		expectConfigValue(d, "keyboard_switch", "grp:lshift_toggle")
		return nil
	}))
	expectXkbOption(d, "grp:lshift_toggle")
	setGroup(d, "us", 0)
	pressExpectGroup(d, 1, "Shift")
	expectGroupStays(d, 1, "Control", "space")
	reload(d)
	expectConfigValue(d, "keyboard_switch", "grp:lshift_toggle")
	setGroup(d, "us", 0)
	pressExpectGroup(d, 1, "Shift")

	// Saving a hotkey from an empty session file adopts the layouts and options the settings show from the system.
	d.cfg("session").set("")
	d.must(desk.Run("setxkbmap", "-layout", "us,cz", "-variant", ",qwerty", "-option", "grp:alt_shift_toggle"))
	reload(d)
	expectXkbOption(d, "grp:alt_shift_toggle")
	switchLabel := xkbOptionLabel(d, "grp:alt_shift_toggle")
	d.must(d.With("aura-settings", []string{"-page", "Keyboard"}, func() error {
		waitFor(d, "the full-cycle pick shows the system switch "+switchLabel, func() (bool, string, bool) {
			text := settingsText(d)
			return true, text, strings.Contains(foldText(text), foldText(switchLabel))
		})
		clickSettingsRight(d, "Super+Space")
		time.Sleep(200 * time.Millisecond)
		d.Key("Control", "Alt", "k")
		expectConfigHotkey(d, "keyboard_key", "Control", "Alt", "k")
		expectConfigValue(d, "keyboard_switch", "grp:alt_shift_toggle")
		expectConfigLayouts(d, "keyboard", []string{"us", "cz(qwerty)"})
		return nil
	}))
	expectXkbLayouts(d, []string{"us", "cz(qwerty)"})
	expectXkbOption(d, "grp:alt_shift_toggle")
	setGroup(d, "us", 0)
	pressExpectGroup(d, 1, "Control", "Alt", "k")
	setGroup(d, "us", 0)
	pressExpectGroup(d, 1, "Alt", "Shift")
	reload(d)
	expectConfigLayouts(d, "keyboard", []string{"us", "cz(qwerty)"})
	expectConfigHotkey(d, "keyboard_key", "Control", "Alt", "k")
	expectConfigValue(d, "keyboard_switch", "grp:alt_shift_toggle")
	expectXkbLayouts(d, []string{"us", "cz(qwerty)"})
	setGroup(d, "us", 0)
	pressExpectGroup(d, 1, "Control", "Alt", "k")
	setGroup(d, "us", 0)
	pressExpectGroup(d, 1, "Alt", "Shift")

	d.step("When a hand-edited full-cycle hotkey has the same keys as the main hotkey, the main hotkey works and the full-cycle hotkey does not.")
	writeSession(d, "keyboard = us,ua\nkeyboard_secondary = de,cz\nkeyboard_key = super+space\nkeyboard_switch = grp:win_space_toggle\n")
	expectXkbLayouts(d, []string{"us", "ua", "de", "cz"})
	expectNoXkbGroupSwitch(d)
	setGroup(d, "us", 0)
	pressExpectGroup(d, 1, "Super", "space")
	expectGroupStays(d, 1, "Control", "space")
	pressExpectGroup(d, 0, "Super", "space")

	writeSession(d, "keyboard = us,ua\nkeyboard_secondary = de,cz\nkeyboard_key = ctrl+space\nkeyboard_options = grp:ctrl_space_toggle\n")
	expectXkbLayouts(d, []string{"us", "ua", "de", "cz"})
	expectNoXkbGroupSwitch(d)
	setGroup(d, "us", 0)
	pressExpectGroup(d, 1, "Control", "space")
	pressExpectGroup(d, 0, "Control", "space")
}

// spec: keyboard/file
func TestKeyboardFile(t *testing.T) {
	old := "# my keyboard\nkeyboard = us,ua,cz(qwerty)\nkeyboard_options = grp:win_space_toggle,compose:ralt\n# keep this\n"
	d := start(t, config("session", old))
	expectXkbLayouts(d, []string{"us", "ua", "cz(qwerty)"})

	d.step("When an old file has the layout list us,ua,cz(qwerty), Aura uses those as main layouts, with the QWERTY variant of Czech.")
	expectXkbLayouts(d, []string{"us", "ua", "cz(qwerty)"})
	expectConfigLayouts(d, "keyboard_secondary", nil)
	setGroup(d, "us", 0)
	pressExpectGroup(d, 1, "Super", "space")
	pressExpectGroup(d, 2, "Super", "space")
	pressExpectGroup(d, 0, "Super", "space")

	d.step("When an old file switches layouts with grp:win_space_toggle, Aura keeps Super+Space for the main layouts and uses Ctrl+Space for all layouts.")
	setGroup(d, "us", 0)
	pressExpectGroup(d, 1, "Super", "space")
	pressExpectGroup(d, 2, "Super", "space")
	pressExpectGroup(d, 0, "Super", "space")
	pressExpectGroup(d, 1, "Control", "space")
	pressExpectGroup(d, 2, "Control", "space")
	pressExpectGroup(d, 0, "Control", "space")

	d.step("When the file has secondary layouts, Aura puts them after the main layouts in the full-cycle order.")
	writeSession(d, "# order\nkeyboard = us,ua\nkeyboard_secondary = de,cz\n")
	expectConfigLayouts(d, "keyboard", []string{"us", "ua"})
	expectConfigLayouts(d, "keyboard_secondary", []string{"de", "cz"})
	expectXkbLayouts(d, []string{"us", "ua", "de", "cz"})
	setGroup(d, "us", 0)
	pressExpectGroup(d, 1, "Control", "space")
	pressExpectGroup(d, 2, "Control", "space")
	pressExpectGroup(d, 3, "Control", "space")
	pressExpectGroup(d, 0, "Control", "space")

	d.step("When the file has a bad layout entry or more than four layouts, Aura ignores what is wrong and uses the rest.")
	writeSessionWithError(d, "keyboard = us,badlayout,ua\nkeyboard_secondary = de\n")
	expectXkbLayouts(d, []string{"us", "ua", "de"})
	writeSessionWithError(d, "keyboard = us,ua,de\nkeyboard_secondary = cz,fr\n")
	expectXkbLayouts(d, []string{"us", "ua", "de", "cz"})

	d.step("When the user removes a layout in the settings, the file no longer has it, and comments and other lines stay.")
	writeSession(d, "# my keyboard\nkeyboard = us,ua,cz(qwerty)\nkeyboard_secondary = de\nkeyboard_options = compose:ralt\nlayout_note = false\n# keep this\n")
	expectXkbLayouts(d, []string{"us", "ua", "cz(qwerty)", "de"})
	d.must(d.With("aura-settings", []string{"-page", "Keyboard"}, func() error {
		removeLayout(d, "Czech")
		expectConfigLayouts(d, "keyboard", []string{"us", "ua"})
		expectConfigLayouts(d, "keyboard_secondary", []string{"de"})
		expectXkbLayouts(d, []string{"us", "ua", "de"})
		return nil
	}))
	text := d.config("session")
	for _, comment := range []string{"# my keyboard", "# keep this"} {
		if !strings.Contains(text, comment) {
			d.fail("the comment "+comment+" stays in the file", text)
		}
	}
	if strings.Contains(text, "cz(qwerty)") {
		d.fail("cz(qwerty) is gone from the file", text)
	}
	if !hasConfig(text, "layout_note", "false") {
		d.fail("layout_note = false stays in the file", text)
	}
	if opts := sessionValue(text, "keyboard_options"); !strings.Contains(opts, "compose:ralt") {
		d.fail("the other XKB option stays in the file", opts)
	}

	d.step("When the user saves keyboard settings from an old file, Aura writes the new full-cycle hotkey, drops the old switch option and keeps other options.")
	writeSession(d, "# old keyboard\nkeyboard = us,ua,cz\nkeyboard_options = grp:win_space_toggle,compose:ralt\nlayout_note = true\n")
	expectXkbLayouts(d, []string{"us", "ua", "cz"})
	d.must(d.With("aura-settings", []string{"-page", "Keyboard"}, func() error {
		removeLayout(d, "Czech")
		expectConfigLayouts(d, "keyboard", []string{"us", "ua"})
		return nil
	}))
	expectConfigValue(d, "keyboard_switch", "grp:ctrl_space_toggle")
	waitFor(d, "the old switch option is gone and compose:ralt stays", func() (bool, string, bool) {
		text := d.config("session")
		opts := sessionValue(text, "keyboard_options")
		return true, opts, !strings.Contains(opts, "grp:") && strings.Contains(opts, "compose:ralt")
	})
	text = d.config("session")
	if !strings.Contains(text, "# old keyboard") {
		d.fail("the comment # old keyboard stays in the file", text)
	}
	if !hasConfig(text, "layout_note", "true") {
		d.fail("layout_note = true stays in the file", text)
	}
	reload(d)
	expectXkbLayouts(d, []string{"us", "ua"})
	setGroup(d, "us", 0)
	pressExpectGroup(d, 1, "Super", "space")
	pressExpectGroup(d, 0, "Super", "space")
	pressExpectGroup(d, 1, "Control", "space")
	pressExpectGroup(d, 0, "Control", "space")

	d.step("When the file sets the main hotkey or the full-cycle hotkey to none, Aura turns that key off.")
	writeSession(d, "keyboard = us,ua\nkeyboard_secondary = de\nkeyboard_key = none\n")
	expectXkbLayouts(d, []string{"us", "ua", "de"})
	setGroup(d, "us", 0)
	expectGroupStays(d, 0, "Super", "space")
	pressExpectGroup(d, 1, "Control", "space")
	pressExpectGroup(d, 2, "Control", "space")

	writeSession(d, "keyboard = us,ua\nkeyboard_secondary = de\nkeyboard_key = super+space\nkeyboard_switch = none\n")
	expectXkbLayouts(d, []string{"us", "ua", "de"})
	setGroup(d, "us", 0)
	expectGroupStays(d, 0, "Control", "space")
	pressExpectGroup(d, 1, "Super", "space")
}

// widgetShot is the keyboard widget with the pointer away, once it has come to rest.
func widgetShot(d *desktop) *image.RGBA {
	d.Move(0, 0)
	var prev, cur *image.RGBA
	waitFor(d, "the keyboard widget comes to rest", func() (bool, string, bool) {
		cur = d.Grab(d.widget().wait())
		if prev != nil && pixelsDifferent(prev, cur) == 0 {
			return true, "", true
		}
		prev = cur
		return false, "still changing", false
	})
	return cur
}

// setGroupByScroll moves the current XKB group with the widget, which does not show a notification.
func setGroupByScroll(d *desktop, want byte, count int) {
	for range count {
		g, err := keyboardGroup(d)
		d.must(err)
		if g == want {
			return
		}
		d.widget().scroll(down, 1)
		next := (g + 1) % byte(count)
		waitFor(d, fmt.Sprintf("the layout group %d", next), func() (bool, string, bool) {
			got, err := keyboardGroup(d)
			return true, fmt.Sprint(got), err == nil && got == next
		})
		time.Sleep(700 * time.Millisecond) // the widget ignores another scroll while it is still turning
	}
	if g, _ := keyboardGroup(d); g != want {
		d.fail(fmt.Sprintf("the layout group %d", want), fmt.Sprint(g))
	}
}

var diacritics = strings.NewReplacer(
	"á", "a", "ä", "a", "č", "c", "ď", "d", "é", "e", "ě", "e", "í", "i", "ľ", "l", "ĺ", "l",
	"ň", "n", "ó", "o", "ô", "o", "ö", "o", "ř", "r", "ŕ", "r", "š", "s", "ť", "t", "ú", "u",
	"ů", "u", "ü", "u", "ý", "y", "ž", "z",
)

// foldText removes case, diacritics, spaces and punctuation, as OCR and the rules may write them alike.
func foldText(s string) string { return norm(diacritics.Replace(strings.ToLower(s))) }

func sessionValue(text, key string) string {
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok && strings.TrimSpace(k) == key {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func splitLayouts(v string) []string {
	return strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' })
}

func layoutEntries(d *desktop, key string) []string {
	return splitLayouts(sessionValue(d.config("session"), key))
}

func expectConfigLayouts(d *desktop, key string, want []string) {
	waitFor(d, fmt.Sprintf("%s = %s", key, strings.Join(want, ",")), func() (bool, string, bool) {
		got := layoutEntries(d, key)
		return true, fmt.Sprintf("%s = %s", key, strings.Join(got, ",")), slices.Equal(got, want)
	})
}

func xkbLayouts(d *desktop) []string {
	a := d.X.Atom("_XKB_RULES_NAMES")
	r, err := xproto.GetProperty(d.X.Conn, false, d.X.Root, a, xproto.AtomString, 0, 4096).Reply()
	if err != nil {
		return nil
	}
	parts := strings.Split(string(r.Value), "\x00")
	if len(parts) < 3 {
		return nil
	}
	return splitLayouts(parts[2])
}

func expectXkbLayouts(d *desktop, want []string) {
	waitFor(d, "XKB layouts "+strings.Join(want, ","), func() (bool, string, bool) {
		got := xkbLayouts(d)
		return true, "XKB layouts " + strings.Join(got, ","), slices.Equal(got, want)
	})
}

func xkbOptions(d *desktop) []string {
	a := d.X.Atom("_XKB_RULES_NAMES")
	r, err := xproto.GetProperty(d.X.Conn, false, d.X.Root, a, xproto.AtomString, 0, 4096).Reply()
	if err != nil {
		return nil
	}
	parts := strings.Split(string(r.Value), "\x00")
	if len(parts) < 5 {
		return nil
	}
	return splitLayouts(parts[4])
}

func expectXkbOption(d *desktop, want string) {
	d.Helper()
	waitFor(d, "XKB option "+want, func() (bool, string, bool) {
		got := xkbOptions(d)
		return true, "XKB options " + strings.Join(got, ","), slices.Contains(got, want)
	})
}

// xkbOptionLabel reads the label the rules give an option, as the settings pick shows it.
func xkbOptionLabel(d *desktop, option string) string {
	d.Helper()
	for _, path := range []string{"/usr/share/X11/xkb/rules/evdev.lst", "/usr/share/X11/xkb/rules/base.lst"} {
		b, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		inOptions := false
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "! ") {
				inOptions = line == "! option"
				continue
			}
			if !inOptions || line == "" || strings.HasPrefix(line, "!") {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) > 1 && fields[0] == option {
				return strings.TrimSpace(strings.TrimPrefix(line, option))
			}
		}
	}
	d.Fatalf("no label for the XKB option %s in the rules", option)
	return ""
}

func expectNoXkbGroupSwitch(d *desktop) {
	d.Helper()
	waitFor(d, "no grp: option on the X server", func() (bool, string, bool) {
		got := xkbOptions(d)
		for _, o := range got {
			if strings.HasPrefix(o, "grp:") {
				return true, "XKB options " + strings.Join(got, ","), false
			}
		}
		return true, "XKB options " + strings.Join(got, ","), true
	})
}

func settingsLines(d *desktop) []desk.Line {
	var out []desk.Line
	for _, w := range d.Windows("aura-settings") {
		lines, err := ocrLines(d.Grab(d.Rect(w)), "6")
		if err == nil {
			out = append(out, lines...)
		}
	}
	return out
}

func settingsText(d *desktop) string {
	var parts []string
	for _, l := range settingsLines(d) {
		parts = append(parts, l.Text)
	}
	return strings.Join(parts, " ")
}

func settingsSummary(lines []desk.Line) string {
	var parts []string
	for _, l := range lines {
		parts = append(parts, l.Text)
	}
	return strings.Join(parts, " | ")
}

func settingsRect(d *desktop) image.Rectangle {
	for _, w := range d.Windows("aura-settings") {
		return d.Rect(w)
	}
	return image.Rectangle{}
}

func absDiff(a, b int) int {
	if a < b {
		return b - a
	}
	return a - b
}

func isNewSettingsLine(l desk.Line, before []desk.Line) bool {
	for _, b := range before {
		if foldText(b.Text) == foldText(l.Text) && absDiff(b.Ink.Min.X, l.Ink.Min.X) < 8 && absDiff(b.Ink.Min.Y, l.Ink.Min.Y) < 8 {
			return false
		}
	}
	return true
}

func newSettingsLineWithin(d *desktop, before []desk.Line, max time.Duration) bool {
	end := time.Now().Add(max)
	for {
		for _, l := range settingsLines(d) {
			if strings.TrimSpace(l.Text) != "" && isNewSettingsLine(l, before) {
				return true
			}
		}
		if time.Now().After(end) {
			return false
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// clickSettingsRow clicks a language row and waits for its menu to open and come to rest.
func clickSettingsRow(d *desktop, label string) {
	p := mid(d.text(label).wait())
	d.Move(p.X, p.Y)
	before := d.Grab(settingsRect(d))
	d.Click(p.X, p.Y, left)
	waitFor(d, "the settings of "+label+" open", func() (bool, string, bool) {
		now := d.Grab(settingsRect(d))
		return true, "the window is the same", pixelsDifferent(before, now) > 0
	})
	prev := d.Grab(settingsRect(d))
	waitFor(d, "the settings of "+label+" come to rest", func() (bool, string, bool) {
		now := d.Grab(settingsRect(d))
		same := pixelsDifferent(prev, now) == 0
		prev = now
		return true, "still changing", same
	})
}

func countSettingsLabel(d *desktop, label string) int {
	q := foldText(label)
	n := 0
	for _, l := range settingsLines(d) {
		if strings.Contains(foldText(l.Text), q) {
			n++
		}
	}
	return n
}

func addLayoutRows(d *desktop) []desk.Line {
	var rows []desk.Line
	for _, l := range settingsLines(d) {
		n := foldText(l.Text)
		if strings.Contains(n, "add") && (strings.Contains(n, "layout") || strings.Contains(n, "language")) {
			rows = append(rows, l)
		}
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Ink.Min.Y < rows[j].Ink.Min.Y })
	return rows
}

func waitAddRows(d *desktop, n int) []desk.Line {
	var rows []desk.Line
	waitFor(d, fmt.Sprintf("%d add rows", n), func() (bool, string, bool) {
		rows = addLayoutRows(d)
		return true, fmt.Sprintf("%d add rows", len(rows)), len(rows) >= n
	})
	return rows
}

func clickAddRow(d *desktop, l desk.Line) {
	p := l.Ink
	x := p.Min.X + p.Dx()*4/5
	y := (p.Min.Y + p.Max.Y) / 2
	d.Click(x, y, left)
}

func addLayout(d *desktop, list int, search, label string) {
	before := countSettingsLabel(d, label)
	rows := waitAddRows(d, list+1)
	clickAddRow(d, rows[list])
	d.Type(search)
	d.Key("Return")
	waitFor(d, "the layout row "+label, func() (bool, string, bool) {
		n := countSettingsLabel(d, label)
		return true, fmt.Sprintf("%d rows with %s", n, label), n > before
	})
}

func removeLayout(d *desktop, label string) {
	before := countSettingsLabel(d, label)
	d.text(label).clickAt(0.92, 0.5)
	waitFor(d, "the layout row "+label+" is gone", func() (bool, string, bool) {
		n := countSettingsLabel(d, label)
		return true, fmt.Sprintf("%d rows with %s", n, label), n < before
	})
}

func notificationText(d *desktop) string {
	var parts []string
	for _, w := range d.Windows("aura-notify") {
		img := d.Grab(d.Rect(w))
		for _, psm := range []string{"6", "11"} {
			lines, err := ocrLines(img, psm)
			if err != nil {
				continue
			}
			for _, l := range lines {
				parts = append(parts, l.Text)
			}
		}
	}
	return strings.Join(parts, " ")
}

var rawToken = regexp.MustCompile(`(?i)(^|[^a-z])cz([^a-z]|$)`)

// pressExpectGroup presses keys and waits until the layout group is want and stays there.
func pressExpectGroup(d *desktop, want byte, keys ...string) {
	d.Helper()
	d.Key(keys...)
	expectGroup(d, want)
}

// expectGroup waits for the layout group to be want, and checks it is still want a moment later.
func expectGroup(d *desktop, want byte) {
	d.Helper()
	waitFor(d, fmt.Sprintf("the layout group %d", want), func() (bool, string, bool) {
		g, err := keyboardGroup(d)
		return true, fmt.Sprint(g), err == nil && g == want
	})
	time.Sleep(350 * time.Millisecond)
	if g, err := keyboardGroup(d); err != nil || g != want {
		d.fail(fmt.Sprintf("the layout group stays %d", want), fmt.Sprint(g))
	}
}

// expectGroupStays presses keys and checks that the layout group does not change.
func expectGroupStays(d *desktop, want byte, keys ...string) {
	d.Helper()
	d.Key(keys...)
	time.Sleep(700 * time.Millisecond)
	if g, err := keyboardGroup(d); err != nil || g != want {
		d.fail(fmt.Sprintf("the layout group stays %d", want), fmt.Sprint(g))
	}
}

// setGroup switches to a raw XKB entry through the agent tool, as setup.
func setGroup(d *desktop, entry string, want byte) {
	d.Helper()
	d.mcpBasic("keyboard_layout", map[string]any{"layout": entry})
	expectGroup(d, want)
}

func expectConfigValue(d *desktop, key, want string) {
	d.Helper()
	waitFor(d, fmt.Sprintf("%s = %s", key, want), func() (bool, string, bool) {
		got := sessionValue(d.config("session"), key)
		return true, fmt.Sprintf("%s = %s", key, got), strings.EqualFold(strings.TrimSpace(got), strings.TrimSpace(want))
	})
}

func hotkeyParts(s string) []string {
	s = strings.ToLower(strings.ReplaceAll(s, " ", ""))
	s = strings.NewReplacer("control", "ctrl", "win", "super").Replace(s)
	parts := strings.Split(s, "+")
	slices.Sort(parts)
	return parts
}

func expectConfigHotkey(d *desktop, key string, keys ...string) {
	d.Helper()
	want := hotkeyParts(strings.Join(keys, "+"))
	waitFor(d, fmt.Sprintf("%s = %s", key, strings.Join(want, "+")), func() (bool, string, bool) {
		got := sessionValue(d.config("session"), key)
		return true, fmt.Sprintf("%s = %s", key, got), slices.Equal(hotkeyParts(got), want)
	})
}

func writeSession(d *desktop, text string) {
	d.Helper()
	d.cfg("session").set(text)
	reload(d)
}

// writeSessionWithError makes the session read a file with a wrong entry, which reports an error but keeps the rest.
func writeSessionWithError(d *desktop, text string) {
	d.Helper()
	d.cfg("session").set(text)
	exec.Command("aura-session", "reload").Run()
}

func notificationCount(d *desktop) int { return len(notificationCards(d)) }

// notificationCards lists the notification windows that hold the card, not the aura around it.
func notificationCards(d *desktop) []xproto.Window {
	windows := d.Windows("aura-notify")
	rects := map[xproto.Window]image.Rectangle{}
	for _, w := range windows {
		rects[w] = d.Rect(w)
	}
	var cards []xproto.Window
	for _, w := range windows {
		r := rects[w]
		for _, v := range windows {
			if v != w && r != rects[v] && r.In(rects[v]) {
				cards = append(cards, w)
				break
			}
		}
	}
	if len(cards) == 0 {
		return windows
	}
	return cards
}

func waitNoNotification(d *desktop) {
	d.Helper()
	waitFor(d, "no notification on the screen", func() (bool, string, bool) {
		n := notificationCount(d)
		return true, fmt.Sprintf("%d notifications", n), n == 0
	})
}

// expectOneNotification does something that changes the layout and checks that exactly one notification comes.
func expectOneNotification(d *desktop, what string, do func()) {
	d.Helper()
	waitNoNotification(d)
	do()
	// The card and the aura around it come and go one after the other, so for a moment the aura can be alone and look
	// like a card. Together they show which is which.
	seen, auras := map[xproto.Window]bool{}, map[xproto.Window]bool{}
	look := func() int {
		cards := notificationCards(d)
		for _, w := range cards {
			seen[w] = true
		}
		for _, w := range d.Windows("aura-notify") {
			for _, c := range cards {
				if r, card := d.Rect(w), d.Rect(c); w != c && r != card && card.In(r) {
					auras[w] = true
				}
			}
		}
		return len(cards)
	}
	deadline := time.Now().Add(2500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if look() == 0 && len(seen) > 0 {
			time.Sleep(400 * time.Millisecond)
			look()
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	for w := range auras {
		delete(seen, w)
	}
	if len(seen) == 0 {
		d.fail("a layout notification for "+what, "no notification")
	}
	if len(seen) != 1 {
		d.fail("one layout notification for "+what, fmt.Sprintf("%d notifications", len(seen)))
	}
}

// expectNoNotification does something that should not show a layout notification and checks that none comes.
func expectNoNotification(d *desktop, what string, do func()) {
	d.Helper()
	waitNoNotification(d)
	do()
	end := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(end) {
		if n := notificationCount(d); n > 0 {
			d.fail("no layout notification for "+what, fmt.Sprintf("%d notifications", n))
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// clickSettingsRight clicks the control at the right end of the row where text is read.
func clickSettingsRight(d *desktop, text string) {
	d.Helper()
	r := d.text(text).wait()
	p := image.Pt(r.Min.X+int(float64(r.Dx())*0.86), mid(r).Y)
	d.Click(p.X, p.Y, left)
}

// clickSettingsChoice clicks the shortest menu line that contains label, so a longer option does not win.
func clickSettingsChoice(d *desktop, label string) {
	d.Helper()
	want := norm(label)
	var choice desk.Line
	waitFor(d, "the settings choice "+label, func() (bool, string, bool) {
		found := false
		for _, l := range settingsLines(d) {
			n := norm(l.Text)
			if strings.Contains(n, want) && (!found || len(n) < len(norm(choice.Text))) {
				choice, found = l, true
			}
		}
		return true, settingsSummary(settingsLines(d)), found
	})
	p := image.Pt(choice.Ink.Max.X-20, mid(choice.Rect).Y)
	d.Click(p.X, p.Y, left)
}
