package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWaitForEnd(t *testing.T) {
	const every = 5 * time.Millisecond
	ended := func(file string) chan bool {
		c := make(chan bool)
		go func() { waitForEnd(file, every); close(c) }()
		return c
	}
	is := func(c chan bool, want bool) {
		t.Helper()
		select {
		case <-c:
			if !want {
				t.Error("ended too early")
			}
		case <-time.After(200 * time.Millisecond):
			if want {
				t.Error("has not ended")
			}
		}
	}
	file := filepath.Join(t.TempDir(), "7")
	write := func(state string) {
		if err := os.WriteFile(file, []byte("UID=1\nSTATE="+state+"\nCLASS=user\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	is(ended(file), false) // no logind
	is(ended(filepath.Dir(file)), false)
	write("active")
	c := ended(file)
	is(c, false)
	write("online") // another user is in front
	is(c, false)
	write("closing")
	is(c, true)
	write("active")
	c = ended(file)
	is(c, false)
	os.Remove(file)
	is(c, true)
}
