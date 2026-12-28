package main

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// The ids must be those of the trained model: testdata/symbols.json is its table.
func TestCzechPhonemes(t *testing.T) {
	b, err := os.ReadFile("testdata/symbols.json")
	if err != nil {
		t.Fatal(err)
	}
	var symbols []string
	if err := json.Unmarshal(b, &symbols); err != nil {
		t.Fatal(err)
	}
	for s, id := range czechID {
		if symbols[id] != s {
			t.Errorf("%s has id %d, there is %s", s, id, symbols[id])
		}
	}
	for s, id := range englishID {
		if symbols[id] != s {
			t.Errorf("%s has id %d, there is %s", s, id, symbols[id])
		}
	}
	if n := len(symbolID) + len(czechID) + len(englishID); n != len(symbols) {
		t.Errorf("%d sounds, the model has %d", n, len(symbols))
	}
	for s, id := range symbolID {
		if symbols[id] != s {
			t.Errorf("%s has id %d, there is %s", s, id, symbols[id])
		}
	}
	ids, stress := czechPhonemes("Tři.")
	var got []string
	for _, id := range ids {
		got = append(got, symbols[id])
	}
	if want := []string{"<bos>", "cs/t", "cs/ř̥", "cs/i", ".", "<eos>"}; !slices.Equal(got, want) || !slices.Equal(stress, []int64{0, 0, 0, 2, 0, 0}) {
		t.Errorf("got %q %v", got, stress)
	}
	if ids, _ := czechPhonemes("..."); ids != nil {
		t.Error("nothing to say must give nil")
	}
}
