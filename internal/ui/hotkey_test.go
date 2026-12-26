package ui

import "testing"

func TestHotkey(t *testing.T) {
	for _, s := range []string{"super+space", "ctrl+alt+t", "f12", "super+shift+f1", "alt+/", "print"} {
		m, k, err := ParseHotkey(s)
		if err != nil {
			t.Errorf("%q: %v", s, err)
			continue
		}
		m2, k2, err := ParseHotkey(HotkeyName(m, k))
		if err != nil || m != m2 || k != k2 {
			t.Errorf("%q became %q", s, HotkeyName(m, k))
		}
	}
	for _, s := range []string{"", "a", "space", "shift+a", "foo+a", "super+", "super+foo", "f25"} {
		if _, _, err := ParseHotkey(s); err == nil {
			t.Errorf("%q was accepted", s)
		}
	}
}
