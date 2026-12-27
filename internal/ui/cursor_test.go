package ui

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func testCursor(sizes ...uint32) []byte {
	le := binary.LittleEndian
	b := []byte("Xcur")
	for _, v := range []uint32{16, 0x10000, uint32(len(sizes))} {
		b = le.AppendUint32(b, v)
	}
	at := uint32(16 + 12*len(sizes))
	for _, s := range sizes {
		for _, v := range []uint32{0xfffd0002, s, at} {
			b = le.AppendUint32(b, v)
		}
		at += 36 + 4*s*s
	}
	for _, s := range sizes {
		for _, v := range []uint32{36, 0xfffd0002, s, 1, s, s, s / 2, s / 3, 0} {
			b = le.AppendUint32(b, v)
		}
		b = append(b, make([]byte, 4*s*s)...)
	}
	return b
}

func TestReadCursor(t *testing.T) {
	b := testCursor(12, 24, 48)
	c, err := readCursor(b, 26)
	if err != nil || c.w != 24 || c.x != 12 || c.y != 8 || len(c.pix) != 24*24*4 {
		t.Fatal(c, err)
	}
	for i := range len(b) { // a damaged file must not end the program
		readCursor(b[:i], 24)
	}
	for i := range 64 {
		d := append([]byte{}, b...)
		d[i] = 0xff
		readCursor(d, 24)
	}
}

func TestFindCursor(t *testing.T) {
	t.Setenv("XCURSOR_THEME", "one")
	home := t.TempDir()
	put := func(p, s string) {
		p = filepath.Join(home, ".icons", p)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(s), 0o600)
	}
	put("one/index.theme", "[Icon Theme]\nInherits=one,two\n") // also itself
	put("two/index.theme", "[Icon Theme]\nInherits = one\n")
	put("two/cursors/xterm", "")
	if p := findCursor(home, []string{"text", "xterm"}); p != filepath.Join(home, ".icons/two/cursors/xterm") {
		t.Error(p)
	}
}

func TestFindCursorInDataDirs(t *testing.T) {
	t.Setenv("XCURSOR_THEME", "mine")
	for _, env := range []string{"XDG_DATA_HOME", "XDG_DATA_DIRS"} {
		t.Setenv("XDG_DATA_HOME", t.TempDir())
		t.Setenv("XDG_DATA_DIRS", t.TempDir())
		p := filepath.Join(os.Getenv(env), "icons/mine/cursors/xterm")
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, nil, 0o600)
		if got := findCursor(t.TempDir(), []string{"xterm"}); got != p {
			t.Errorf("%s: found %q", env, got)
		}
	}
}
