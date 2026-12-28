package greeter

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

// follow makes a window without a screen, and returns what LightDM hears.
func follow(t *testing.T) (*window, func() string, func()) {
	t.Setenv("HOME", t.TempDir())
	said := make(chan string, 20)
	s, _ := pretend(said)
	w := &window{s: s, cfg: &Config{Theme: conf.DefaultTheme(), Users: "type"}, who: -1, sessions: []session{{"", "Last"}, {"aura", "Aura"}}}
	w.quiet = true
	w.wipe()
	hear := func() {
		m, err := s.next()
		if err != nil {
			t.Fatal(err)
		}
		w.heard(m)
	}
	return w, func() string { return <-said }, hear
}

func TestLogin(t *testing.T) {
	w, said, hear := follow(t)
	want := func(s string) {
		t.Helper()
		if got := said(); got != s {
			t.Fatalf("LightDM heard %q, not %q", got, s)
		}
	}
	w.s.connect()
	want("connect 1.32.0")
	w.users = []user{{"ann", "Ann"}, {"bob", ""}}
	hear() // connected, and the name is asked for
	want("user ann")
	hear()
	w.choose(1)
	want("user bob")
	hear()
	if len(w.ask) != 1 || w.ask[0].style != askHidden {
		t.Fatal(w.ask)
	}

	w.text = append(w.text, "wrong"...)
	was := w.text
	w.send()
	want("answer wrong")
	if strings.Contains(string(was[:cap(was)]), "wrong") {
		t.Error("the password is still in memory")
	}
	hear()
	want("user bob") // the next try
	if !w.bad {
		t.Error("no message about the wrong password")
	}

	// The password is typed before it is asked for.
	w.text = append(w.text, "пароль"...)
	w.send()
	hear()
	want("answer пароль")
	w.what = 1
	hear()
	want("start aura")
	if !w.busy || lastUser() != "bob" {
		t.Error(w.busy, lastUser())
	}
}

func TestOldAnswers(t *testing.T) {
	w := &window{s: &server{turn: 5}, quiet: true}
	w.heard(message{event: event{ended: true, good: true}, turn: 4})
	if w.busy {
		t.Error("the answer about an older user started a session")
	}
}

func TestBrokenMessages(t *testing.T) {
	for id := range uint32(9) {
		for n := range 24 {
			if m, _ := read(id, make([]byte, n)); m.good && n < 12 {
				t.Errorf("message %d of %d bytes is a yes", id, n)
			}
		}
	}
	if m, _ := read(hearPrompt, putInt(putInt(putInt(nil, 1), 1<<31), 1<<31)); len(m.questions) > 0 {
		t.Error(m)
	}
}

func TestUsersAndSessions(t *testing.T) {
	d := t.TempDir()
	os.WriteFile(filepath.Join(d, "passwd"), []byte("root:x:0:0:root:/root:/bin/sh\nmia:x:1001:1::/home/mia:/bin/zsh\nann:x:1000:1:Ann B,,,:/home/ann:/bin/bash\n"+
		"x:x:1002:1::/:/usr/sbin/nologin\nnobody:x:65534:1::/:/bin/sh\nbroken\n"), 0o600)
	if got := readUsers(filepath.Join(d, "passwd")); !slices.Equal(got, []user{{"ann", "Ann B"}, {"mia", ""}}) {
		t.Error(got)
	}
	os.WriteFile(filepath.Join(d, "a.desktop"), []byte("[Desktop Entry]\nName=Aura\nName[uk]=Аура\n"), 0o600)
	os.WriteFile(filepath.Join(d, "b.desktop"), []byte("Name=Gone\nTryExec=/no/such/file\n"), 0o600)
	os.WriteFile(filepath.Join(d, "c.desktop"), []byte("Name=Secret\nHidden=true\n"), 0o600)
	if got := readSessions(d, d); !slices.Equal(got[1:], []session{{"a", "Aura"}}) {
		t.Error(got)
	}
	os.WriteFile(filepath.Join(d, "old"), []byte("[greeter]\n#background=/no\nbackground = /b.png\n"), 0o600)
	if got := firstConfig(filepath.Join(d, "old"), ""); !strings.Contains(got, "wallpaper = /b.png\n") {
		t.Error(got)
	}
	os.WriteFile(filepath.Join(d, "conf"), []byte(firstConfig("", "")), 0o600)
	if c, err := loadConfig(filepath.Join(d, "conf")); err != nil || c.Users != "list" || c.Wallpaper != "aura" {
		t.Error(c, err)
	}
}

// An account without a password passes the check at once, so choosing it must not be enough.
func TestNoPassword(t *testing.T) {
	passed := message{event: event{ended: true, good: true}}
	w, said, _ := follow(t)
	w.users = []user{{"ann", ""}, {"bob", ""}}
	w.who = 0
	w.begin()
	if got := said(); got != "user ann" {
		t.Fatal(got)
	}
	w.s.next() // pretend asks all the same; a real account without a password does not
	passed.turn = w.s.turn
	w.heard(passed)
	if w.busy || !w.ready {
		t.Fatal("logged in without a confirmation")
	}
	w.send()
	if got := said(); !w.busy || got != "start " {
		t.Error("Enter does not log in:", got)
	}

	// Why the session did not start stays to be read.
	w, _, _ = follow(t)
	w.users, w.who = []user{{"ann", ""}}, 0
	w.say("The session does not start", true)
	w.begin()
	w.s.next()
	passed.turn = w.s.turn
	w.heard(passed)
	if !w.ready || w.note != "The session does not start" {
		t.Error("the reason is gone:", w.note)
	}

	// A fingerprint is a confirmation: the reader is asked for with a message.
	w, _, _ = follow(t)
	w.users, w.who = []user{{"ann", ""}}, 0
	w.begin()
	w.s.next()
	w.heard(message{event: event{questions: []question{{sayInfo, "Place your finger on the reader"}}}, turn: w.s.turn})
	passed.turn = w.s.turn
	w.heard(passed)
	if !w.busy || w.ready {
		t.Error("a fingerprint does not log in")
	}
}
