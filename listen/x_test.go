package main

import (
	"os"
	"testing"
	"time"

	"github.com/unra73d/x11-aura-go/internal/ui"
)

// TestType types into the focused window. It needs a display made for it.
func TestType(t *testing.T) {
	if os.Getenv("DICTATE_TEST_TYPE") == "" {
		t.Skip("DICTATE_TEST_TYPE is not set")
	}
	c, err := ui.Connect()
	if err != nil {
		t.Fatal(err)
	}
	k, err := newKeys(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := k.shareLayouts(7); err != nil {
		t.Fatal(err)
	}
	k.lockGroup(1)
	k.lockCaps(true)
	if err := k.typeText(0, "Ґанок, з'їзд — €5 «Go» 100% @home; Test?? ы"); err != nil {
		t.Error(err)
	}
	time.Sleep(200 * time.Millisecond)
	if err := k.typeText(3, "Їжак!"); err != nil {
		t.Error(err)
	}
	if g, l := k.group(); g != 1 || l&2 == 0 {
		t.Errorf("layout %d and locks %d were not restored", g, l)
	}
}
