package main

// The Ukrainian front end of liltts: text to symbols. A port of uk-frontend.js
// from https://github.com/skypro1111/liltts (Apache-2.0, see NOTICE). It must
// give exactly what the original gives, since the model was trained on that.

import (
	_ "embed"
	"encoding/binary"
	"encoding/json"
	"errors"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/dlclark/regexp2"
	"golang.org/x/text/unicode/norm"
)

type pair [2]string

type cased struct { // a gender and the forms for 1, 2-4 and 5+
	gender string
	forms  [3]string
}

func (c *cased) UnmarshalJSON(b []byte) error { return json.Unmarshal(b, &[]any{&c.gender, &c.forms}) }

//go:embed rules.json
var rulesJSON []byte

var rules = func() (r struct {
	Specials, Punctuation, Consonants, Vowels, Clitics   []string
	Letters, VowelLetters, Iotated, ConsonantLetters     string
	Quotes, Latin, LatinPairs, LatinNames, CyrillicNames map[string]string
	Abbreviations, Orthographic, Voicing                 []pair
	Chars                                                [][]pair
	Units                                                map[string]cased
	OrdinalEndings                                       map[string]pair
	Hard, Soft, YearCases                                map[string]string
	Palatalizable, VoicedObstruent, Vowel                string
	Numbers                                              struct {
		Zero                                             string
		Ones, OnesFeminine, Tens, Twenties, Hundreds     map[int]string
		Thousands                                        map[int][3]string
		OnesOrdinals, TwentiesOrdinals, HundredsOrdinals map[int]pair
		PrefixesOrdinal                                  map[int]string
	}
}) {
	if err := json.Unmarshal(rulesJSON, &r); err != nil {
		panic(err)
	}
	return
}()

const stressMark = "ˈ"

var (
	symbols  = slices.Concat(rules.Specials, rules.Punctuation, rules.Consonants, rules.Vowels)
	symbolID = func() map[string]int64 {
		m := map[string]int64{}
		for i, s := range symbols {
			m[s] = int64(i)
		}
		return m
	}()
	isPhone = setOf(rules.Consonants, rules.Vowels)
	isVowel = setOf(rules.Vowels)
	isPunct = setOf(rules.Punctuation)
	clitics = setOf(rules.Clitics)
)

func setOf(lists ...[]string) map[string]bool {
	m := map[string]bool{}
	for _, l := range lists {
		for _, s := range l {
			m[s] = true
		}
	}
	return m
}

// Character classes as Python has them.
const (
	cW = `\p{L}\p{N}_`
	cD = `\p{Nd}`
	cS = `[\t-\r\x1c-\x1f \x85\xa0\u1680\u2000-\u200a\u2028\u2029\u202f\u205f\u3000]`
)

func re(s string) *regexp2.Regexp  { return regexp2.MustCompile(s, regexp2.None) }
func reI(s string) *regexp2.Regexp { return regexp2.MustCompile(s, regexp2.IgnoreCase) }

func sub(r *regexp2.Regexp, s, to string) string {
	out, err := r.Replace(s, to, -1, -1)
	if err != nil {
		panic(err)
	}
	return out
}

func subFunc(r *regexp2.Regexp, s string, f func(m regexp2.Match) string) string {
	out, err := r.ReplaceFunc(s, f, -1, -1)
	if err != nil {
		panic(err)
	}
	return out
}

func isSpace(r rune) bool { return unicode.IsSpace(r) || r >= 0x1c && r <= 0x1f }

// --- numbers ---

var errNumeral = errors.New("no numeral")

// digits turns the digits of any script into plain ones, without leading zeros.
func digits(s string) string {
	var b strings.Builder
	for _, r := range s {
		zero := r
		for unicode.Is(unicode.Nd, zero-1) {
			zero--
		}
		if r >= '0' && r <= '9' {
			zero = '0'
		}
		b.WriteRune('0' + (r-zero)%10)
	}
	if t := strings.TrimLeft(b.String(), "0"); t != "" {
		return t
	}
	return "0"
}

func triples(n string) (parts []int) {
	for len(n) > 0 {
		size := (len(n)-1)%3 + 1
		v := 0
		for _, c := range n[:size] {
			v = v*10 + int(c-'0')
		}
		parts, n = append(parts, v), n[size:]
	}
	return
}

func plural(n int) int {
	switch {
	case n%100 >= 10 && n%100 <= 20, n%10 == 0, n%10 >= 5:
		return 2
	case n%10 == 1:
		return 0
	}
	return 1
}

func intWords(parts []int, feminine bool) (string, error) {
	n := &rules.Numbers
	var words []string
	for k, x := range parts {
		i := len(parts) - 1 - k
		if x == 0 {
			continue
		}
		n1, n2, n3 := x%10, x/10%10, x/100
		if n3 > 0 {
			words = append(words, n.Hundreds[n3])
		}
		if n2 > 1 {
			words = append(words, n.Twenties[n2])
		}
		if n2 == 1 {
			words = append(words, n.Tens[n1])
		} else if n1 > 0 {
			if i == 1 || feminine && i == 0 {
				words = append(words, n.OnesFeminine[n1])
			} else {
				words = append(words, n.Ones[n1])
			}
		}
		if i > 0 {
			forms, ok := n.Thousands[i]
			if !ok {
				return "", errNumeral
			}
			words = append(words, forms[plural(x)])
		}
	}
	if words == nil {
		return n.Zero, nil
	}
	return strings.Join(words, " "), nil
}

func ordinalWords(number string) (string, error) {
	n := &rules.Numbers
	parts, level := triples(number), 0
	for parts[len(parts)-1] == 0 {
		level++
		if parts = parts[:len(parts)-1]; len(parts) == 0 {
			return "", errNumeral
		}
	}
	last := parts[len(parts)-1]
	var words []string
	if len(parts) > 1 {
		head := append(slices.Clone(parts[:len(parts)-1]), make([]int, level+1)...)
		w, err := intWords(head, false)
		if err != nil {
			return "", err
		}
		words = append(words, w)
	}
	n1, n2, n3, two := last%10, last/10%10, last/100, last%100
	side := min(level, 1)
	if two == 0 {
		words = append(words, n.HundredsOrdinals[n3][side])
	} else if side == 0 || last != 1 { // "one thousandth" is just "thousandth"
		var tail []string
		switch {
		case two < 20:
			tail = []string{n.OnesOrdinals[two][side]}
		case n1 == 0:
			tail = []string{n.TwentiesOrdinals[n2][side]}
		case side == 0:
			tail = []string{n.Twenties[n2], n.OnesOrdinals[n1][0]}
		default:
			tail = []string{n.TwentiesOrdinals[n2][1], n.OnesOrdinals[n1][1]}
		}
		if side == 0 {
			if n3 > 0 {
				words = append(words, n.Hundreds[n3])
			}
			words = append(words, tail...)
		} else {
			words = append(words, n.HundredsOrdinals[n3][1]+strings.Join(tail, ""))
		}
	}
	out := strings.Join(words, " ")
	if last == 1 && level > 0 && out != "" {
		out += " "
	}
	if level > 0 {
		prefix, ok := n.PrefixesOrdinal[level]
		if !ok {
			return "", errNumeral
		}
		out += prefix
	}
	return out, nil
}

func ordinal(number, gramCase, gender string) (string, error) {
	s, err := ordinalWords(number)
	if err != nil {
		return "", err
	}
	words := strings.Fields(s)
	last := words[len(words)-1]
	var table map[string]string
	if strings.HasSuffix(last, "ій") {
		table = rules.Soft
	} else if strings.HasSuffix(last, "ий") {
		table = rules.Hard
	} else {
		return strings.Join(words, " "), nil
	}
	ending, ok := table[gramCase+" "+gender]
	if !ok {
		ending = table["nominative masculine"]
	}
	words[len(words)-1] = last[:len(last)-len("ий")] + ending
	return strings.Join(words, " "), nil
}

// spell reads what has no numeral digit by digit.
func spell(raw string) string {
	var words []string
	for _, r := range raw {
		w, _ := intWords(triples(digits(string(r))), false)
		words = append(words, w)
	}
	return strings.Join(words, " ")
}

func cardinalOf(raw, gender string) string {
	if s, err := intWords(triples(digits(raw)), gender == "feminine"); err == nil {
		return s
	}
	return spell(raw)
}

func ordinalOf(raw, gramCase, gender string) string {
	if s, err := ordinal(digits(raw), gramCase, gender); err == nil {
		return s
	}
	return spell(raw)
}

func unitForm(raw string) int {
	d := digits(raw)
	n := triples(d[max(0, len(d)-2):])[0]
	if n >= 11 && n <= 14 {
		return 2
	}
	return plural(n % 10)
}

// --- normalization ---

var (
	abbreviations = func() map[string]string {
		m := map[string]string{}
		for _, a := range rules.Abbreviations {
			m[a[0]] = a[1]
		}
		return m
	}()
	abbreviationRE = func() *regexp2.Regexp {
		var keys []string
		for _, a := range rules.Abbreviations {
			keys = append(keys, regexp.QuoteMeta(a[0]))
		}
		slices.SortStableFunc(keys, func(a, b string) int {
			return len([]rune(strings.ReplaceAll(b, `\`, ""))) - len([]rune(strings.ReplaceAll(a, `\`, "")))
		})
		return reI(`(?<![` + cW + `'])(` + strings.Join(keys, "|") + `)(?![` + cW + `])`)
	}()
	marksRE  = re("[\u0300-\u036f]")
	dotsRE   = re(`\.{3,}`)
	dashRE   = re(`-{2,}|` + cS + `-` + cS + `|^-` + cS)
	timeRE   = re(`(?<![` + cW + `])(` + cD + `{1,2}):(` + cD + `{2})(?![` + cW + `])`)
	yearRE   = re(`(?<![` + cW + `])(` + cD + `{1,4})` + cS + `+(рік|року|році|роком|рр?\.)(?![` + cW + `])`)
	numberRE = reI(`(?<whole>` + cD + `{1,3}(?:[ \xa0]` + cD + `{3})+|` + cD + `+)(?:[.,](?<fraction>` + cD + `+))?` +
		`(?:-(?<ending>[а-яіїєґ]{1,3})(?![` + cW + `]))?` + cS + `?(?<unit>%|\$|€|₴|°|грн(?![` + cW + `]))?`)
	latinRE       = re(`[A-Za-z]+`)
	wordRE        = re(`[А-Яа-яІіЇїЄєҐґˈ]+(?:'[А-Яа-яІіЇїЄєҐґˈ]+)*`)
	spaceBeforeRE = re(cS + `+([,.?!;:…)])`)
	spacesRE      = re(cS + `+`)
)

func yearWords(m regexp2.Match) string {
	word := m.GroupByNumber(2).String()
	gramCase, ok := rules.YearCases[word]
	if !ok {
		gramCase = "genitive"
	}
	if strings.HasSuffix(word, ".") {
		word = "року"
	}
	return " " + ordinalOf(m.GroupByNumber(1).String(), gramCase, "masculine") + " " + word
}

func timeWords(m regexp2.Match) string {
	minutes := m.GroupByNumber(2).String()
	said := "нуль нуль"
	if minutes != "00" {
		said = cardinalOf(minutes, "feminine")
	}
	return " " + cardinalOf(m.GroupByNumber(1).String(), "feminine") + " " + said + " "
}

func numberWords(m regexp2.Match) string {
	group := func(name string) string { return m.GroupByName(name).String() }
	whole := strings.NewReplacer(" ", "", "\u00a0", "").Replace(group("whole"))
	unit, known := rules.Units[strings.ToLower(group("unit"))]
	if ending := group("ending"); ending != "" {
		form, ok := rules.OrdinalEndings[strings.ToLower(ending)]
		if !ok {
			form = pair{"nominative", "masculine"}
		}
		return " " + ordinalOf(whole, form[0], form[1]) + " "
	}
	if fraction := group("fraction"); fraction != "" {
		text := cardinalOf(whole, "feminine") + " кома " + cardinalOf(fraction, "feminine")
		if known {
			text += " " + unit.forms[1]
		}
		return " " + text + " "
	}
	if known {
		return " " + cardinalOf(whole, unit.gender) + " " + unit.forms[unitForm(whole)] + " "
	}
	return " " + cardinalOf(whole, "") + " "
}

func latinWords(m regexp2.Match) string {
	word := m.String()
	lower := strings.ToLower(word)
	if word == strings.ToUpper(word) && len(word) <= 5 { // an acronym is spelled
		var names []string
		for _, c := range lower {
			names = append(names, rules.LatinNames[string(c)])
		}
		return strings.Join(names, " ")
	}
	out := ""
	for i := 0; i < len(lower); {
		if to, ok := rules.LatinPairs[lower[i:min(i+2, len(lower))]]; ok {
			out += to
			i += 2
		} else {
			out += rules.Latin[lower[i:i+1]]
			i++
		}
	}
	return out
}

func (d *lexicon) normalize(text string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(text) { // separates a combining acute from its vowel
		if to, ok := rules.Quotes[string(r)]; ok {
			b.WriteString(to)
		} else {
			b.WriteRune(r)
		}
	}
	text = norm.NFC.String(strings.ReplaceAll(b.String(), "\u0301", stressMark))
	text = sub(marksRE, text, "")
	text = sub(dotsRE, text, "…")
	text = sub(dashRE, text, "—")
	text = strings.NewReplacer("№", " номер ", "§", " параграф ", "&", " і ", "+", " плюс ").Replace(text)
	text = subFunc(abbreviationRE, text, func(m regexp2.Match) string {
		if to, ok := abbreviations[strings.ToLower(m.String())]; ok {
			return to
		}
		return m.String()
	})
	text = subFunc(timeRE, text, timeWords)
	text = subFunc(yearRE, text, yearWords)
	text = subFunc(numberRE, text, numberWords)
	text = subFunc(latinRE, text, latinWords)
	text = subFunc(wordRE, text, func(m regexp2.Match) string { return d.restoreApostrophe(m.String()) })
	text = sub(spaceBeforeRE, text, "$1")
	return strings.TrimFunc(sub(spacesRE, text, " "), isSpace)
}

// --- the stress dictionary ---

// lexicon is a packed dictionary: sorted word forms with the positions of
// their stress marks, in blocks. Within a block each form stores only what
// differs from the one before it.
type lexicon struct {
	firsts  []uint32 // where the first form of each block starts, after its length
	offsets []uint32
	index   []byte
	data    []byte
}

func openLexicon(b []byte) (*lexicon, error) {
	const magic = "TVSTRESS1"
	if len(b) < len(magic)+12 || string(b[:len(magic)]) != magic {
		return nil, errors.New("not a packed stress dictionary")
	}
	b = b[len(magic):]
	blocks, size := binary.LittleEndian.Uint32(b[4:]), binary.LittleEndian.Uint32(b[8:])
	if uint64(size) > uint64(len(b)-12) || uint64(blocks)*4 > uint64(len(b)-12-int(size)) {
		return nil, errors.New("the packed stress dictionary is cut short")
	}
	d := &lexicon{index: b[12 : 12+int(size)]}
	rest := b[12+int(size):]
	for i := 0; i < int(size); {
		n := 1 + int(d.index[i])
		if i+n > int(size) {
			return nil, errors.New("the packed stress dictionary has a broken index")
		}
		d.firsts = append(d.firsts, uint32(i+1))
		i += n
	}
	if len(d.firsts) != int(blocks) {
		return nil, errors.New("the packed stress dictionary has a broken index")
	}
	d.data = rest[4*int(blocks):]
	var prev uint32
	for i := 0; i < int(blocks); i++ {
		off := binary.LittleEndian.Uint32(rest[4*i:])
		if off < prev || uint64(off) > uint64(len(d.data)) {
			return nil, errors.New("the packed stress dictionary has a broken block table")
		}
		d.offsets = append(d.offsets, off)
		prev = off
	}
	d.offsets = append(d.offsets, uint32(len(d.data)))
	return d, nil
}

// get returns the positions of the stress in a form, and whether it is known.
func (d *lexicon) get(word string) ([]byte, bool) {
	low, high := 0, len(d.firsts)
	for low < high {
		mid := (low + high) / 2
		at := d.firsts[mid]
		if word < string(d.index[at:at+uint32(d.index[at-1])]) {
			high = mid
		} else {
			low = mid + 1
		}
	}
	if low == 0 {
		return nil, false
	}
	var current []byte
	for b := d.data[d.offsets[low-1]:d.offsets[low]]; len(b) > 0; {
		if len(b) < 2 {
			return nil, false
		}
		shared, size := int(b[0]), int(b[1])
		if shared > len(current) || len(b) < 2+size {
			return nil, false
		}
		current = append(current[:shared], b[2:2+size]...)
		b = b[2+size:]
		if len(b) < 1 {
			return nil, false
		}
		count := int(b[0])
		if len(b) < 1+count {
			return nil, false
		}
		if c := strings.Compare(string(current), word); c == 0 {
			return b[1 : 1+count], true
		} else if c > 0 {
			break
		}
		b = b[1+count:]
	}
	return nil, false
}

func (d *lexicon) has(word string) bool { _, ok := d.get(word); return ok }

func title(word string) string {
	inside := false
	return strings.Map(func(r rune) rune {
		was := inside
		inside = unicode.IsUpper(r) || unicode.IsLower(r) || unicode.IsTitle(r)
		if was {
			return unicode.ToLower(r)
		}
		return unicode.ToTitle(r)
	}, word)
}

func capitalize(word string) string {
	r := []rune(word)
	return string(unicode.ToTitle(r[0])) + strings.ToLower(string(r[1:]))
}

// stressed returns the word with its marks; ok tells if it is known.
func (d *lexicon) stressed(word string) (_ string, ok bool) {
	if word == "" {
		return
	}
	plain := strings.NewReplacer("’", "'", "ʼ", "'", "`", "'").Replace(word)
	var at []byte
	for _, w := range []string{word, strings.ToLower(word), title(word), capitalize(word),
		plain, strings.ToLower(plain), title(plain), capitalize(plain)} {
		if at, ok = d.get(w); ok {
			break
		}
	}
	if !ok {
		return
	}
	r := []rune(word)
	sorted := slices.Sorted(slices.Values(at))
	for _, i := range slices.Backward(sorted) {
		r = slices.Insert(r, min(int(i), len(r)), 'ˈ')
	}
	return string(r), true
}

const cLetter = `[\p{L}\p{Nl}\p{No}]`

var dictionaryWordRE = re(cLetter + `+(?:['’ʼ` + "`" + `-]` + cLetter + `+)*`)

func (d *lexicon) autoStress(text string) string {
	return subFunc(dictionaryWordRE, text, func(m regexp2.Match) string {
		word := m.String()
		if marked, ok := d.stressed(word); ok {
			return marked
		}
		parts := strings.Split(word, "-") // an ad-hoc compound: its parts one by one
		for i, p := range parts {
			if marked, ok := d.stressed(p); ok && len(parts) > 1 {
				parts[i] = marked
			}
		}
		return strings.Join(parts, "-")
	})
}

// stress adds a mark after the stressed vowel of words that have none.
func (d *lexicon) stress(text string) string {
	plain := strings.ReplaceAll(text, stressMark, "")
	if plain == text {
		return d.autoStress(text)
	}
	given, filled := strings.FieldsFunc(text, isSpace), strings.FieldsFunc(d.autoStress(plain), isSpace)
	if len(given) != len(filled) {
		return text
	}
	for i, g := range given {
		if !strings.Contains(g, stressMark) && g == strings.ReplaceAll(filled[i], stressMark, "") {
			given[i] = filled[i]
		}
	}
	return strings.Join(given, " ")
}

// restoreApostrophe puts back a lost apostrophe: пять becomes п'ять.
func (d *lexicon) restoreApostrophe(word string) string {
	lower := strings.ReplaceAll(strings.ToLower(word), stressMark, "")
	if strings.Contains(lower, "'") || d.has(lower) {
		return word
	}
	r, found := []rune(lower), 0
	for i := 1; i < len(r); i++ {
		if strings.ContainsRune(rules.Iotated, r[i]) && strings.ContainsRune(rules.ConsonantLetters, r[i-1]) &&
			d.has(string(r[:i])+"'"+string(r[i:])) {
			if found != 0 {
				return word
			}
			found = i
		}
	}
	if found == 0 {
		return word
	}
	letters := -1
	for at, c := range word {
		if c != 'ˈ' {
			if letters++; letters == found {
				return word[:at] + "'" + word[at:]
			}
		}
	}
	return word
}

// --- letters to phones ---

type rewrite struct {
	re *regexp2.Regexp
	to string
}

func rewriteAll(p string, rs []rewrite) string {
	for _, r := range rs {
		p = sub(r.re, p, r.to)
	}
	return p
}

var orthographic, voicing, softening, softDentals, labials = func() (o, v, s, d, l []rewrite) {
	add := func(to *[]rewrite, from, with string) { *to = append(*to, rewrite{re(from), with}) }
	for _, p := range rules.Orthographic {
		add(&o, p[0], strings.ReplaceAll(p[1], `\1`, "$1"))
	}
	for _, p := range rules.Voicing {
		add(&v, p[0]+"("+rules.VoicedObstruent+"+)", p[1]+"$1")
	}
	add(&s, "("+rules.Vowel+")ˈ", "ˈ$1")
	add(&s, "ˈ+", "ˈ")
	add(&s, "("+rules.Palatalizable+")(ː?)(ˈ?)i", "$1ʲ$2$3i")
	add(&s, "("+rules.Palatalizable+")(ː?)j", "$1ʲ$2")
	add(&s, "ʲːj", "ʲː")
	add(&s, "st͡sʲː?", "sʲt͡sʲ")
	hard := `((?![ʲˈː])` + cLetter + `)ʲ` // a letter that is not one of the marks
	add(&d, `([tdsznl])`+hard, "$1ʲ$2ʲ")
	add(&d, `([tdsznl])t͡sʲ`, "$1ʲt͡sʲ")
	add(&d, `([tdsznl])d͡zʲ`, "$1ʲd͡zʲ")
	add(&d, `t͡s`+hard, "t͡sʲ$1ʲ")
	add(&d, `d͡z`+hard, "d͡zʲ$1ʲ")
	for _, p := range []pair{{"d͡zt͡sʲ", "d͡zʲt͡sʲ"}, {"t͡sd͡zʲ", "t͡sʲd͡zʲ"},
		// hushing before hissing, hissing before hushing
		{"ʒt͡sʲ", "zʲt͡sʲ"}, {"t͡ʃt͡sʲ", "t͡sʲː"}, {"ʃt͡sʲ", "sʲt͡sʲ"}, {"ʃsʲ", "sʲː"},
		{"zʒ", "ʒː"}, {"sʃ", "ʃː"}, {"zt͡s", "ʒt͡s"}, {"zd͡ʒ", "ʒd͡ʒ"}, {"ʲʲ+", "ʲ"}} {
		add(&d, p[0], p[1])
	}
	add(&l, "("+rules.Vowel+")ʋ(?=[bdzʒɡɦmnlrpftskxʃʋjt]|$|!)", "$1u\u032f")
	add(&l, "(^|[^ɑɛiɪuɔ\u032f])ʋ(ˈ?[ɔu])", "$1w$2")
	add(&l, "^ʋ(?=[ptkfsʃx])", "ʍ")
	add(&l, "!", "")
	add(&l, "ʲ?ːʲ", "ʲː")
	return
}()

func wordIPA(word string) string {
	p := strings.ReplaceAll(rewriteAll(word, orthographic), "'", "!")
	for _, table := range rules.Chars {
		for _, c := range table {
			p = strings.ReplaceAll(p, c[0], c[1])
		}
	}
	p = rewriteAll(p, softening)
	for was := ""; was != p; {
		was = p
		p = rewriteAll(p, voicing)
	}
	p = strings.ReplaceAll(p, "v", "ʋ")
	return rewriteAll(rewriteAll(p, softDentals), labials)
}

type phone struct {
	sound  string
	stress int64
}

var unitRE = regexp.MustCompile("ˈ|(?:[td]\u0361[szʃʒ]|[a-zɑɛɪɔʊɐʋɦɡʃʒʍ])[ʲː\u032f]*")

func wordPhones(word string) (phones []phone) {
	stressed, any, vowel, vowels := false, false, 0, 0
	for _, found := range unitRE.FindAllString(wordIPA(word), -1) {
		if found == stressMark {
			stressed = true
			continue
		}
		unit := strings.NewReplacer("ʲ", "", "ː", "", "\u032f", "").Replace(found)
		for _, mark := range []string{"ʲ", "ː", "\u032f"} {
			if strings.Contains(found, mark) {
				unit += mark
			}
		}
		p := phone{sound: unit}
		if isVowel[unit] {
			vowel = len(phones)
			vowels++
			if stressed {
				p.stress, stressed, any = 1, false, true
			}
		}
		phones = append(phones, p)
	}
	if vowels == 1 && !any && !clitics[strings.ReplaceAll(word, stressMark, "")] {
		phones[vowel].stress = 1
	}
	return
}

func phraseWords(piece string) (words [][]phone) {
	for _, raw := range strings.FieldsFunc(strings.ToLower(piece), func(r rune) bool { return r == '-' || isSpace(r) }) {
		word := strings.Trim(strings.Map(func(r rune) rune {
			if r == 'ˈ' || strings.ContainsRune(rules.Letters, r) {
				return r
			}
			return -1
		}, raw), "'")
		if strings.Trim(strings.ReplaceAll(word, stressMark, ""), "'") == "" {
			continue
		}
		if head, tail, ok := strings.Cut(word, stressMark); ok { // one mark per word: the first is kept
			word = head + stressMark + strings.ReplaceAll(tail, stressMark, "")
		}
		letters := strings.NewReplacer(stressMark, "", "'", "").Replace(word)
		if !strings.ContainsAny(word, rules.VowelLetters) && len([]rune(letters)) > 1 { // ДТП: spelled
			for _, c := range word {
				if name, ok := rules.CyrillicNames[string(c)]; ok {
					words = append(words, wordPhones(name))
				}
			}
			continue
		}
		if phones := wordPhones(word); len(phones) > 0 {
			words = append(words, phones)
		}
	}
	return
}

// --- text to symbols ---

// textPieces returns punctuation marks and the text between them, in order.
func textPieces(text string) (pieces []string) {
	r, start := []rune(text), 0
	closeWord := func(end int) {
		if w := strings.TrimFunc(string(r[start:end]), isSpace); w != "" {
			pieces = append(pieces, w)
		}
	}
	for i, c := range r {
		if !isPunct[string(c)] {
			continue
		}
		if c == '\'' && i > 0 && i < len(r)-1 {
			before, after := r[i-1], r[i+1]
			// ˈ counts as a letter in Unicode, as in the original.
			if unicode.IsLetter(before) && unicode.IsLetter(after) {
				continue
			}
		}
		closeWord(i)
		pieces = append(pieces, string(c))
		start = i + 1
	}
	closeWord(len(r))
	return
}

func inventorySound(sound string) string {
	drop := func(s, mark string) string { return strings.ReplaceAll(s, mark, "") }
	short := drop(sound, "ː")
	for _, s := range []string{sound, short, drop(sound, "ʲ"), drop(short, "ʲ"), drop(sound, "\u032f")} {
		if isPhone[s] {
			return s
		}
	}
	return "<unk>"
}

// phonemize returns the symbols of the text and their stress, or nothing if
// the text has no sound in it.
func (d *lexicon) phonemize(text string) (ids, stress []int64) {
	add := func(symbol string, level int64) {
		ids, stress = append(ids, symbolID[symbol]), append(stress, level)
	}
	last, sounding, heard := "", false, false
	add("<bos>", 0)
	for _, piece := range textPieces(d.stress(d.normalize(text))) {
		if isPunct[piece] {
			if last != piece {
				add(piece, 0)
			}
			last, sounding = piece, false
			continue
		}
		for _, word := range phraseWords(piece) {
			if sounding {
				add("<sp>", 0)
			}
			for _, p := range word {
				s := inventorySound(p.sound)
				if !isVowel[s] {
					p.stress = 0
				}
				add(s, p.stress)
			}
			last, sounding, heard = "", true, true
		}
	}
	add("<eos>", 0)
	if !heard {
		return nil, nil
	}
	return
}
