package notes

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// reader makes a program that stands in for the voice.
func reader(t *testing.T, w *window, script string) (heard string) {
	t.Helper()
	dir := t.TempDir()
	w.reader, heard = filepath.Join(dir, "reader"), filepath.Join(dir, "heard")
	if err := os.WriteFile(w.reader, []byte("#!/bin/sh\ncat > "+heard+"\n"+script+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	w.posts = make(chan func(), 4)
	return heard
}

func (w *window) wait(t *testing.T) {
	t.Helper()
	select {
	case f := <-w.posts:
		f()
	case <-time.After(10 * time.Second):
		t.Fatal("the reader did not end")
	}
}

func TestReadAloud(t *testing.T) {
	w := testWindow(t)
	heard := reader(t, w, "")
	w.readAloud() // nothing to read
	if w.voice != nil {
		t.Fatal("an empty tab")
	}
	w.tab().insert("Перший рядок\nдругий", false)
	check := func(want string) {
		t.Helper()
		w.readAloud()
		w.wait(t)
		if b, _ := os.ReadFile(heard); string(b) != want || w.voice != nil || w.bad {
			t.Errorf("%q, want %q; %s", b, want, w.note)
		}
	}
	check("Перший рядок\nдругий")
	w.tab().at, w.tab().mark = pos{0, 0}, pos{0, 6}
	check("Перший")

	reader(t, w, "echo 'Error: no voice' >&2; exit 1")
	w.readAloud()
	w.wait(t)
	if w.note != "No voice" || !w.bad {
		t.Error(w.note)
	}
}

func TestStopReading(t *testing.T) {
	w := testWindow(t)
	heard := reader(t, w, "sleep 60 & echo $! > \"$0.child\"; wait")
	w.tab().insert("text", false)
	w.readAloud()
	child := ""
	for range 200 {
		b, _ := os.ReadFile(filepath.Join(filepath.Dir(heard), "reader.child"))
		if child = strings.TrimSpace(string(b)); child != "" {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	w.readAloud() // the same button
	w.wait(t)
	if w.voice != nil || w.bad {
		t.Error("it should stop without a complaint:", w.note)
	}
	for range 100 { // the player is gone too, or is about to be collected
		b, err := os.ReadFile("/proc/" + child + "/stat")
		if err != nil || strings.Contains(string(b), ") Z ") {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Error("the player still runs")
}
