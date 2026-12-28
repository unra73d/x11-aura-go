package settings

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// The page about AI agents. None of it is for the agents themselves: they never see the file "mcp".

const usualPort = "8765"

func mcpOptions() []option {
	port := option{file: "mcp", key: "port", value: "0"}
	list := []option{
		{kind: heading, label: "What agents may do", help: "Through aura mcp, the Model Context Protocol"},
		{kind: pick, file: "mcp", key: "access", label: "Access", value: "basic", choices: []string{"basic|Basic", "full|Full"},
			help: "Full: screenshots, mouse, keyboard, power and all settings"},
		{kind: heading, label: "Server", help: "Only for agents that cannot start aura mcp themselves"},
		{kind: chooser, file: "mcp", key: "port", label: "Port on this computer", value: "0", check: portNumber,
			name: func(v string) string {
				if v == "0" || v == "" {
					return "Off"
				}
				return v
			},
			open: choosePort},
	}
	if port.get() == "0" {
		return list
	}
	return append(list,
		option{kind: button, label: "Connect Claude Code", help: "Copies the command, with the key in it. Paste it before you close this window", value: "Copy", open: copyConnect},
		option{kind: button, label: "Key of the server", help: "A new one disconnects the agents that have the old one", value: "New key", open: newKey})
}

func portNumber(v string) error {
	if n, err := strconv.Atoi(v); err != nil || n != 0 && (n < 1024 || n > 65535) {
		return errors.New("0 for none, or from 1024 to 65535")
	}
	return nil
}

func choosePort(w *window) {
	o := &option{kind: chooser, file: "mcp", key: "port", label: "Port", value: "0", check: portNumber}
	now := o.get()
	if now == "0" {
		now = usualPort
	}
	w.popup = newPrompt("Port, or 0 to turn the server off", now, "Save", func(w *window, v string) {
		if v != "0" && portNumber(v) == nil {
			if _, err := conf.SetMCPToken(false); err != nil {
				w.report(err)
				return
			}
		}
		w.save(o, v)
	})
}

func connectCommand(port int, token string) string {
	return fmt.Sprintf(`claude mcp add --transport http aura http://127.0.0.1:%d/mcp --header "Authorization: Bearer %s"`, port, token)
}

func copyConnect(w *window) {
	token, err := conf.SetMCPToken(false)
	if err != nil {
		w.report(err)
		return
	}
	if w.clip == nil {
		w.clip = ui.NewClipboard(w.x, w.win)
	}
	// The hint keeps it out of the clipboard history, as a password.
	if !w.clip.Own(map[string][]byte{"UTF8_STRING": []byte(connectCommand(conf.LoadMCP().Port, token)),
		"x-kde-passwordManagerHint": []byte("secret")}, 0) {
		w.fail("The clipboard is not free")
		return
	}
	w.say("Copied")
}

func newKey(w *window) {
	_, err := conf.SetMCPToken(true)
	if err == nil {
		err = reloadSession()
	}
	w.report(err)
}
