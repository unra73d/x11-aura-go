package notes

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func again(t *testing.T, s *store) *store {
	t.Helper()
	n := &store{dir: s.dir}
	if p := n.load(); p != "" {
		t.Fatal(p)
	}
	return n
}

func (t *tab) write(s string) { t.insert(s, false); t.Changed = t.Path != "" }

func TestNothingIsLost(t *testing.T) {
	dir := t.TempDir()
	s := &store{dir: filepath.Join(dir, "store")}
	s.load()
	if len(s.Tabs) != 1 || !s.Tabs[0].empty() {
		t.Fatal("one empty tab at first")
	}
	s.Tabs[0].write("Ідея: блокнот\nякий не забуває")
	file := filepath.Join(dir, "list.txt")
	os.WriteFile(file, []byte("milk\r\neggs\r\n"), 0o640)
	if err := s.open(file); err != nil {
		t.Fatal(err)
	}
	f := s.Tabs[1]
	f.at, f.mark = f.end(), f.end()
	f.write("tea\n")
	if err := s.keep(); err != nil {
		t.Fatal(err)
	}

	// After a crash or a restart: the text without a file, the change that is not saved, and the cursor.
	s = again(t, s)
	f = s.Tabs[1]
	if len(s.Tabs) != 2 || s.Active != 1 || s.Tabs[0].String() != "Ідея: блокнот\nякий не забуває" || s.Tabs[0].name() != "Ідея: блокнот" ||
		f.String() != "milk\neggs\ntea\n" || !f.Changed || f.at != f.end() {
		t.Fatalf("%q %q", s.Tabs[0].String(), f.String())
	}
	if b, _ := os.ReadFile(file); string(b) != "milk\r\neggs\r\n" {
		t.Fatal("the file must wait for the user")
	}
	if err := f.save(); err != nil {
		t.Fatal(err)
	}
	st, _ := os.Stat(file)
	if b, _ := os.ReadFile(file); string(b) != "milk\r\neggs\r\ntea\r\n" || st.Mode().Perm() != 0o640 || f.Changed {
		t.Fatalf("%q %v", b, st.Mode())
	}

	// A closed tab comes back, also later.
	if err := s.close(0); err != nil {
		t.Fatal(err)
	}
	s.keep()
	s = again(t, s)
	if len(s.Tabs) != 1 || s.Tabs[0].String() != "milk\neggs\ntea\n" {
		t.Fatal(len(s.Tabs))
	}
	if err := s.reopen(); err != nil || s.Tabs[1].String() != "Ідея: блокнот\nякий не забуває" {
		t.Fatal(err)
	}
	s.keep()

	// Without the list the texts are still there.
	os.WriteFile(filepath.Join(s.dir, "tabs.json"), []byte("{broken"), 0o600)
	n := &store{dir: s.dir}
	if p := n.load(); p == "" || len(n.Tabs) != 1 || n.Tabs[0].String() != "Ідея: блокнот\nякий не забуває" {
		t.Fatal(p, len(n.Tabs))
	}
}

func TestClosedAreLimited(t *testing.T) {
	s := &store{dir: t.TempDir()}
	s.load()
	for range maxClosed + 5 {
		s.Tabs[0].write("x")
		if err := s.close(0); err != nil {
			t.Fatal(err)
		}
	}
	s.keep()
	m, _ := filepath.Glob(filepath.Join(s.dir, "*.txt"))
	if len(s.Closed) != maxClosed || len(m) != maxClosed+1 { // and the empty one that is open
		t.Error(len(s.Closed), len(m))
	}
}

func TestOthersWrite(t *testing.T) {
	dir := t.TempDir()
	s := &store{dir: filepath.Join(dir, "store")}
	s.load()
	file := filepath.Join(dir, "a.txt")
	put := func(x string, age time.Duration) {
		os.WriteFile(file, []byte(x), 0o600)
		os.Chtimes(file, time.Time{}, time.Now().Add(-age))
	}
	put("one", time.Hour)
	if err := s.open(file); err != nil {
		t.Fatal(err)
	}
	f := s.Tabs[0]
	if len(s.Tabs) != 1 {
		t.Fatal("the empty tab should make place")
	}
	put("two", time.Minute)
	if _, changed := s.look(); !changed || f.String() != "two" {
		t.Fatal("the new text of the file:", f.String())
	}
	f.write("mine ")
	put("three", time.Second)
	if err := f.save(); err != errOther {
		t.Fatal("must warn before it replaces the text of others:", err)
	}
	if err := f.save(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); string(b) != f.String() {
		t.Fatalf("%q", b)
	}
	os.Remove(file)
	s.look()
	s.keep()
	if s = again(t, s); s.Tabs[0].String() != f.String() || !s.Tabs[0].Changed {
		t.Fatal("the file is gone, but not its text")
	}
	for name, b := range map[string]string{"zero": "a\x00b", "none/x.txt": ""} {
		if b != "" {
			os.WriteFile(filepath.Join(dir, name), []byte(b), 0o600)
		}
		if s.open(filepath.Join(dir, name)) == nil {
			t.Error(name, "must not open")
		}
	}
}

func TestOldLetters(t *testing.T) {
	dir := t.TempDir()
	s := &store{dir: dir}
	s.load()
	file := filepath.Join(dir, "old")
	os.WriteFile(file, []byte{0xcf, 0xf0, 0xe8, 0xe2, 0xb3, 0xf2}, 0o600)
	if err := s.open(file); err != nil || s.Tabs[0].String() != "Привіт" {
		t.Fatal(err, s.Tabs[0].String())
	}
	s.Tabs[0].write("О")
	s.Tabs[0].save()
	if b, _ := os.ReadFile(file); len(b) != 7 || b[0] != 0xce {
		t.Fatalf("% x", b)
	}
	s.Tabs[0].write("漢")
	if err := s.Tabs[0].save(); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); string(b) != "О漢Привіт" {
		t.Fatalf("%q", b)
	}
}

func TestOnlyOne(t *testing.T) {
	dir := t.TempDir()
	calls, err := alone(dir, nil)
	if err != nil || calls == nil {
		t.Fatal(err)
	}
	got := make(chan []string, 1)
	go func() { got <- <-calls }()
	if c, err := alone(dir, []string{"/a b"}); c != nil || err != nil {
		t.Fatal(c, err)
	}
	if p := <-got; len(p) != 1 || p[0] != "/a b" {
		t.Fatal(p)
	}
}

// Every change can be undone and done again, whatever it was.
func TestUndo(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	x := newText("перший рядок\n\n\tthird  line, end")
	was := []string{x.String()}
	for range 400 {
		p := func() pos {
			l := r.IntN(len(x.lines))
			return pos{l, r.IntN(len(x.lines[l]) + 1)}
		}
		x.at, x.mark = p(), p()
		s := []string{"", "a", "б в", "\n", "x\ny\n\nz"}[r.IntN(5)]
		a, b := x.selection()
		want := x.get(pos{}, a) + s + x.get(b, x.end())
		same := a == b && s == ""
		x.insert(s, false)
		if x.String() != want || x.at != after(a, s) || len(x.rows) != len(x.lines) {
			t.Fatalf("%q, want %q", x.String(), want)
		}
		if !same {
			was = append(was, want)
		}
	}
	for i := len(was) - 2; i >= 0; i-- {
		if !x.undo() || x.String() != was[i] {
			t.Fatal("undo", i)
		}
	}
	for _, s := range was[1:] {
		if !x.redo() || x.String() != s {
			t.Fatal("redo")
		}
	}
	x = newText("")
	for _, c := range "one two" {
		x.insert(string(c), true)
	}
	x.undo()
	if x.String() != "one " {
		t.Errorf("undo goes by words: %q", x.String())
	}
}

func TestMoveAndFind(t *testing.T) {
	x := newText("Кава, чай\nthe_word don't\nкАВа")
	if p := x.wordRight(pos{0, 0}); p.Col != 4 {
		t.Error(p)
	}
	if p := x.wordLeft(pos{1, 14}); p.Col != 9 {
		t.Error(p)
	}
	if a, b := x.word(pos{1, 3}); a.Col != 0 || b.Col != 8 {
		t.Error(a, b)
	}
	if a, _, ok := x.find("кава", pos{0, 4}, false); !ok || a != (pos{2, 0}) {
		t.Error(a, ok)
	}
	if a, _, ok := x.find("кава", pos{2, 0}, true); !ok || a != (pos{0, 0}) {
		t.Error(a, ok)
	}
	if a, _, ok := x.find("чай", pos{2, 1}, false); !ok || a != (pos{0, 6}) {
		t.Error("it should start again", a, ok)
	}
	if _, _, ok := x.find("tea", pos{}, false); ok {
		t.Error("tea")
	}
	x.mark, x.at = pos{0, 2}, pos{2, 0}
	x.indent(false)
	if x.String() != "\tКава, чай\n\tthe_word don't\nкАВа" {
		t.Errorf("%q", x.String())
	}
	x.indent(true)
	if x.String() != "Кава, чай\nthe_word don't\nкАВа" {
		t.Errorf("%q", x.String())
	}
}
