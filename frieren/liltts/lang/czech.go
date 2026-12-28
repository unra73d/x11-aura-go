package lang

import (
	"strings"
	"unicode"
)

// CzechSounds is the inventory in a frozen order: trained tables are indexed by it.
var CzechSounds = []Sound{
	{"cs/p", "p"}, {"cs/b", "b"}, {"cs/t", "t"}, {"cs/d", "d"}, {"cs/ť", "tʲ"}, {"cs/ď", "dʲ"}, {"cs/k", "k"}, {"cs/g", "ɡ"},
	{"cs/f", "f"}, {"cs/v", "ʋ"}, {"cs/s", "s"}, {"cs/z", "z"}, {"cs/š", "ʃ"}, {"cs/ž", "ʒ"}, {"cs/ch", "x"}, {"cs/h", "ɦ"},
	{"cs/m", "m"}, {"cs/n", "n"}, {"cs/ň", "nʲ"}, {"cs/ŋ", "n"}, {"cs/l", "l"}, {"cs/r", "r"}, {"cs/ř", "ʒ"}, {"cs/ř̥", "ʃ"},
	{"cs/c", "t͡s"}, {"cs/dz", "d͡z"}, {"cs/č", "t͡ʃ"}, {"cs/dž", "d͡ʒ"}, {"cs/j", "j"}, {"cs/u̯", "u̯"},
	{"cs/a", "ɑ"}, {"cs/e", "ɛ"}, {"cs/i", "ɪ"}, {"cs/o", "ɔ"}, {"cs/u", "u"},
	{"cs/á", "ɑ"}, {"cs/é", "ɛ"}, {"cs/í", "i"}, {"cs/ó", "ɔ"}, {"cs/ú", "u"},
}

var (
	csVowel = map[rune]string{'a': "a", 'á': "á", 'e': "e", 'é': "é", 'ě': "e", 'i': "i", 'y': "i", 'í': "í", 'ý': "í", 'o': "o", 'ó': "ó", 'u': "u", 'ú': "ú", 'ů': "ú",
		'ä': "e", 'ö': "e", 'ü': "i"}
	csSoft = map[rune]string{'d': "ď", 't': "ť", 'n': "ň"}
	csMute = map[string]string{"b": "p", "d": "t", "ď": "ť", "g": "k", "z": "s", "ž": "š", "v": "f", "h": "ch", "dz": "c", "dž": "č", "ř": "ř̥"}
	csLoud = map[string]string{"p": "b", "t": "d", "ť": "ď", "k": "g", "s": "z", "š": "ž", "ch": "h", "c": "dz", "č": "dž"}

	// Spoken as one word with the next one, and stressed there.
	csPreposition = set("do na za po pro od pod nad u o před bez ze ve se ke ku k s v z při ode přede nade pode beze")
	// Never stressed.
	csClitic = set("se si je jsem jsi jsme jste jsou by bych bys bychom byste mi mě ti tě mu ho ji jí nás vás nám vám jim je a i že")
	// In these parts of foreign words d, t and n stay hard before i, but not after them: tradi-ční.
	csHard = strings.Fields("polit techni pandemi epidemi medicin tradi audi radi studi kandid diskus direkt distri digit dimen diplom " +
		"disciplín institu konstitu investi statisti matemati automati temati prakti kriti kriteri unik uni ministr administr finan " +
		"organiz termin tiktok titul antibi anti situa inici defini koordin medi kredit certifi identi demokrati aktiv motiv objektiv " +
		"alternativ negativ pozitiv legislativ iniciativ kvalit kvantit univerz maksim minim klinik")
	// Here two vowels meet at the border of a prefix and are not a diphthong.
	csSplit = strings.Fields("použ pouč pouk poukáz pouvaž douč douprav nau zau neu")
	csJoin  = strings.Fields("neutr neur nautic zauzl")
)

func set(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

func begins(s string, parts []string) bool {
	for _, p := range parts {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

func isCzechVowel(s string) bool { return strings.Contains("aáeéiíoóuú", s) }

// spellCzech gives the sounds of one written word, before its neighbours change them.
func spellCzech(w string) (out []string) {
	split := begins(w, csSplit) && !begins(w, csJoin)
	if strings.HasPrefix(w, "js") {
		w = w[1:] // jsem, jsi: the j is silent in speech
	}
	r := []rune(strings.NewReplacer("x", "ks", "qu", "kv", "q", "kv", "w", "v", "ß", "s", "ł", "l", "ľ", "l", "ĺ", "l", "ŕ", "r", "ô", "o").Replace(w))
	hard := make([]bool, len(r))
	for _, part := range csHard {
		for at, word := 0, string(r); ; {
			i := strings.Index(word[at:], part)
			if i < 0 {
				break
			}
			from := len([]rune(word[:at+i]))
			for j := range []rune(part) {
				hard[from+j] = true
			}
			at += i + len(part)
		}
	}
	seen := 0 // vowels so far
	for i := 0; i < len(r); i++ {
		c := r[i]
		var next rune
		if i+1 < len(r) {
			next = r[i+1]
		}
		if v, ok := csVowel[c]; ok {
			seen++
			if c == 'ě' && len(out) > 0 {
				switch out[len(out)-1] {
				case "b", "p", "v", "f":
					out = append(out, "j")
				case "m":
					out = append(out, "ň")
				}
			}
			out = append(out, v)
			if next == 'u' && (c == 'o' || c == 'a' || c == 'e') && !(split && seen == 1) {
				out = append(out, "u̯")
				i++
			}
			// a glide between i and another vowel: Maria, historie
			if v == "i" && c == 'i' && next != 0 && strings.ContainsRune("aeouáéóůú", next) {
				out = append(out, "j")
			}
			continue
		}
		switch {
		case c == 'c' && next == 'h':
			out = append(out, "ch")
			i++
		case c == 'd' && (next == 'ž' || next == 'z') && !strings.HasPrefix(w, "odz") && !strings.HasPrefix(w, "podz") && !strings.HasPrefix(w, "nadz"):
			out = append(out, "d"+string(next))
			i++
		case csSoft[c] != "" && (next == 'ě' || !(hard[i] && (hard[i+1] || next == 'i')) && (next == 'i' || next == 'í')):
			out = append(out, csSoft[c])
		case strings.ContainsRune("bcčdďfghjklmnňprřsštťvzž", c):
			out = append(out, string(c))
		}
	}
	return
}

// agree makes neighbouring consonants agree in voice, as in Czech speech, and drops doubled ones.
func agree(s []string) []string {
	for i := len(s) - 1; i >= 0; i-- {
		if i+1 == len(s) {
			if m, ok := csMute[s[i]]; ok {
				s[i] = m
			}
			continue
		}
		next := s[i+1]
		_, voiced := csMute[next]
		_, voiceless := csLoud[next]
		switch {
		case voiced && next != "v" && next != "ř":
			if v, ok := csLoud[s[i]]; ok {
				s[i] = v
			}
		case voiceless || next == "f" || next == "ř̥":
			if m, ok := csMute[s[i]]; ok {
				s[i] = m
			}
		}
	}
	out := s[:0]
	for i, p := range s {
		if p == "n" && i+1 < len(s) && (s[i+1] == "k" || s[i+1] == "g") {
			p = "ŋ"
		}
		if n := len(out); n > 0 {
			_, voiceless := csLoud[out[n-1]]
			if p == "ř" && (voiceless || out[n-1] == "f") {
				p = "ř̥"
			}
			if p == out[n-1] && !isCzechVowel(p) {
				continue
			}
		}
		out = append(out, p)
	}
	return out
}

// Czech returns the symbols of a text, or nil when there is nothing to pronounce.
func Czech(text string) []Note {
	notes := []Note{{Start, 0}}
	var group []string
	stress := true
	flush := func() {
		if len(group) == 0 {
			return
		}
		if last := notes[len(notes)-1].Symbol; strings.HasPrefix(last, "cs/") {
			notes = append(notes, Note{Gap, 0})
		}
		for _, p := range agree(group) {
			n := Note{"cs/" + p, 0}
			if stress && isCzechVowel(p) {
				n.Stress, stress = 2, false
			}
			notes = append(notes, n)
		}
		group = nil
	}
	tokens := tokens(readCzechNumbers(strings.ToLower(text)))
	said := false
	for i, t := range tokens {
		if r := []rune(t)[0]; !unicode.IsLetter(r) {
			flush()
			if notes[len(notes)-1].Symbol != t {
				notes = append(notes, Note{t, 0})
			}
			continue
		}
		if len(group) == 0 {
			stress = !csClitic[t] || csPreposition[t] && i+1 < len(tokens) && t != "se"
		}
		s := spellCzech(t)
		if len(s) == 0 {
			continue
		}
		said = true
		group = append(group, s...)
		// "se" is far more often the pronoun than the preposition.
		if csPreposition[t] && t != "se" && i+1 < len(tokens) && unicode.IsLetter([]rune(tokens[i+1])[0]) {
			continue
		}
		flush()
	}
	flush()
	if !said {
		return nil
	}
	return append(notes, Note{End, 0})
}

// tokens cuts a text into words and punctuation marks of the model.
func tokens(text string) (out []string) {
	text = strings.NewReplacer("...", "…", "„", "\"", "“", "\"", "”", "\"", "«", "\"", "»", "\"", "‚", "'", "‘", "'", "’", "'", " - ", " — ", " – ", " — ").Replace(text)
	word := ""
	end := func() {
		if word != "" {
			out = append(out, word)
			word = ""
		}
	}
	for _, r := range text {
		if unicode.IsLetter(r) {
			word += string(r)
			continue
		}
		end()
		if strings.ContainsRune(punctuation, r) {
			out = append(out, string(r))
		}
	}
	end()
	return
}
