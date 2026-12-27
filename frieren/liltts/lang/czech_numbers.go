package lang

import (
	"regexp"
	"strconv"
	"strings"
)

var (
	csOnes = strings.Fields("nula jedna dva tři čtyři pět šest sedm osm devět deset jedenáct dvanáct třináct čtrnáct patnáct šestnáct sedmnáct osmnáct devatenáct")
	csTens = strings.Fields("_ _ dvacet třicet čtyřicet padesát šedesát sedmdesát osmdesát devadesát")
	csHund = strings.Fields("_ sto dvěstě třista čtyřista pětset šestset sedmset osmset devětset")

	groupedRE = regexp.MustCompile(`(\d)[ \x{00a0}](\d{3})\b`)
	numberRE  = regexp.MustCompile(`\d+(?:,\d+)?`)
)

func csNumber(n int) string {
	switch {
	case n < 20:
		return csOnes[n]
	case n < 100:
		return join(csTens[n/10], n%10)
	case n < 1000:
		return join(csHund[n/100], n%100)
	case n < 1000000:
		return join(csCount(n/1000, "tisíc", "tisíce", "tisíc"), n%1000)
	default:
		return join(csCount(n/1000000, "milion", "miliony", "milionů"), n%1000000)
	}
}

func join(s string, rest int) string {
	if rest == 0 {
		return s
	}
	return s + " " + csNumber(rest)
}

func csCount(n int, one, few, many string) string {
	switch {
	case n == 1:
		return one
	case n < 5:
		return csNumber(n) + " " + few
	}
	return csNumber(n) + " " + many
}

// readCzechNumbers writes numbers as words, in the basic form: Czech endings after a preposition are not guessed.
func readCzechNumbers(s string) string {
	for groupedRE.MatchString(s) {
		s = groupedRE.ReplaceAllString(s, "$1$2")
	}
	s = strings.NewReplacer("%", " procent", "&", " a ", "+", " plus ", "°c", " stupňů").Replace(s)
	return numberRE.ReplaceAllStringFunc(s, func(m string) string {
		whole, part, decimal := strings.Cut(m, ",")
		digits := func(d string) string {
			if n, err := strconv.Atoi(d); err == nil && len(d) <= 9 && (d == "0" || d[0] != '0') {
				return csNumber(n)
			}
			var w []string
			for _, c := range d {
				w = append(w, csOnes[c-'0'])
			}
			return strings.Join(w, " ")
		}
		if !decimal {
			return digits(whole)
		}
		return digits(whole) + " celá " + digits(part)
	})
}
