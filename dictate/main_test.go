package main

import (
	"fmt"
	"os"
	"testing"
	"time"
)

func TestChange(t *testing.T) {
	for _, c := range []struct {
		typed, want string
		back        int
		add         string
	}{
		{"", "Привіт", 0, "Привіт"},
		{"Привіт", "Привіт, світе", 0, ", світе"},
		{"Привід", "Привіт", 1, "т"},
		{"кіт", "", 3, ""},
		{"same", "same", 0, ""},
		{"aі", "aї", 1, "ї"}, // the two letters share their first byte
	} {
		if back, add := change(c.typed, c.want); back != c.back || add != c.add {
			t.Errorf("change(%q, %q) = %d, %q", c.typed, c.want, back, add)
		}
	}
}

func TestWrap(t *testing.T) {
	for _, c := range []struct {
		text, tag string
		final     bool
		want      string
	}{
		{"так", "", false, "так"},
		{"так", "", true, "так "},
		{"так", "dictated", false, "<dictated>так"},
		{"так", "dictated", true, "<dictated>так</dictated> "},
		{"", "dictated", true, ""},
	} {
		if got := wrap(c.text, c.tag, c.final); got != c.want {
			t.Errorf("wrap(%q, %q, %v) = %q, want %q", c.text, c.tag, c.final, got, c.want)
		}
	}
}

func TestSymOf(t *testing.T) {
	for r, want := range map[rune]uint32{'a': 'a', 'ї': 0x6a7, 'Щ': 0x6fd, 'ь': 0x6d8, 'Я': 0x6f1, '—': 0x1002014} {
		if got := uint32(symOf(r)); got != want {
			t.Errorf("symOf(%q) = %#x, want %#x", r, got, want)
		}
	}
}

func TestClean(t *testing.T) {
	if got := clean(" a\n b\t"); got != "a b" {
		t.Errorf("clean = %q", got)
	}
}

func TestAgree(t *testing.T) {
	for _, c := range [][3]string{
		{"", "one two", ""},
		{"one two", "one two three", "one two"},
		{"one two", "one two", "one"},
		{"one too three", "one two three", "one"},
	} {
		if got := agree(c[0], c[1]); got != c[2] {
			t.Errorf("agree(%q, %q) = %q", c[0], c[1], got)
		}
	}
}

func TestPause(t *testing.T) {
	x := make([]float32, 3*sampleRate)
	for i := range 2 * sampleRate {
		x[i] = float32(i%100)/200 - 0.25
	}
	if !endsQuiet(x) || endsQuiet(x[:2*sampleRate]) {
		t.Error("a pause is not told from speech")
	}
	if at := quietest(x); at < 2*sampleRate {
		t.Errorf("cut at %d, inside the speech", at)
	}
}

// TestPace plays a raw file at normal speed and prints when text appears.
func TestPace(t *testing.T) {
	name := os.Getenv("DICTATE_TEST_AUDIO")
	if name == "" {
		t.Skip("DICTATE_TEST_AUDIO is not set")
	}
	m, err := loadModel("model-after", false, "")
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	f, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fast := make(chan []float32, 1<<14)
	readAudio(f, fast, nil)
	close(fast)
	if os.Getenv("DICTATE_TEST_WHOLE") != "" {
		var all []float32
		for x := range fast {
			all = append(all, x...)
		}
		for _, cut := range []int{len(all), sampleRate * 15 / 2, sampleRate * 7} {
			fmt.Printf("first %.1fs at once: %s\n", float64(cut)/sampleRate, m.(*afterModel).decode(all[:min(cut, len(all))]))
		}
		return
	}
	audio := make(chan []float32, 1<<14)
	start := time.Now()
	go func() {
		n := 0
		for x := range fast {
			n += len(x)
			time.Sleep(time.Until(start.Add(time.Duration(n) * time.Second / sampleRate)))
			audio <- x
		}
		fmt.Printf("%5.1fs END OF SOUND\n", time.Since(start).Seconds())
		close(audio)
	}()
	typed, deleted := "", 0
	show := func(s string) {
		back, add := change(typed, s)
		deleted += back
		fmt.Printf("%5.1fs -%d +%q\n", time.Since(start).Seconds(), back, add)
		typed = s
	}
	show(m.Transcribe(audio, show))
	fmt.Println("deleted", deleted, "\nFINAL", typed)
}
