package fileops

import (
	"cmp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Natural compares names so that "file 9" comes before "file 10".
func Natural(a, b string) int {
	for a != "" && b != "" {
		if digit(a[0]) && digit(b[0]) {
			na, nb := number(a), number(b)
			ta, tb := strings.TrimLeft(a[:na], "0"), strings.TrimLeft(b[:nb], "0")
			if c := cmp.Or(cmp.Compare(len(ta), len(tb)), cmp.Compare(ta, tb)); c != 0 {
				return c
			}
			if na != nb { // 01 and 1
				return cmp.Compare(na, nb)
			}
			a, b = a[na:], b[nb:]
			continue
		}
		ra, sa := utf8.DecodeRuneInString(a)
		rb, sb := utf8.DecodeRuneInString(b)
		if ra != rb {
			return cmp.Or(cmp.Compare(weight(ra), weight(rb)), cmp.Compare(ra, rb))
		}
		a, b = a[sa:], b[sb:]
	}
	return cmp.Compare(len(a), len(b))
}

func digit(c byte) bool { return c >= '0' && c <= '9' }

func number(s string) (n int) {
	for n < len(s) && digit(s[n]) {
		n++
	}
	return n
}

// weight sorts signs before digits before letters, and the Ukrainian letters into their alphabet.
func weight(r rune) int {
	const base = 1 << 10
	switch r {
	case 'ґ':
		return base + int('г')*4 + 1
	case 'є':
		return base + int('е')*4 + 1
	case 'і':
		return base + int('и')*4 + 1
	case 'ї':
		return base + int('и')*4 + 2
	}
	switch {
	case unicode.IsLetter(r):
		return base + int(r)*4
	case unicode.IsDigit(r):
		return 512 + int(r)%16
	}
	return int(min(r, 511))
}
