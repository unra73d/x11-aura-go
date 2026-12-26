package ui

import "testing"

func TestField(t *testing.T) {
	f := NewField("one two")
	press := func(k Key) { f.Press(nil, 0, k, 0) }
	check := func(want string, at int) {
		t.Helper()
		if f.String() != want || f.At != at {
			t.Errorf("got %q at %d, want %q at %d", f.String(), f.At, want, at)
		}
	}
	press(Key{Sym: KeyBackspace, Ctrl: true})
	check("one ", 4)
	press(Key{Text: 'ї'})
	press(Key{Sym: KeyLeft})
	press(Key{Sym: KeyBackspace})
	check("oneї", 3)
	press(Key{Sym: KeyLeft, Ctrl: true})
	press(Key{Sym: KeyBackspace})
	check("oneї", 0)
	press(Key{Sym: KeyDelete})
	check("neї", 0)
	press(Key{Sym: KeyEnd})
	press(Key{Sym: KeyDelete})
	press(Key{Sym: KeyRight})
	check("neї", 3)
	f.Insert("a\nb\x00\n")
	check("neїa b", 6)
}
