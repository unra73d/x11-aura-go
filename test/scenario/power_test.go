package scenario

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	backlightFile = "backlight/intel_backlight/brightness"
	profileFile   = "firmware/acpi/platform_profile"
)

// source makes the fake battery show the given power source, as the kernel would.
func (d *desktop) source(name string) {
	d.Helper()
	switch name {
	case "battery":
		d.file("battery/BAT0/status").set("Discharging")
		d.file("battery/AC/online").set("0")
	case "mains":
		d.file("battery/BAT0/status").set("Charging")
		d.file("battery/AC/online").set("1")
	default:
		d.Fatalf("unknown power source %q", name)
	}
}

// kept waits until the session file keeps a value for a key.
func kept(d *desktop, key, value string) {
	d.Helper()
	d.until("the session keeps "+key+" = "+value, func() bool { return hasConfig(d.config("session"), key, value) })
}

// keptNow checks at once that the session file keeps a value for a key.
func keptNow(d *desktop, key, value string) {
	d.Helper()
	if !hasConfig(d.config("session"), key, value) {
		d.fail(key+" = "+value+" in the session file", d.config("session"))
	}
}

// spec: power/values power/file
func TestPowerValues(t *testing.T) {
	values := `dock = true
volume_battery = 30
brightness_battery = 40
profile_battery = low-power
lock_after_battery = 5
screen_off_battery = 4
volume_plugged = 70
brightness_plugged = 80
profile_plugged = performance
lock_after_plugged = 15
screen_off_plugged = 10
`
	d := start(t, dock("volume"), fake("wpctl"), battery(), backlight(), firmware(), config("session", values))
	volume := d.file("wpctl/volume")
	brightness := d.file(backlightFile)
	profile := d.file(profileFile)
	muted := d.file("wpctl/muted")

	d.step("When Aura runs, it keeps a volume, brightness, profile, lock timer and screen-off timer for battery and for mains.")
	volume.is("0.30")
	brightness.is("40")
	profile.is("low-power")
	d.waitTimeouts(5, 4)
	for _, line := range [][2]string{
		{"volume_plugged", "70"}, {"brightness_plugged", "80"}, {"profile_plugged", "performance"},
		{"lock_after_plugged", "15"}, {"screen_off_plugged", "10"},
	} {
		keptNow(d, line[0], line[1])
	}

	d.step("When the user changes the volume in the widget, with the keys or through an agent, Aura keeps it for the current source.")
	d.widget().scroll(up, 1)
	volume.is("0.35")
	kept(d, "volume_battery", "35")

	d.mediaKey("XF86AudioLowerVolume")
	volume.is("0.30")
	kept(d, "volume_battery", "30")

	d.mcp("volume", map[string]any{"percent": 55})
	volume.is("0.55")
	kept(d, "volume_battery", "55")

	// Mute alone saves no volume. Make the sound differ from the kept value so a wrong save would show.
	volume.set("0.45")
	d.mcp("volume", map[string]any{"mute": true})
	muted.is("yes")
	volume.is("0.45")
	keptNow(d, "volume_battery", "55")
	d.mcp("volume", map[string]any{"mute": false})
	muted.is("no")
	volume.is("0.45")
	keptNow(d, "volume_battery", "55")
	volume.set("0.55")

	// Volume-up while muted unmutes first and then raises by 5.
	d.mcp("volume", map[string]any{"mute": true})
	muted.is("yes")
	d.mediaKey("XF86AudioRaiseVolume")
	muted.is("no")
	volume.is("0.60")
	kept(d, "volume_battery", "60")
	keptNow(d, "volume_plugged", "70")

	d.step("When the user changes the brightness with the keys or through an agent, Aura keeps it for the current source.")
	d.mcp("brightness", map[string]any{"percent": 60})
	brightness.is("60")
	kept(d, "brightness_battery", "60")

	before := 60
	d.mediaKey("XF86MonBrightnessDown")
	var down int
	d.until("brightness goes down with the key", func() bool {
		n, err := strconv.Atoi(strings.TrimSpace(brightness.text()))
		if err != nil || n >= before {
			return false
		}
		down = n
		return true
	})
	kept(d, "brightness_battery", strconv.Itoa(down))
	d.mediaKey("XF86MonBrightnessUp")
	var up int
	d.until("brightness goes up with the key", func() bool {
		n, err := strconv.Atoi(strings.TrimSpace(brightness.text()))
		if err != nil || n <= down {
			return false
		}
		up = n
		return true
	})
	kept(d, "brightness_battery", strconv.Itoa(up))

	d.mcp("brightness", map[string]any{"percent": 65})
	brightness.is("65")
	kept(d, "brightness_battery", "65")
	keptNow(d, "brightness_plugged", "80")

	d.step("When the user changes the profile or a timer for a source, Aura keeps it there and applies it at once only if that source is current.")
	d.setting("session.profile_battery", "performance")
	profile.is("performance")
	keptNow(d, "profile_battery", "performance")
	d.setting("session.lock_after_battery", "7")
	d.waitTimeouts(7, 4)
	keptNow(d, "lock_after_battery", "7")
	d.setting("session.screen_off_battery", "6")
	d.waitTimeouts(7, 6)
	keptNow(d, "screen_off_battery", "6")

	d.setting("session.profile_plugged", "low-power")
	keptNow(d, "profile_plugged", "low-power")
	profile.is("performance")
	d.setting("session.lock_after_plugged", "9")
	keptNow(d, "lock_after_plugged", "9")
	d.waitTimeouts(7, 6)
	d.setting("session.screen_off_plugged", "8")
	keptNow(d, "screen_off_plugged", "8")
	d.waitTimeouts(7, 6)

	d.step("When the source changes, Aura applies the values kept for the new source; on start it applies those kept for the source it finds.")
	d.patience(10 * time.Second)
	d.source("mains")
	volume.is("0.70")
	brightness.is("80")
	profile.is("low-power")
	d.waitTimeouts(9, 8)
	for _, line := range [][2]string{
		{"volume_battery", "60"}, {"brightness_battery", "65"}, {"profile_battery", "performance"},
		{"lock_after_battery", "7"}, {"screen_off_battery", "6"},
	} {
		keptNow(d, line[0], line[1])
	}

	d.source("battery")
	volume.is("0.60")
	brightness.is("65")
	profile.is("performance")
	d.waitTimeouts(7, 6)
	for _, line := range [][2]string{
		{"volume_plugged", "70"}, {"brightness_plugged", "80"}, {"profile_plugged", "low-power"},
		{"lock_after_plugged", "9"}, {"screen_off_plugged", "8"},
	} {
		keptNow(d, line[0], line[1])
	}

	// Starting on either source applies the values kept for the source it finds.
	d.stop()
	d.source("mains")
	d.start()
	volume.is("0.70")
	brightness.is("80")
	profile.is("low-power")
	d.waitTimeouts(9, 8)
	d.stop()
	d.source("battery")
	d.start()
	volume.is("0.60")
	brightness.is("65")
	profile.is("performance")
	d.waitTimeouts(7, 6)
	d.patience(0)

	d.step("When a source has no kept volume or brightness, Aura leaves them as they are; without a kept profile it uses balanced.")
	d.cfg("session").set("dock = true\nprofile_battery = performance\n")
	reload(d)
	profile.is("performance")
	d.source("mains")
	profile.is("balanced")
	volume.is("0.60")
	brightness.is("65")

	// Start with no kept volume, brightness or profile: they stay as they are and the profile becomes balanced.
	d.stop()
	d.cfg("session").set("dock = true")
	d.source("battery")
	volume.set("0.25")
	brightness.set("25")
	profile.set("performance")
	d.start()
	volume.is("0.25")
	brightness.is("25")
	profile.is("balanced")

	d.step("When a source lacks its own timer, it uses the old lock or screen-off setting even if the other source has one, else 15 to lock and 10 to turn the screen off.")
	d.cfg("session").set("dock = true\nlock_after_battery = 3\nscreen_off_battery = 2\nlock_after = 20\nscreen_off = 25")
	reload(d)
	d.waitTimeouts(3, 2)
	d.source("mains")
	d.waitTimeouts(20, 25)
	keptNow(d, "lock_after_battery", "3")
	keptNow(d, "screen_off_battery", "2")

	// With neither old nor new timer keys, both sources get 15 to lock and 10 to turn the screen off.
	d.stop()
	d.cfg("session").set("dock = true\nprofile_battery = performance")
	d.source("battery")
	d.start()
	profile.is("performance")
	d.waitTimeouts(15, 10)
	d.source("mains")
	profile.is("balanced")
	d.waitTimeouts(15, 10)

	d.step("When a timer is 0, it means never and turns that timer off.")
	d.setting("session.lock_after_plugged", "0")
	keptNow(d, "lock_after_plugged", "0")
	d.waitTimeouts(0, 10)
	d.setting("session.screen_off_plugged", "0")
	keptNow(d, "screen_off_plugged", "0")
	d.waitTimeouts(0, 0)
}

// spec: power/values
func TestPowerBrightness(t *testing.T) {
	d := start(t, fake("wpctl"), battery(), backlight(), firmware(), config("session", `brightness_battery = 40
profile_battery = low-power
profile_plugged = performance
`))
	brightness := d.file(backlightFile)
	maxBrightness := d.file("backlight/intel_backlight/max_brightness")
	profile := d.file(profileFile)
	maxBrightness.set("1234")
	percent := func() (int, error) {
		raw, err := strconv.Atoi(strings.TrimSpace(brightness.text()))
		if err != nil {
			return 0, err
		}
		max, err := strconv.Atoi(strings.TrimSpace(maxBrightness.text()))
		if err != nil || max <= 0 {
			return 0, fmt.Errorf("max_brightness %q", maxBrightness.text())
		}
		return (raw*100 + max/2) / max, nil
	}

	d.mcp("brightness", map[string]any{"percent": 65})
	d.until("the backlight reads back as 65 percent", func() bool {
		got, err := percent()
		return err == nil && got == 65
	})
	kept(d, "brightness_battery", "65")

	d.patience(10 * time.Second)
	d.source("mains")
	profile.is("performance")
	keptNow(d, "brightness_battery", "65")
	d.source("battery")
	profile.is("low-power")
	d.until("the applied backlight reads back as 65 percent", func() bool {
		got, err := percent()
		return err == nil && got == 65
	})
	keptNow(d, "brightness_battery", "65")
	d.patience(0)
}

// mcpCall calls one tool of aura-mcp and reports whether it was refused, with its text or error.
func mcpCall(d *desktop, tool string, args map[string]any) (string, bool) {
	d.Helper()
	c := exec.Command("aura-mcp")
	in, err := c.StdinPipe()
	d.must(err)
	out, err := c.StdoutPipe()
	d.must(err)
	d.must(c.Start())
	defer func() { in.Close(); c.Wait() }()
	send := json.NewEncoder(in)
	send.Encode(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{
		"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "scenario", "version": "1"}}})
	send.Encode(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
	for r := json.NewDecoder(out); ; {
		var a struct {
			ID     int
			Error  *struct{ Message string }
			Result struct {
				IsError bool
				Content []struct{ Text string }
			}
		}
		if err := r.Decode(&a); err != nil {
			d.Fatalf("aura-mcp %s: %v", tool, err)
		}
		if a.ID != 2 {
			continue
		}
		if a.Error != nil {
			return a.Error.Message, true
		}
		text := ""
		if len(a.Result.Content) > 0 {
			text = a.Result.Content[0].Text
		}
		if a.Result.IsError || len(a.Result.Content) == 0 {
			return text, true
		}
		return text, false
	}
}

// reloadText makes the running session read the config again, and returns what it said.
func reloadText(d *desktop) (string, error) {
	d.Helper()
	out, err := exec.Command("aura-session", "reload").CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// reported tells whether the reload output names a bad line, by its key or its value.
func reported(out, key, value string) bool {
	return strings.Contains(out, key) || strings.Contains(out, value)
}

// settingText is the value of a settings option as text.
func settingText(s setting) string { return fmt.Sprint(s.Value) }

// settingOf finds one option of the settings list.
func settingOf(d *desktop, list []setting, id string) setting {
	d.Helper()
	for _, s := range list {
		if s.ID == id {
			return s
		}
	}
	d.fail("setting "+id+" in the list", fmt.Sprint(list))
	return setting{}
}

// spec: power/profile power/settings
func TestPowerProfile(t *testing.T) {
	values := `profile_battery = balanced
profile_plugged = low-power
lock_after_battery = 5
lock_after_plugged = 15
screen_off_battery = 4
screen_off_plugged = 10
`
	d := start(t, battery(), firmware(), config("session", values))
	profile := d.file(profileFile)

	d.step("When the settings show power and lock, they show a lock timer, a screen-off timer and a profile for each source.")
	list := d.settings("")
	for id, want := range map[string]string{
		"session.lock_after_battery": "5",
		"session.lock_after_plugged": "15",
		"session.screen_off_battery": "4",
		"session.screen_off_plugged": "10",
		"session.profile_battery":    "balanced",
		"session.profile_plugged":    "low-power",
	} {
		if got := settingText(settingOf(d, list, id)); got != want {
			d.fail(id+" = "+want, got)
		}
	}

	d.step("When the user chooses Low power, Balanced or Performance for the current source in the settings, the computer uses it at once.")
	d.must(d.With("aura-settings", []string{"-page", "Power and lock"}, func() error {
		d.text("Performance profile (battery)").isThere()
		for range 6 {
			d.Key("Down")
		}
		d.Key("Left")
		profile.is("low-power")
		kept(d, "profile_battery", "low-power")
		d.Key("Right")
		profile.is("balanced")
		kept(d, "profile_battery", "balanced")
		d.Key("Right")
		profile.is("performance")
		kept(d, "profile_battery", "performance")
		return nil
	}))

	d.step("When an agent sets the profile for the current source through the settings, the computer uses it at once.")
	for _, choice := range []string{"low-power", "balanced", "performance"} {
		d.setting("session.profile_battery", choice)
		profile.is(choice)
		keptNow(d, "profile_battery", choice)
	}

	d.step("When an agent with basic access changes the profile, the settings accept it; changing a timer needs full access.")
	d.mcpBasic("settings_set", map[string]any{"id": "session.profile_battery", "values": []string{"low-power"}})
	profile.is("low-power")
	kept(d, "profile_battery", "low-power")
	d.cfg("mcp").set("access = basic")
	text, refused := mcpCall(d, "settings_set", map[string]any{"id": "session.lock_after_battery", "values": []string{"21"}})
	if !refused {
		d.fail("a timer change to need full access", "accepted: "+text)
	}
	if lower := strings.ToLower(text); !strings.Contains(lower, "full") && !strings.Contains(lower, "access") {
		d.fail("the refusal to name full access", text)
	}
	keptNow(d, "lock_after_battery", "5")
	d.waitTimeouts(5, 4)
	d.setting("session.lock_after_battery", "20")
	d.waitTimeouts(20, 4)
	keptNow(d, "lock_after_battery", "20")
	d.setting("session.screen_off_battery", "8")
	d.waitTimeouts(20, 8)
	keptNow(d, "screen_off_battery", "8")

	d.step("When a program lists the settings, the old ids session.lock_after and session.screen_off are gone.")
	for _, s := range d.settings("") {
		if s.ID == "session.lock_after" || s.ID == "session.screen_off" {
			d.fail("no old timer ids in the settings list", s.ID)
		}
	}

	d.step("When the user chooses a profile for a source that is not current, the computer keeps its profile and the value waits.")
	d.setting("session.profile_plugged", "performance")
	profile.is("low-power")
	keptNow(d, "profile_plugged", "performance")
	keptNow(d, "profile_battery", "low-power")
	d.patience(10 * time.Second)
	d.source("mains")
	profile.is("performance")
	d.waitTimeouts(15, 10)
	keptNow(d, "profile_battery", "low-power")
	d.patience(0)

	d.step("When the user chooses a profile for one source, the other source keeps its own.")
	d.setting("session.profile_plugged", "balanced")
	profile.is("balanced")
	keptNow(d, "profile_battery", "low-power")
	d.patience(10 * time.Second)
	d.source("battery")
	profile.is("low-power")
	d.waitTimeouts(20, 8)
	d.patience(0)

	d.step("When the settings show the profile of a source, they show the value that applies to that source.")
	list = d.settings("")
	if got := settingText(settingOf(d, list, "session.profile_battery")); got != "low-power" {
		d.fail("battery profile low-power", got)
	}
	if got := settingText(settingOf(d, list, "session.profile_plugged")); got != "balanced" {
		d.fail("mains profile balanced", got)
	}
	d.patience(10 * time.Second)
	d.source("mains")
	profile.is("balanced")
	list = d.settings("")
	if got := settingText(settingOf(d, list, "session.profile_battery")); got != "low-power" {
		d.fail("battery profile low-power", got)
	}
	if got := settingText(settingOf(d, list, "session.profile_plugged")); got != "balanced" {
		d.fail("mains profile balanced", got)
	}
	d.patience(0)

	d.step("When the computer cannot set the profile, the settings keep the choice and the rest still works.")
	d.file(profileFile).remove()
	d.setting("session.profile_plugged", "performance")
	kept(d, "profile_plugged", "performance")
	if _, err := os.Stat(d.file(profileFile).path); !os.IsNotExist(err) {
		d.fail("the platform profile file still gone", fmt.Sprint(err))
	}
	d.setting("session.screen_off_plugged", "6")
	d.waitTimeouts(15, 6)
	keptNow(d, "screen_off_plugged", "6")
	keptNow(d, "profile_plugged", "performance")
}

// spec: power/file power/values
func TestPowerFile(t *testing.T) {
	d := start(t, fake("wpctl"), battery(), firmware(), config("session", "# hand-written settings\n"))
	volume := d.file("wpctl/volume")
	profile := d.file(profileFile)

	d.step("When the user sets a value for a source in the file and reloads, Aura applies it if that source is current.")
	d.cfg("session").set(`# hand-written settings
volume_battery = 40
profile_battery = low-power
lock_after_battery = 6
screen_off_battery = 5
volume_plugged = 70
profile_plugged = performance
lock_after_plugged = 12
screen_off_plugged = 9
`)
	reload(d)
	volume.is("0.40")
	profile.is("low-power")
	d.waitTimeouts(6, 5)
	keptNow(d, "volume_plugged", "70")
	keptNow(d, "profile_plugged", "performance")

	d.step("When a source lacks its own timer, it uses the old lock or screen-off setting even if the other source has one, else 15 to lock and 10 to turn the screen off.")
	d.cfg("session").set(`# hand-written settings
volume_battery = 40
profile_battery = low-power
volume_plugged = 70
profile_plugged = performance
lock_after = 20
screen_off = 25
`)
	reload(d)
	d.waitTimeouts(20, 25)
	d.patience(10 * time.Second)
	d.source("mains")
	d.waitTimeouts(20, 25)
	d.cfg("session").set(`# hand-written settings
volume_battery = 40
profile_battery = low-power
volume_plugged = 70
profile_plugged = performance
lock_after_battery = 3
screen_off_battery = 2
lock_after = 20
screen_off = 25
`)
	reload(d)
	d.waitTimeouts(20, 25)
	d.source("battery")
	d.waitTimeouts(3, 2)
	d.source("mains")
	d.waitTimeouts(20, 25)
	d.source("battery")
	d.waitTimeouts(3, 2)
	d.patience(0)

	d.step("When a line has a value that is not allowed, Aura uses the other lines and treats that line as absent.")
	d.cfg("session").set(`# hand-written settings
volume_battery = 45
profile_battery = fast
lock_after_battery = 3
screen_off_battery = 7
lock_after = 20
screen_off = 25
`)
	out, err := reloadText(d)
	if err == nil {
		d.fail("a reload with a bad line to fail", "it succeeded")
	}
	if !reported(out, "profile_battery", "fast") {
		d.fail("the reload to report the profile_battery line", out)
	}
	volume.is("0.45")
	profile.is("balanced")
	d.waitTimeouts(3, 7)

	d.cfg("session").set(`# hand-written settings
volume_battery = 55
profile_battery = performance
lock_after_battery = 4
screen_off_battery = 7
lock_after = 20
screen_off = 25
`)
	reload(d)
	volume.is("0.55")
	profile.is("performance")
	d.waitTimeouts(4, 7)

	d.cfg("session").set(`# hand-written settings
volume_battery = 101
profile_battery = fast
lock_after_battery = 999
screen_off_battery = 6
lock_after = 20
screen_off = 25
`)
	out, err = reloadText(d)
	if err == nil {
		d.fail("a reload with bad lines to fail", "it succeeded")
	}
	for _, bad := range [][2]string{
		{"volume_battery", "101"},
		{"profile_battery", "fast"},
		{"lock_after_battery", "999"},
	} {
		if !reported(out, bad[0], bad[1]) {
			d.fail("the reload to report the "+bad[0]+" line", out)
		}
	}
	volume.is("0.55")
	profile.is("balanced")
	d.waitTimeouts(20, 6)
	list := d.settings("")
	if got := settingText(settingOf(d, list, "session.profile_battery")); got != "balanced" {
		d.fail("the settings to show balanced", got)
	}
	if got := settingText(settingOf(d, list, "session.lock_after_battery")); got != "20" {
		d.fail("the settings to show lock timer 20", got)
	}
	if got := settingText(settingOf(d, list, "session.screen_off_battery")); got != "6" {
		d.fail("the settings to show screen-off timer 6", got)
	}

	d.step("When Aura saves a kept value, comments and other lines stay.")
	d.mcp("volume", map[string]any{"percent": 60})
	volume.is("0.60")
	kept(d, "volume_battery", "60")
	for _, line := range []string{
		"# hand-written settings",
		"profile_battery = fast",
		"lock_after = 20",
		"screen_off_battery = 6",
	} {
		d.cfg("session").has(line)
	}

	d.step("When the file has no profile for a source, the settings show balanced for it.")
	d.cfg("session").set(`# hand-written settings
volume_battery = 60
profile_plugged = performance
lock_after = 20
screen_off = 25
`)
	reload(d)
	profile.is("balanced")
	list = d.settings("")
	if got := settingText(settingOf(d, list, "session.profile_battery")); got != "balanced" {
		d.fail("the settings to show balanced for the battery", got)
	}
	if got := settingText(settingOf(d, list, "session.profile_plugged")); got != "performance" {
		d.fail("the settings to show performance for the mains", got)
	}

	d.step("When a timer is 0, it means never and turns that timer off.")
	d.cfg("session").set(`# hand-written settings
volume_battery = 60
profile_plugged = performance
lock_after_battery = 0
screen_off_battery = 0
lock_after = 20
screen_off = 25
`)
	reload(d)
	d.waitTimeouts(0, 0)
}

// onlyInScenarios skips a scenario that needs the container of test/run.sh without starting a desktop.
func onlyInScenarios(t *testing.T) {
	t.Helper()
	if os.Getenv("AURA_SCENARIOS") == "" {
		t.Skip("run it with test/run.sh")
	}
}

// lastRecorded is the last line that the fake pkexec wrote.
func lastRecorded(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// spec: power/profile
func TestPowerProfileHelper(t *testing.T) {
	onlyInScenarios(t)
	_, helperErr := os.Stat("/usr/bin/aura-power")
	_, policyErr := os.Stat("/usr/share/polkit-1/actions/org.aura.power.policy")
	haveHelper, havePolicy := helperErr == nil, policyErr == nil

	d := start(t, battery(), firmware(), fake("pkexec"))
	profile := d.file(profileFile)
	args := d.file("pkexec/args")
	mode := d.file("pkexec/mode")

	if !haveHelper || !havePolicy {
		profile.set("performance")
		d.setting("session.profile_battery", "low-power")
		profile.is("low-power")
		if got := strings.TrimSpace(args.text()); got != "" {
			t.Errorf("pkexec was called without the installed helper and policy: %q", got)
		}
		return
	}

	for _, p := range []string{"low-power", "balanced", "performance"} {
		d.setting("session.profile_battery", p)
		profile.is(p)
		d.until("pkexec is called with /usr/bin/aura-power "+p, func() bool {
			return lastRecorded(args.text()) == "/usr/bin/aura-power "+p
		})
	}

	// When pkexec fails, Aura writes the profile file directly.
	mode.set("fail")
	d.setting("session.profile_battery", "low-power")
	profile.is("low-power")
}

// spec: power/profile
func TestPowerProfileHelperNoPkexec(t *testing.T) {
	onlyInScenarios(t)
	for _, path := range []string{"/usr/bin/aura-power", "/usr/share/polkit-1/actions/org.aura.power.policy"} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("this scenario needs %s: %v", path, err)
		}
	}
	if p, err := exec.LookPath("pkexec"); err == nil {
		t.Fatalf("this scenario needs no pkexec on PATH, but found %s", p)
	}
	d := start(t, battery(), firmware())
	profile := d.file(profileFile)
	profile.set("performance")
	d.setting("session.profile_battery", "low-power")
	profile.is("low-power")
}

// spec: power/profile
func TestPowerPolicy(t *testing.T) {
	onlyInScenarios(t)
	data, err := os.ReadFile("/usr/share/polkit-1/actions/org.aura.power.policy")
	if err != nil {
		t.Fatal(err)
	}
	var p struct {
		Actions []struct {
			ID       string `xml:"id,attr"`
			Defaults struct {
				AllowActive string `xml:"allow_active"`
			} `xml:"defaults"`
			Annotates []struct {
				Key   string `xml:"key,attr"`
				Value string `xml:",chardata"`
			} `xml:"annotate"`
		} `xml:"action"`
	}
	if err := xml.Unmarshal(data, &p); err != nil {
		t.Fatal(err)
	}
	for _, a := range p.Actions {
		if a.ID != "org.aura.power.set-profile" {
			continue
		}
		if got := strings.TrimSpace(a.Defaults.AllowActive); got != "yes" {
			t.Errorf("allow_active = %q, wanted yes", got)
		}
		for _, n := range a.Annotates {
			if n.Key == "org.freedesktop.policykit.exec.path" {
				if got := strings.TrimSpace(n.Value); got != "/usr/bin/aura-power" {
					t.Errorf("org.freedesktop.policykit.exec.path = %q, wanted /usr/bin/aura-power", got)
				}
				return
			}
		}
		t.Error("the action has no org.freedesktop.policykit.exec.path annotation")
		return
	}
	t.Fatal("the policy has no action org.aura.power.set-profile")
}
