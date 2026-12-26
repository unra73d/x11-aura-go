package auth

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/godbus/dbus/v5"
)

func TestListen(t *testing.T) {
	h := &helper{out: strings.NewReader("PAM_TEXT_INFO Place \\303\\251\nPAM_PROMPT_ECHO_OFF Password: \nother\nFAILURE\nSUCCESS\n")}
	var got []string
	h.listen(func(k sayKind, s string) { got = append(got, string(rune('0'+k))+s) })
	if want := []string{"2Place é", "0Password: ", "5"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	got = nil
	(&helper{out: strings.NewReader("")}).listen(func(k sayKind, s string) { got = append(got, string(rune('0'+k))) })
	if !slices.Equal(got, []string{"5"}) {
		t.Errorf("a helper that dies gives %q, want a failure", got)
	}
}

func TestUsers(t *testing.T) {
	id := func(kind string, uid uint32) identity {
		return identity{kind, map[string]dbus.Variant{"uid": dbus.MakeVariant(uid)}}
	}
	if os.Getuid() == 0 {
		got := users([]identity{id("unix-group", 0), id("unix-user", 1), id("unix-user", 0), id("unix-user", 4000000)})
		if !slices.Equal(got, []string{"root", "daemon"}) {
			t.Errorf("got %v", got)
		}
	}
}

func TestStartTime(t *testing.T) {
	if n, err := startTime(os.Getpid()); err != nil || n == 0 {
		t.Error(n, err)
	}
}
