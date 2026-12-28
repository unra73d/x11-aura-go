package lang

import (
	"strings"
	"testing"
)

func said(text string) string {
	var b strings.Builder
	for _, n := range English(text) {
		s := strings.TrimPrefix(n.Symbol, "en/")
		if n.Symbol == Start || n.Symbol == End {
			continue
		}
		if n.Symbol == Gap {
			s = " "
		}
		if n.Stress > 0 {
			s = "'" + s
		}
		b.WriteString(s)
	}
	return b.String()
}

func TestEnglish(t *testing.T) {
	for text, want := range map[string]string{
		"Though it was tough, I got through.": "ð'oʊ ɪt wəz t'ʌf,aɪ g'ɑt θɹ'u.",
		"The water, the apple.":               "ðə w'ɔɾɚ,ði 'æpəl.",
		"I want to go to Austin.":             "aɪ w'ɑnt tə g'oʊ tu 'ɔstən.",
		"Where are you from?":                 "w'ɛɹ ɚ ju fɹ'ʌm?",
		"Frieren's boxes":                     "fɹ'iɹənz b'ɑksəz",
		"It debugged 3 files.":                "ɪt dib'ʌgd θɹ'i f'aɪlz.",
		"PDF":                                 "pidi'ɛf",
		"blorped":                             "bl'ɔɹpt",
	} {
		if got := said(text); got != want {
			t.Errorf("%q\n got %s\nwant %s", text, got, want)
		}
	}
	if English(" ... ") != nil || English("") != nil {
		t.Error("nothing to say must give nil")
	}
}

func TestEnglishNumbers(t *testing.T) {
	for text, want := range map[string]string{
		"In 1987, 2005 and 2026": "In nineteen eighty seven , two thousand five and twenty twenty six",
		"$3.50 or 1 €":           "three dollars fifty or one euro",
		"12:05, 9:00":            "twelve oh five , nine o'clock",
		"the 21st and 40th":      "the twenty first and fortieth",
		"1,234,567 -2.5 80%":     "one million two hundred thirty four thousand five hundred sixty seven minus two point five eighty percent",
		"Dr. Who, 007":           "doctor Who, zero zero seven",
	} {
		if got := strings.Join(strings.Fields(expandEnglish(text)), " "); got != want {
			t.Errorf("%q\n got %s\nwant %s", text, got, want)
		}
	}
}

func TestEnglishInventory(t *testing.T) {
	known := map[string]bool{}
	for _, s := range EnglishSounds {
		if known[s.Symbol] {
			t.Errorf("%s twice", s.Symbol)
		}
		known[s.Symbol] = true
	}
	// Every word of the dictionary must come out in known sounds.
	for _, line := range strings.Split(strings.TrimSpace(cmudict), "\n") {
		_, phones, _ := strings.Cut(line, " ")
		phones, _, _ = strings.Cut(phones, "#")
		for _, p := range strings.Fields(phones) {
			if s := enSound[strings.TrimRight(p, "012")]; !known["en/"+s] {
				t.Fatalf("%s: %q", line, p)
			}
		}
	}
	for part, sounds := range enSpell {
		for _, p := range strings.Fields(sounds) {
			if enSound[p] == "" {
				t.Errorf("%s: %q", part, p)
			}
		}
	}
}
