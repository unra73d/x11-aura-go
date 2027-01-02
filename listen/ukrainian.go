package main

import (
	_ "embed"
	"strings"
	"unicode"
)

// The model takes short Ukrainian phrases for Russian. A phrase that looks Russian is heard once more, after a
// short Ukrainian lead-in, and the words that come after the lead-in are kept. The lead-in is the voice of Aura:
// frieren/aura-frieren -v taliesin -e neutral -s 1 -l uk, "Сьогодні ввечері йде дощ."
// It is short on purpose: after a longer one the model can swallow a phrase that starts at once.
// Its words are cut off by time, so they never reach the text.

//go:embed leadin-uk.raw
var leadInRaw []byte

var leadIn = pcm(leadInRaw)

const (
	leadGap       = sampleRate  // silence between the lead-in and the phrase
	leadCut       = leadGap / 2 // the cut is in the middle of that silence
	russianOnly   = "ыэъё"      // letters that Russian has and Ukrainian has not
	ukrainianOnly = "іїєґ"      // letters that Ukrainian has and Russian has not
)

// ukrainian reports whether the language is Ukrainian, the only one that the lead-in serves.
func (m *afterModel) ukrainian() bool { return strings.HasPrefix(m.lang, "uk") }

// phraseText is the text of a finished phrase. Ukrainian that looks Russian is heard again after the lead-in,
// and the second text is kept only when it is usable. A text with English in it is kept as it is: the second
// hearing would turn the English into Cyrillic.
func (m *afterModel) phraseText(x []float32) string {
	first := m.decode(x)
	if englishRun(first) || !m.ukrainian() || !looksRussian(first) {
		return first
	}
	if second := m.afterLeadIn(x); usable(second, first) {
		return second
	}
	return first
}

// attempt is the text of a phrase that is not finished yet. A text that looks Russian counts as nothing.
func (m *afterModel) attempt(x []float32) string {
	text := m.decode(x)
	if m.ukrainian() && looksRussian(text) {
		return ""
	}
	return text
}

// afterLeadIn hears the lead-in, the silence and the phrase, and gives the words that start after the cut.
func (m *afterModel) afterLeadIn(x []float32) string {
	y := make([]float32, 0, len(leadIn)+leadGap+len(x))
	y = append(y, leadIn...)
	y = append(y, make([]float32, leadGap)...)
	y = append(y, x...)
	_, toks := m.recognize(y)
	cut := float32(len(leadIn)+leadCut) / sampleRate
	i := 0
	for i < len(toks) && (toks[i].at < cut || !strings.HasPrefix(toks[i].text, " ")) {
		i++
	}
	var b strings.Builder
	for _, t := range toks[i:] {
		b.WriteString(t.text)
	}
	return strings.TrimLeftFunc(clean(b.String()), unicode.IsPunct)
}

// looksRussian reports whether the text has Cyrillic letters, and either a letter of Russian only or none of the
// letters of Ukrainian only.
func looksRussian(s string) bool {
	low := strings.ToLower(s)
	return strings.ContainsFunc(low, isCyrillic) && (strings.ContainsAny(low, russianOnly) || !strings.ContainsAny(low, ukrainianOnly))
}

// englishRun reports whether the text has three words in a row that are Latin and have no Cyrillic. Punctuation
// between the words does not break the row.
func englishRun(s string) bool {
	run := 0
	for _, w := range strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) }) {
		if !strings.ContainsFunc(w, isLatin) || strings.ContainsFunc(w, isCyrillic) {
			run = 0
			continue
		}
		if run++; run == 3 {
			return true
		}
	}
	return false
}

// usable reports whether the text after the lead-in may replace the first text: it must be Ukrainian, and keep
// at least three quarters of its letters. Letters, not words, so that a word the model splits or joins does not
// count as a lost word, and a lost sentence does.
func usable(second, first string) bool {
	low := strings.ToLower(second)
	return strings.ContainsFunc(low, isCyrillic) && !strings.ContainsAny(low, russianOnly) &&
		4*letters(second) >= 3*letters(first)
}

// letters counts the letters of a text, not its spaces or punctuation.
func letters(s string) int {
	n := 0
	for _, r := range s {
		if unicode.IsLetter(r) {
			n++
		}
	}
	return n
}

func isCyrillic(r rune) bool { return unicode.Is(unicode.Cyrillic, r) }

func isLatin(r rune) bool { return unicode.Is(unicode.Latin, r) }
