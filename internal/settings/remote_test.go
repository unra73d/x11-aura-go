package settings

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

func write(t *testing.T, file, text string) {
	t.Helper()
	if err := os.MkdirAll(conf.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(conf.Path(file), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

// Every option of the window has a name of its own for programs, whatever the pages look like just now.
func TestRemoteIDs(t *testing.T) {
	for name, session := range map[string]string{"usual": "", "split": "glow_args = -split\n"} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", t.TempDir())
			write(t, "session", session)
			write(t, "theme", "aura_look = own\n")
			seen := map[string]bool{}
			for _, f := range remoteOptions() {
				if seen[f.id] {
					t.Errorf("two settings are called %s", f.id)
				}
				seen[f.id] = true
				o := f.o
				if o.basic && o.kind == hotkey {
					t.Errorf("%s: a hotkey needs full access", f.id)
				}
				if o.basic && (o.kind == chooser || o.kind == list) && o.check == nil {
					t.Errorf("%s: basic access could write anything", f.id)
				}
			}
			for _, p := range pages(&trial{}) {
				if p.name == "Screens" {
					continue
				}
				options := p.options
				if p.fresh != nil {
					options = p.fresh()
				}
				for _, o := range options {
					_, valued := typeNames[o.kind]
					if valued && o.key != "hotkeys" && o.id == "" && (o.file == "" || o.key == "") {
						t.Errorf("%s / %s has no id, so programs cannot reach it", p.name, o.label)
					}
				}
			}
		})
	}
}

func TestRemoteAccess(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	write(t, "session", "autostart = secret --token 1\nkey.super+t = hidden-command\n")
	for _, s := range Remote(false) {
		if s.Full && s.Value != nil {
			t.Errorf("basic access sees %s", s.ID)
		}
		if strings.HasPrefix(s.ID, "hotkey/") || strings.HasPrefix(s.ID, mcpFile+".") {
			t.Errorf("basic access sees %s", s.ID)
		}
	}
	for _, id := range []string{"session.autostart", "session.locker", "session.wm", "session.compositor", "dock.item",
		"glow.follow", "session.notify", "session.clip", "run.key", "keyboard.layouts", "hotkey/super+x"} {
		if err := SetRemote(id, []string{"x"}, false); err != errFull {
			t.Errorf("%s: basic access got %v", id, err)
		}
	}
	for _, bad := range [][2]string{{"dock.position", "middle"}, {"dock.autohide", "yes"}, {"dock.icon_size", "9999"},
		{"theme.accent", "red"}, {"theme.accent", "#000000\nautostart = x"}, {"session.gtk_font", "a\tb"}, {"mcp.access", "full"}} {
		if SetRemote(bad[0], []string{bad[1]}, true) == nil {
			t.Errorf("%s took %q", bad[0], bad[1])
		}
	}
	if err := SetRemote("dock.position", []string{"right"}, false); err != nil {
		t.Fatal(err)
	}
	f, err := conf.Open(conf.Path("dock"))
	if err != nil || f.Get("position", "") != "right" {
		t.Fatal("the dock was not moved", err)
	}
}

func TestRemoteHotkey(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if SetRemote("hotkey/super+=", []string{"xterm"}, true) == nil {
		t.Error("a key with = cannot be read back")
	}
	if SetRemote("hotkey/alt+tab", []string{"xterm"}, true) == nil {
		t.Error("the keys of the switcher were taken")
	}
	for _, cmd := range []string{"xterm", ""} {
		if err := SetRemote("hotkey/super+y", []string{cmd}, true); err != nil {
			t.Fatal(err)
		}
		has := slices.ContainsFunc(Remote(true), func(s Setting) bool { return s.ID == "hotkey/super+y" })
		if has != (cmd != "") {
			t.Errorf("after %q the hotkey is there: %v", cmd, has)
		}
	}
}
