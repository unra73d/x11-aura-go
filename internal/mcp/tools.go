package mcp

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/notice"
	"github.com/unra73d/x11-aura-go/internal/power"
	"github.com/unra73d/x11-aura-go/internal/session"
	"github.com/unra73d/x11-aura-go/internal/settings"
	"github.com/unra73d/x11-aura-go/internal/sound"
	aurastatus "github.com/unra73d/x11-aura-go/internal/status"
)

var emotions = []string{"neutral", "excited", "angry", "happy", "annoyed", "sad", "surprised", "thoughtful", "curious",
	"whispers", "shouting", "sarcastic", "laughing"}

var players = map[string]string{"play_pause": "PlayPause", "next": "Next", "previous": "Previous", "stop": "Stop"}

// command runs a part of Aura and gives what it has said if it fails.
func command(ctx context.Context, input string, name string, a ...string) error {
	// The part of the desktop may run from a folder that is not in PATH.
	if exe, err := os.Executable(); err == nil {
		if p := filepath.Join(filepath.Dir(exe), name); conf.Exists(p) {
			name = p
		}
	}
	c := exec.CommandContext(ctx, name, a...)
	c.Stdin = strings.NewReader(input)
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // stop also what it has started
	c.Cancel = func() error { return syscall.Kill(-c.Process.Pid, syscall.SIGTERM) }
	c.WaitDelay = time.Second
	out, err := c.CombinedOutput()
	if errors.Is(err, exec.ErrWaitDelay) {
		return nil // it has ended well, and left something running, such as a screen locker
	}
	if err != nil && len(out) > 0 {
		return errors.New(strings.TrimSpace(string(out)))
	}
	return err
}

func tools(s *server) []tool {
	speaking := make(chan struct{}, 1) // one voice at a time
	list := []tool{
		{name: "status", basic: true, reads: true, help: "The state of the computer: battery, Wi-Fi, volume, brightness, disks, keyboard layout, monitors, whether the screen is locked",
			run: status},
		{name: "apps_list", basic: true, reads: true, help: "The installed programs",
			args: []arg{{name: "search", kind: "string", help: "a part of the name"}},
			run: func(_ context.Context, a args) (any, error) {
				found := []map[string]string{}
				q := strings.ToLower(a.text("search"))
				for _, p := range apps.All() {
					if strings.Contains(strings.ToLower(p.Name+" "+p.Local+" "+p.ID), q) {
						found = append(found, map[string]string{"id": p.ID, "name": p.Local})
					}
				}
				return found, nil
			}},
		{name: "app_launch", basic: true, help: "Start an installed program",
			args: []arg{{name: "id", kind: "string", help: "as apps_list gives it", required: true}},
			run: func(_ context.Context, a args) (any, error) {
				// Only one of the list: a path to a file of the agent's own would run any command.
				for _, p := range apps.All() {
					if p.ID == a.text("id") {
						return nil, p.Launch()
					}
				}
				return nil, errors.New("there is no such program; see apps_list")
			}},
		{name: "volume", basic: true, group: groupSession, help: "Read or set the volume of the speakers",
			args: []arg{{name: "percent", kind: "integer", low: 1, high: 100}, {name: "mute", kind: "boolean"}},
			run: func(ctx context.Context, a args) (any, error) {
				if a.has("percent") {
					if err := command(ctx, "", "aura-session", "volume", "set", strconv.Itoa(a.num("percent"))); err != nil {
						return nil, err
					}
				}
				if a.has("mute") {
					mode := "off"
					if a.yes("mute") {
						mode = "on"
					}
					if err := command(ctx, "", "aura-session", "volume", "mute", mode); err != nil {
						return nil, err
					}
				}
				return sound.Speaker.Volume()
			}},
		{name: "microphone", help: "Turn the microphone off or on", args: []arg{{name: "mute", kind: "boolean", required: true}},
			run: func(_ context.Context, a args) (any, error) { return nil, sound.Microphone.Mute(a.yes("mute")) }},
		{name: "brightness", basic: true, group: groupSession, help: "Set the brightness of the screen",
			args: []arg{{name: "percent", kind: "integer", low: 1, high: 100, required: true}},
			run: func(ctx context.Context, a args) (any, error) {
				return nil, command(ctx, "", "aura-session", "brightness", "set", strconv.Itoa(a.num("percent")))
			}},
		{name: "player", basic: true, help: "Control the music player",
			args: []arg{{name: "action", kind: "string", enum: []string{"play_pause", "next", "previous", "stop"}, required: true}},
			run:  func(_ context.Context, a args) (any, error) { return nil, session.Player(players[a.text("action")]) }},
		{name: "lock", basic: true, group: groupSession, help: "Lock the screen",
			run: func(ctx context.Context, _ args) (any, error) { return nil, command(ctx, "", "aura-session", "lock") }},
		{name: "reload", basic: true, group: groupSession, help: "Make Aura read its config files again",
			run: func(ctx context.Context, _ args) (any, error) { return nil, command(ctx, "", "aura-session", "reload") }},
		{name: "restart", group: groupSession, help: "Restart the desktop of Aura. Windows and programs stay, the clipboard history is lost",
			run: func(context.Context, args) (any, error) {
				for _, p := range desktops() {
					if slices.Contains(p.env, "DISPLAY="+env("DISPLAY")) {
						// A moment later, as the answer may come from the process that ends. Aura-session starts it again.
						time.AfterFunc(300*time.Millisecond, func() { syscall.Kill(p.pid, syscall.SIGTERM) })
						return nil, nil
					}
				}
				return nil, errors.New("Aura does not run here")
			}},
		{name: "power", group: groupSession, help: "Leave or stop the computer. Programs with unsaved files can ask the user first",
			args: []arg{{name: "way", kind: "string", enum: []string{"logout", "reboot", "poweroff", "suspend"}, required: true}},
			run: func(ctx context.Context, a args) (any, error) {
				return nil, command(ctx, "", "aura-session", a.text("way"))
			}},
		{name: "settings_list", basic: true, reads: true, help: "The settings of Aura and their values",
			args: []arg{{name: "search", kind: "string", help: "a part of the id or of the name, such as dock or theme"}},
			run: func(_ context.Context, a args) (any, error) {
				q := strings.ToLower(a.text("search"))
				found := []settings.Setting{}
				for _, v := range settings.Remote(s.access()) {
					if strings.Contains(strings.ToLower(v.ID+" "+v.Label), q) {
						if q == "" && len(v.Choices) > 12 {
							v.Choices = nil // ask for it by name
						}
						found = append(found, v)
					}
				}
				return found, nil
			}},
		{name: "settings_set", basic: true, group: groupSettings, help: "Change a setting of Aura. Some need full access",
			args: []arg{{name: "id", kind: "string", help: "as settings_list gives it, or hotkey/super+t with full access", required: true},
				{name: "value", kind: "string"}, {name: "values", kind: "strings", help: "all lines of a list"}},
			run: func(_ context.Context, a args) (any, error) {
				values := a.texts("values")
				if a.has("value") == a.has("values") {
					return nil, errors.New("give value, or values for a list")
				}
				if a.has("value") {
					values = []string{a.text("value")}
				}
				return nil, settings.SetRemote(a.text("id"), values, s.access())
			}},
		{name: "notify", basic: true, help: "Show a notification to the user",
			args: []arg{{name: "title", kind: "string", required: true}, {name: "text", kind: "string"}},
			run: func(_ context.Context, a args) (any, error) {
				_, err := notice.Show(notice.Note{App: s.who(), Title: a.text("title"), Body: a.text("text"), Timeout: notice.Default})
				return nil, err
			}},
		{name: "ask", basic: true, help: "Ask the user a question with up to four buttons and wait for the answer",
			args: []arg{{name: "question", kind: "string", required: true}, {name: "details", kind: "string"},
				{name: "answers", kind: "strings", help: "the labels of the buttons; Yes and No if left out"},
				{name: "seconds", kind: "integer", low: 5, high: 3600, help: "how long to wait, 120 if left out"}},
			run: s.ask},
		{name: "say", basic: true, help: "Say a text aloud. Ukrainian, Czech and English",
			args: []arg{{name: "text", kind: "string", required: true}, {name: "emotion", kind: "string", enum: emotions}},
			run: func(ctx context.Context, a args) (any, error) {
				if len(a.text("text")) > 4000 {
					return nil, errors.New("the text is too long")
				}
				var more []string
				if a.has("emotion") {
					more = []string{"-e", a.text("emotion")}
				}
				select {
				case speaking <- struct{}{}:
					defer func() { <-speaking }()
				case <-ctx.Done():
					return nil, ctx.Err()
				}
				// On the input: as an argument, a text such as -o FILE would be an option and write the file.
				return nil, command(ctx, a.text("text"), "aura-frieren", more...)
			}},
	}
	return append(list, screenTools()...)
}

func (s *server) setClient(name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.client = name
}

// who names the agent in what the user sees, so that it cannot pass for a part of Aura.
func (s *server) who() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client == "" {
		return "AI agent"
	}
	return "AI agent: " + s.client
}

func (s *server) ask(ctx context.Context, a args) (any, error) {
	answers := a.texts("answers")
	if len(answers) == 0 {
		answers = []string{"Yes", "No"}
	}
	if len(answers) > 4 {
		return nil, errors.New("there is room for four answers")
	}
	wait := 120 * time.Second
	if a.has("seconds") {
		wait = time.Duration(a.num("seconds")) * time.Second
	}
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, err
	}
	defer bus.Close()
	var buttons []string
	for i, label := range answers {
		buttons = append(buttons, fmt.Sprint(i), label)
	}
	signals := notice.Watch(bus)
	// Critical, so that it stays on the screen, also when the user does not want to be disturbed.
	id, err := notice.Send(bus, notice.Note{App: s.who(), Title: a.text("question"), Body: a.text("details"), Actions: buttons,
		Icon: "dialog-question", Hints: map[string]dbus.Variant{"urgency": dbus.MakeVariant(byte(2))}})
	if err != nil {
		return nil, err
	}
	got := make(chan string, 1)
	go func() { got <- notice.Answer(signals, id) }()
	select {
	case key := <-got:
		for i, label := range answers {
			if key == fmt.Sprint(i) {
				return map[string]string{"answer": label}, nil
			}
		}
		return map[string]string{"answer": "", "note": "the user has closed the question"}, nil
	case <-time.After(wait):
		notice.Close(bus, id)
		return map[string]string{"answer": "", "note": "no answer in time"}, nil
	case <-ctx.Done():
		notice.Close(bus, id)
		return nil, ctx.Err()
	}
}

func status(context.Context, args) (any, error) {
	out := map[string]any{"locked": session.Locked()}
	if v, err := sound.Speaker.Volume(); err == nil {
		out["volume"] = v
	}
	if v, err := power.Brightness(); err == nil {
		out["brightness"] = v
	}
	if w := aurastatus.WifiName(); w != "" {
		out["wifi"] = w
	}
	if b := battery(); b != nil {
		out["battery"] = b
	}
	out["disks"] = disks()
	screenStatus(out)
	return out, nil
}
