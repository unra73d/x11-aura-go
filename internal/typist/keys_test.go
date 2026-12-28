package typist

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
	k, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := k.ShareLayouts(7); err != nil {
		t.Fatal(err)
	}
	k.lockGroup(1)
	k.lockCaps(true)
	if err := k.Type(0, "Ґанок, з'їзд — €5 «Go» 100% @home; Test?? ы"); err != nil {
		t.Error(err)
	}
	time.Sleep(200 * time.Millisecond)
	if err := k.Type(3, "Їжак!"); err != nil {
		t.Error(err)
	}
	if g, l := k.group(); g != 1 || l&2 == 0 {
		t.Errorf("layout %d and locks %d were not restored", g, l)
	}
}

func TestSymOf(t *testing.T) {
	for r, want := range map[rune]uint32{'a': 'a', 'ї': 0x6a7, 'Щ': 0x6fd, 'ь': 0x6d8, 'Я': 0x6f1, '—': 0x1002014} {
		if got := uint32(symOf(r)); got != want {
			t.Errorf("symOf(%q) = %#x, want %#x", r, got, want)
		}
	}
}
