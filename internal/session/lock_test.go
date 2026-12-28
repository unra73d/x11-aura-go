package session

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestLockerCommand(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("XDG_SEAT_PATH", "/org/freedesktop/DisplayManager/Seat0")
	c := newConfig()
	if usesGreeter(c) || lockerCommand(c) != nil {
		t.Error("something was found where nothing is installed")
	}
	for _, n := range []string{"i3lock", "dm-tool"} {
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for setting, want := range map[string]bool{"auto": true, "greeter": true, "i3lock": false, "none": false} {
		c.Locker = setting
		if got := usesGreeter(c); got != want {
			t.Errorf("%s: login screen %v", setting, got)
		}
		if covered := lockerCommand(c) != nil; covered != (setting != "none") {
			t.Errorf("%s: cover %v", setting, covered)
		}
	}
	c.Locker = "auto"
	if got := lockerCommand(c); !slices.Contains(got, "--color=000000") {
		t.Errorf("i3lock starts as %v", got)
	}
	t.Setenv("XDG_SEAT_PATH", "")
	if usesGreeter(c) {
		t.Error("the login screen was chosen without LightDM")
	}
}

func TestCoverGivesWay(t *testing.T) {
	// Another locker wins while ours tries: there must be no second try, which would lock again after the password.
	other, tries := false, 0
	err := tryToCover(func() bool { return other }, func() {}, func() error { tries++; other = true; return errors.New("no keyboard") })
	if err != nil || tries != 1 {
		t.Error(err, tries)
	}
	tries = 0
	if err := tryToCover(func() bool { return false }, func() {}, func() error { tries++; return errors.New("no keyboard") }); err == nil || tries != 5 {
		t.Error(err, tries)
	}
}

func TestComeback(t *testing.T) {
	on, greeted := true, 0
	b := &comeback{locked: func() bool { return on }, greet: func() { greeted++ }}
	start := time.Now()
	b.arrived(start)
	b.arrived(start.Add(2 * time.Second)) // the login screen has failed
	if greeted != 1 {
		t.Error("greeted", greeted)
	}
	b.arrived(start.Add(time.Minute))
	on = false // a login has opened the session
	b.arrived(start.Add(2 * time.Minute))
	if greeted != 2 {
		t.Error("greeted", greeted)
	}
}

// A game may hold the keyboard so that no locker starts. The login screen needs no grab.
func TestGreeterWithoutCover(t *testing.T) {
	broken, greeted := errors.New("no keyboard"), 0
	greet := func() error { greeted++; return nil }
	if err := coverThenGreet(func() error { return broken }, greet); !errors.Is(err, broken) || greeted != 1 {
		t.Error(err, greeted)
	}
}

func TestAfterSleep(t *testing.T) {
	for _, c := range []struct {
		missed, locked bool
		want           string
	}{{true, false, "lock"}, {false, true, "greet"}, {false, false, ""}} {
		got := ""
		afterSleep(c.missed, func() bool { return c.locked },
			func() error { got += "lock"; return nil }, func() error { got += "greet"; return nil })
		if got != c.want {
			t.Errorf("missed %v, locked %v: %q", c.missed, c.locked, got)
		}
	}
}
