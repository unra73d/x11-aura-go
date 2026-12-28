package mcp

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

// basic are all tools that need no full access. A new tool that is basic has to be added here on purpose.
const basic = "status apps_list app_launch volume brightness player lock reload settings_list settings_set notify ask say " +
	"windows_list window desktop_switch keyboard_layout"

func TestAccess(t *testing.T) {
	full := false
	s := &server{access: func() bool { return full }}
	s.tools = tools(s)
	ran := ""
	for i := range s.tools {
		name := s.tools[i].name
		s.tools[i].args = nil
		s.tools[i].run = func(context.Context, args) (any, error) { ran = name; return nil, nil }
	}
	for _, tool := range s.tools {
		ran = ""
		s.call(context.Background(), tool.name, nil)
		if listed := strings.Contains(" "+basic+" ", " "+tool.name+" "); listed != (ran != "") {
			t.Errorf("%s ran with basic access: %v", tool.name, ran != "")
		}
	}
	if n := len(s.list()); n != len(strings.Fields(basic)) {
		t.Errorf("basic access sees %d tools", n)
	}
	full = true
	if len(s.list()) != len(s.tools) {
		t.Error("full access does not see all tools")
	}
}

func TestModeFile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if fullAccess() {
		t.Error("full without a file")
	}
	os.MkdirAll(conf.Dir(), 0o700)
	for text, want := range map[string]bool{"access = full\n": true, "access = basic": false, "access = FULL": false,
		"access = full\naccess = baisc\n": false, "acces = full": false, "# access = full": false} {
		os.WriteFile(conf.Path("mcp"), []byte(text), 0o600)
		if fullAccess() != want {
			t.Errorf("%q: full is %v", text, !want)
		}
	}
}

func TestProtocol(t *testing.T) {
	s := &server{access: func() bool { return false }}
	s.tools = tools(s)
	in := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","clientInfo":{"name":"test"}}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"screenshot"}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"volume","arguments":{"percent":900}}}
{"jsonrpc":"2.0","id":5,"method":"nothing"}
junk
`
	var out strings.Builder
	if err := s.serve(strings.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}
	answers := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(out.String()), "\n") {
		var m struct {
			ID json.RawMessage `json:"id"`
		}
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatal(err)
		}
		answers[string(m.ID)] = line
	}
	for id, want := range map[string]string{"1": `"protocolVersion":"2025-06-18"`, "2": `"windows_list"`, "3": "needs full access",
		"4": "from 1 to 100", "5": "-32601", "null": "-32700"} {
		if !strings.Contains(answers[id], want) {
			t.Errorf("answer %s has no %q: %s", id, want, answers[id])
		}
	}
	if len(answers) != 6 {
		t.Errorf("%d answers", len(answers))
	}
}

func TestCombination(t *testing.T) {
	for s, want := range map[string]int{"enter": 0, "a": 0, "ctrl+shift+t": 2, "super": 0} {
		if mods, key, err := combination(s); err != nil || key == 0 || len(mods) != want {
			t.Errorf("%s: %v %v %v", s, mods, key, err)
		}
	}
	for _, s := range []string{"", "hyper+a", "ctrl+nothing"} {
		if _, _, err := combination(s); err == nil {
			t.Errorf("%q was taken", s)
		}
	}
}
