package main

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// The expected symbols come from the original Python front end.
func TestPhonemize(t *testing.T) {
	words, err := mapFile("stress.bin")
	if err != nil {
		t.Fatal(err)
	}
	d, err := openLexicon(words)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile("testdata/phonemes.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Text        string
		IDs, Stress []int64
	}
	if err := json.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if ids, stress := d.phonemize(c.Text); !slices.Equal(ids, c.IDs) || !slices.Equal(stress, c.Stress) {
			t.Errorf("%q: got %v %v, want %v %v", c.Text, ids, stress, c.IDs, c.Stress)
		}
	}
}

func TestSentences(t *testing.T) {
	got := sentences("Ха-ха! Це проф. Коваль. А це Т. Шевченко? Так")
	want := []string{"Ха-ха! Це проф. Коваль.", "А це Т. Шевченко?", "Так."}
	if !slices.Equal(got, want) {
		t.Errorf("got %q", got)
	}
}
