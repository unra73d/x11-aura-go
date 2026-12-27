package lang

import (
	_ "embed"
	"regexp"
	"strings"
)

// EnglishSounds is the inventory in a frozen order, American English: trained tables are indexed by it.
var EnglishSounds = []Sound{
	{"en/p", "p"}, {"en/b", "b"}, {"en/t", "t"}, {"en/d", "d"}, {"en/ɾ", "d"}, {"en/k", "k"}, {"en/g", "ɡ"}, {"en/f", "f"},
	{"en/v", "ʋ"}, {"en/θ", "s"}, {"en/ð", "z"}, {"en/s", "s"}, {"en/z", "z"}, {"en/ʃ", "ʃ"}, {"en/ʒ", "ʒ"}, {"en/h", "x"},
	{"en/m", "m"}, {"en/n", "n"}, {"en/ŋ", "n"}, {"en/l", "l"}, {"en/ɹ", "r"}, {"en/w", "w"}, {"en/j", "j"},
	{"en/tʃ", "t͡ʃ"}, {"en/dʒ", "d͡ʒ"},
	{"en/ɑ", "ɑ"}, {"en/æ", "ɛ"}, {"en/ʌ", "ɑ"}, {"en/ə", "ɛ"}, {"en/ɔ", "ɔ"}, {"en/aʊ", "ɑ"}, {"en/aɪ", "ɑ"}, {"en/ɛ", "ɛ"},
	{"en/ɝ", "ɛ"}, {"en/ɚ", "ɛ"}, {"en/eɪ", "ɛ"}, {"en/ɪ", "ɪ"}, {"en/i", "i"}, {"en/oʊ", "ɔ"}, {"en/ɔɪ", "ɔ"}, {"en/ʊ", "u"}, {"en/u", "u"},
}

// The CMU Pronouncing Dictionary, a line per word: "water W AO1 T ER0". See data/LICENSE.
//
//go:embed data/cmudict.dict
var cmudict string

var (
	enSound = map[string]string{"P": "p", "B": "b", "T": "t", "D": "d", "K": "k", "G": "g", "F": "f", "V": "v", "TH": "θ", "DH": "ð",
		"S": "s", "Z": "z", "SH": "ʃ", "ZH": "ʒ", "HH": "h", "M": "m", "N": "n", "NG": "ŋ", "L": "l", "R": "ɹ", "W": "w", "Y": "j",
		"CH": "tʃ", "JH": "dʒ", "DX": "ɾ", "AA": "ɑ", "AE": "æ", "AH": "ʌ", "AO": "ɔ", "AW": "aʊ", "AY": "aɪ", "EH": "ɛ", "ER": "ɝ",
		"EY": "eɪ", "IH": "ɪ", "IY": "i", "OW": "oʊ", "OY": "ɔɪ", "UH": "ʊ", "UW": "u"}

	// How small words sound inside a phrase. At its end they keep the full form of the dictionary.
	enWeak = map[string]string{"a": "AH0", "an": "AH0 N", "the": "DH AH0", "to": "T AH0", "and": "AH0 N D", "of": "AH0 V", "for": "F ER0",
		"or": "ER0", "at": "AH0 T", "as": "AH0 Z", "from": "F R AH0 M", "than": "DH AH0 N", "that": "DH AE0 T", "was": "W AH0 Z",
		"were": "W ER0", "are": "ER0", "is": "IH0 Z", "am": "AE0 M", "be": "B IY0", "been": "B IH0 N", "but": "B AH0 T", "can": "K AH0 N",
		"could": "K UH0 D", "would": "W UH0 D", "should": "SH UH0 D", "will": "W IH0 L", "do": "D UW0", "does": "D AH0 Z", "has": "HH AE0 Z",
		"had": "HH AE0 D", "have": "HH AE0 V", "you": "Y UW0", "your": "Y ER0", "he": "HH IY0", "him": "HH IH0 M", "his": "HH IH0 Z",
		"her": "HH ER0", "she": "SH IY0", "we": "W IY0", "us": "AH0 S", "them": "DH EH0 M", "they": "DH EY0", "it": "IH0 T", "its": "IH0 T S",
		"i": "AY0", "me": "M IY0", "my": "M AY0", "in": "IH0 N", "on": "AO0 N", "if": "IH0 F", "with": "W IH0 DH", "so": "S OW0", "i'm": "AY0 M"}

	// Words that the dictionary lacks or lists first in a reading that is rarely meant.
	enOwn = map[string]string{"grimoire": "G R IH0 M W AA1 R", "frieren": "F R IY1 R AH0 N", "linux": "L IH1 N AH0 K S", "github": "G IH1 T HH AH2 B",
		"wifi": "W AY1 F AY2", "app": "AE1 P", "apps": "AE1 P S", "url": "Y UW2 AA2 R EH1 L", "json": "JH EY1 S AH0 N", "sudo": "S UW1 D UW0",
		"online": "AO2 N L AY1 N", "email": "IY1 M EY2 L", "ok": "OW2 K EY1", "gonna": "G AH1 N AH0"}

	enLetters = strings.Split("EY1|B IY1|S IY1|D IY1|IY1|EH1 F|JH IY1|EY1 CH|AY1|JH EY1|K EY1|EH1 L|EH1 M|EH1 N|OW1|P IY1|K Y UW1|AA1 R|EH1 S|T IY1|"+
		"Y UW1|V IY1|D AH1 B AH0 L Y UW0|EH1 K S|W AY1|Z IY1", "|")

	// Spelling to sound for the words that nothing else explains: the longest part that fits wins.
	enSpell = map[string]string{"tion": "SH AH N", "sion": "ZH AH N", "ture": "CH ER", "ough": "AO", "augh": "AO", "eigh": "EY", "igh": "AY",
		"tch": "CH", "dge": "JH", "sch": "S K", "ch": "CH", "sh": "SH", "th": "TH", "ph": "F", "wh": "W", "ck": "K", "ng": "NG", "qu": "K W",
		"kn": "N", "wr": "R", "ee": "IY", "ea": "IY", "oo": "UW", "ou": "AW", "ow": "OW", "oa": "OW", "ai": "EY", "ay": "EY", "ei": "IY",
		"ey": "IY", "ie": "IY", "oi": "OY", "oy": "OY", "au": "AO", "aw": "AO", "ew": "UW", "ue": "UW", "ar": "AA R", "er": "ER", "ir": "ER",
		"ur": "ER", "or": "AO R", "ce": "S", "ci": "S IH", "cy": "S IY", "ge": "JH", "a": "AE", "b": "B", "c": "K", "d": "D", "e": "EH", "f": "F",
		"g": "G", "h": "HH", "i": "IH", "j": "JH", "k": "K", "l": "L", "m": "M", "n": "N", "o": "AA", "p": "P", "q": "K", "r": "R", "s": "S",
		"t": "T", "u": "AH", "v": "V", "w": "W", "x": "K S", "y": "IY", "z": "Z"}
	enLong = map[byte]string{'a': "EY", 'e': "IY", 'i': "AY", 'o': "OW", 'u': "UW", 'y': "AY"}

	enSilentE = regexp.MustCompile(`^(.*)([aeiouy])([bcdfgklmnprstvz])e$`)
	enToken   = regexp.MustCompile(`[A-Za-z]+(?:'[A-Za-z]+)*'?|[` + regexp.QuoteMeta(punctuation) + `]`)
)

func enVowel(p string) bool { return strings.Contains("AEIOU", p[:1]) }

func enLookup(w string) []string {
	if own, ok := enOwn[w]; ok {
		return strings.Fields(own)
	}
	i := strings.Index(cmudict, "\n"+w+" ")
	if i < 0 {
		return nil
	}
	line := cmudict[i+len(w)+2:]
	line = line[:strings.IndexByte(line, '\n')]
	line, _, _ = strings.Cut(line, "#")
	return strings.Fields(line)
}

// enEnding adds the plural or possessive s, or the d of the past.
func enEnding(p []string, end string) []string {
	last := strings.TrimRight(p[len(p)-1], "012")
	hard := strings.Contains(" P T K F TH S SH CH ", " "+last+" ")
	out := append([]string{}, p...)
	switch {
	case end == "s" && strings.Contains(" S Z SH ZH CH JH ", " "+last+" "):
		return append(out, "IH0", "Z")
	case end == "s" && hard:
		return append(out, "S")
	case end == "s":
		return append(out, "Z")
	case last == "T" || last == "D":
		return append(out, "IH0", "D")
	case hard:
		return append(out, "T")
	}
	return append(out, "D")
}

func enWord(w string) []string {
	if p := enLookup(w); p != nil {
		return p
	}
	if s, ok := strings.CutSuffix(w, "'"); ok {
		return enWord(s)
	}
	if s, ok := strings.CutSuffix(w, "'s"); ok && s != "" {
		return enEnding(enWord(s), "s")
	}
	for _, x := range [][2]string{{"es", "e"}, {"s", ""}, {"ed", "e"}, {"ed", ""}, {"ing", ""}, {"ing", "e"}, {"ly", ""}, {"er", ""}, {"er", "e"}, {"ness", ""}, {"less", ""}} {
		stem, ok := strings.CutSuffix(w, x[0])
		if !ok || len(stem) < 3 {
			continue
		}
		p := enLookup(stem + x[1])
		if n := len(stem); p == nil && x[1] == "" && stem[n-1] == stem[n-2] {
			p = enLookup(stem[:n-1]) // debugged
		}
		if p == nil {
			continue
		}
		switch x[0] {
		case "es", "s":
			return enEnding(p, "s")
		case "ed":
			return enEnding(p, "d")
		}
		add := map[string]string{"ing": "IH0 NG", "ly": "L IY0", "er": "ER0", "ness": "N AH0 S", "less": "L AH0 S"}[x[0]]
		return append(append([]string{}, p...), strings.Fields(add)...)
	}
	for i := len(w) - 3; i >= 3; i-- { // a compound, stressed on its first part
		if a, b := enLookup(w[:i]), enLookup(w[i:]); a != nil && b != nil {
			out := append([]string{}, a...)
			for _, p := range b {
				out = append(out, strings.Replace(p, "1", "2", 1))
			}
			return out
		}
	}
	w = strings.ReplaceAll(w, "'", "")
	if stem, ok := strings.CutSuffix(w, "ed"); ok && len(stem) > 2 {
		return enEnding(enGuess(stem), "d")
	}
	return enGuess(w)
}

func enGuess(w string) (out []string) {
	tail := ""
	if m := enSilentE.FindStringSubmatch(w); m != nil && !strings.HasSuffix(m[1], m[2]) {
		tail = enLong[m[2][0]] + " " + map[string]string{"c": "S", "g": "JH"}[m[3]]
		if m[3] != "c" && m[3] != "g" {
			tail += enSpell[m[3]]
		}
		w = m[1]
	}
	for i := 0; i < len(w); {
		n := min(4, len(w)-i)
		for ; n > 1 && enSpell[w[i:i+n]] == ""; n-- {
		}
		if i > 0 && n == 1 && w[i] == w[i-1] && !strings.Contains("aeiou", w[i:i+1]) {
			i++ // a doubled consonant is one sound
			continue
		}
		out = append(out, strings.Fields(enSpell[w[i:i+n]])...)
		i += n
	}
	out = append(out, strings.Fields(tail)...)
	mark := "1"
	for i, p := range out {
		if enVowel(p) {
			out[i], mark = p+mark, "0"
		}
	}
	return out
}

// English gives the notes of a text, or nil if there is nothing to say in it.
func English(text string) []Note {
	type word struct {
		text   string
		phones []string
		mark   string
	}
	var words []word
	for _, t := range enToken.FindAllString(expandEnglish(text), -1) {
		low := strings.ToLower(t)
		switch {
		case strings.Contains(punctuation, t):
			words = append(words, word{mark: t})
		case len(t) > 1 && len(t) <= 5 && t == strings.ToUpper(t) && enLookup(low) == nil:
			var p []string
			for _, c := range low {
				if c >= 'a' && c <= 'z' {
					p = append(p, strings.Fields(enLetters[c-'a'])...)
				}
			}
			words = append(words, word{text: low, phones: p})
		default:
			words = append(words, word{text: low, phones: enWord(low)})
		}
	}

	notes, spoken := []Note{{Symbol: Start}}, false
	for i, w := range words {
		if w.mark != "" {
			if notes[len(notes)-1].Symbol != w.mark {
				notes = append(notes, Note{Symbol: w.mark})
			}
			continue
		}
		if len(w.phones) == 0 {
			continue
		}
		var next []string
		if i+1 < len(words) {
			next = words[i+1].phones
		}
		p := w.phones
		if weak, ok := enWeak[w.text]; ok && len(next) > 0 {
			p = strings.Fields(weak)
			if enVowel(next[0]) && w.text == "the" {
				p = []string{"DH", "IY0"}
			} else if enVowel(next[0]) && w.text == "to" {
				p = []string{"T", "UW0"}
			}
		}
		if strings.HasPrefix(notes[len(notes)-1].Symbol, "en/") {
			notes = append(notes, Note{Symbol: Gap})
		}
		for j, s := range p {
			name, stress := strings.TrimRight(s, "012"), 0
			if strings.HasSuffix(s, "1") {
				stress = 1
			}
			// Between vowels and before an unstressed one t and d are a tap: water, body.
			if (name == "T" || name == "D") && j > 0 && j+1 < len(p) && strings.HasSuffix(p[j+1], "0") && (enVowel(p[j-1]) || p[j-1] == "R") {
				name = "DX"
			}
			symbol := enSound[name]
			if strings.HasSuffix(s, "0") {
				switch name {
				case "AH":
					symbol = "ə"
				case "ER":
					symbol = "ɚ"
				}
			}
			notes = append(notes, Note{Symbol: "en/" + symbol, Stress: stress})
		}
		spoken = true
	}
	if !spoken {
		return nil
	}
	return append(notes, Note{Symbol: End})
}
