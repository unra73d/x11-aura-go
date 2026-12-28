package lang

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	enOnes = strings.Fields("zero one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen seventeen eighteen nineteen")
	enTens = strings.Fields("_ _ twenty thirty forty fifty sixty seventy eighty ninety")
	enNth  = map[string]string{"one": "first", "two": "second", "three": "third", "five": "fifth", "eight": "eighth", "nine": "ninth", "twelve": "twelfth"}
	enWide = []struct {
		size int
		name string
	}{{1000000000, "billion"}, {1000000, "million"}, {1000, "thousand"}, {100, "hundred"}}

	enPlain = strings.NewReplacer("’", "'", "‘", "'", "“", "\"", "”", "\"", "...", "…", " - ", " — ", " – ", " — ", "&", " and ", "+", " plus ",
		"=", " equals ", "@", " at ", "é", "e", "è", "e", "ê", "e", "ë", "e", "á", "a", "à", "a", "ç", "c", "ï", "i", "í", "i", "ó", "o", "ö", "o",
		"ô", "o", "ú", "u", "ü", "u", "ñ", "n")
	enShort = regexp.MustCompile(`\b(Mr|Mrs|Ms|Dr|St|vs|etc|e\.g|i\.e)\.`)
	enFull  = map[string]string{"Mr": "mister", "Mrs": "missus", "Ms": "miss", "Dr": "doctor", "St": "saint", "vs": "versus",
		"etc": "et cetera", "e.g": "for example", "i.e": "that is"}
	enCamel   = regexp.MustCompile(`([a-z])([A-Z])`)
	enComma   = regexp.MustCompile(`(\d),(\d{3})\b`)
	enMoney   = regexp.MustCompile(`([$€£])(\d+)(?:\.(\d\d))?\b`)
	enAfter   = regexp.MustCompile(`(\d+(?:\.\d\d)?) ?([€£])`)
	enClock   = regexp.MustCompile(`\b([01]?\d|2[0-3]):([0-5]\d)\b`)
	enOrdinal = regexp.MustCompile(`\b(\d+)(?:st|nd|rd|th)\b`)
	enYear    = regexp.MustCompile(`\b(1[1-9]|20)(\d\d)\b`)
	enNumber  = regexp.MustCompile(`(-?)(\d+)(?:\.(\d+))?(%?)`)
	enCoin    = map[string]string{"$": "dollar", "€": "euro", "£": "pound"}
)

func enSay(n int) string {
	if n < 20 {
		return enOnes[n]
	}
	if n < 100 {
		if n%10 == 0 {
			return enTens[n/10]
		}
		return enTens[n/10] + " " + enOnes[n%10]
	}
	for _, w := range enWide {
		if n >= w.size {
			s := enSay(n/w.size) + " " + w.name
			if n%w.size == 0 {
				return s
			}
			return s + " " + enSay(n%w.size)
		}
	}
	return ""
}

func enDigits(s string) string {
	var out []string
	for _, c := range s {
		out = append(out, enOnes[c-'0'])
	}
	return strings.Join(out, " ")
}

// enCount says a whole number; one that is too long to be a quantity is read digit by digit.
func enCount(s string) string {
	n, err := strconv.Atoi(s)
	if err != nil || len(s) > 12 || len(s) > 1 && s[0] == '0' {
		return enDigits(s)
	}
	return enSay(n)
}

func enMany(n, name string) string {
	if n != "1" {
		name += "s"
	}
	return enCount(n) + " " + name
}

func expandEnglish(text string) string {
	each := func(re *regexp.Regexp, say func(m []string) string) {
		text = re.ReplaceAllStringFunc(text, func(s string) string { return " " + say(re.FindStringSubmatch(s)) + " " })
	}
	text = enPlain.Replace(text)
	each(enShort, func(m []string) string { return enFull[m[1]] })
	text = enCamel.ReplaceAllString(text, "$1 $2")
	for enComma.MatchString(text) {
		text = enComma.ReplaceAllString(text, "$1$2")
	}
	text = enAfter.ReplaceAllString(text, "$2$1")
	each(enMoney, func(m []string) string {
		s := enMany(m[2], enCoin[m[1]])
		if m[3] != "" && m[3] != "00" {
			s += " " + enCount(strings.TrimPrefix(m[3], "0"))
		}
		return s
	})
	each(enClock, func(m []string) string {
		h := enCount(strings.TrimPrefix(m[1], "0"))
		switch {
		case m[1] == "0" || m[1] == "00":
			h = "zero"
		}
		switch {
		case m[2] == "00":
			return h + " o'clock"
		case m[2][0] == '0':
			return h + " oh " + enCount(m[2][1:])
		}
		return h + " " + enCount(m[2])
	})
	each(enOrdinal, func(m []string) string {
		w := strings.Fields(enCount(m[1]))
		last := w[len(w)-1]
		switch nth := enNth[last]; {
		case nth != "":
			last = nth
		case strings.HasSuffix(last, "y"):
			last = strings.TrimSuffix(last, "y") + "ieth"
		default:
			last += "th"
		}
		w[len(w)-1] = last
		return strings.Join(w, " ")
	})
	each(enYear, func(m []string) string {
		if m[1] == "20" && m[2][0] == '0' {
			return enCount(m[1] + m[2])
		}
		switch {
		case m[2] == "00":
			return enCount(m[1]) + " hundred"
		case m[2][0] == '0':
			return enCount(m[1]) + " oh " + enCount(m[2][1:])
		}
		return enCount(m[1]) + " " + enCount(m[2])
	})
	each(enNumber, func(m []string) string {
		s := enCount(m[2])
		if m[3] != "" {
			s += " point " + enDigits(m[3])
		}
		if m[1] != "" {
			s = "minus " + s
		}
		if m[4] != "" {
			s += " percent"
		}
		return s
	})
	return text
}
