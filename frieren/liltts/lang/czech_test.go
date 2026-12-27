package lang

import (
	"strings"
	"testing"
)

func show(n []Note) string {
	var b []string
	for _, x := range n {
		s := strings.TrimPrefix(x.Symbol, "cs/")
		if x.Stress > 0 {
			s = "ˈ" + s
		}
		if s == Gap {
			s = "|"
		}
		if s != Start && s != End {
			b = append(b, s)
		}
	}
	return strings.Join(b, " ")
}

func TestCzech(t *testing.T) {
	for text, want := range map[string]string{
		"Máma nese vodu.":        "m ˈá m a | n ˈe s e | v ˈo d u .",
		"v chatě":                "f ch ˈa ť e",
		"v domě":                 "v d ˈo m ň e",
		"tři řeky":               "t ř̥ ˈi | ř ˈe k i",
		"led, kde":               "l ˈe t , g d ˈe",
		"svět":                   "s v j ˈe t",
		"Neboj se!":              "n ˈe b o j | s e !",
		"ty jsi přišel":          "t ˈi | s i | p ř̥ ˈi š e l",
		"uschlou květinu":        "ˈu s ch l o u̯ | k v j ˈe ť i n u",
		"Venku prší":             "v ˈe ŋ k u | p r š ˈí",
		"politika":               "p ˈo l i t i k a",
		"divadlo":                "ď ˈi v a d l o",
		"tradiční investiční":    "t r ˈa d i č ň í | ˈi n v e s t i č ň í",
		"neutichá, naučit":       "n ˈe u ť i ch á , n ˈa u č i t",
		"použít":                 "p ˈo u ž í t",
		"měkký":                  "m ň ˈe k í",
		"historie":               "h ˈi s t o r i j e",
		"džbán, leckdy":          "dž b ˈá n , l ˈe dz g d i",
		"kdybych prosba":         "g d ˈi b i ch | p r ˈo z b a",
		"25 korun":               "d v ˈa c e t | p j ˈe t | k ˈo r u n",
		"3,5":                    "t ř̥ ˈi | c ˈe l á | p j ˈe t",
		"přede mnou":             "p ř̥ ˈe d e m n o u̯",
		"„Ano…“ řekl":            "\" ˈa n o … \" ř ˈe k l",
		"neuvěřitelný neutrální": "n ˈe u v j e ř i t e l n í | n ˈe u̯ t r á l ň í",
	} {
		if got := show(Czech(text)); got != want {
			t.Errorf("%s:\n got %s\nwant %s", text, got, want)
		}
	}
	if Czech(" … 。") != nil {
		t.Error("a text without sounds must give nothing")
	}
}

// Every symbol that the rules can make must be in the inventory.
func TestCzechInventory(t *testing.T) {
	known := map[string]bool{Start: true, End: true, Gap: true}
	for _, s := range CzechSounds {
		if known[s.Symbol] {
			t.Errorf("%s is there twice", s.Symbol)
		}
		known[s.Symbol] = true
	}
	for _, r := range punctuation {
		known[string(r)] = true
	}
	for _, n := range Czech("Příliš žluťoučký kůň úpěl ďábelské ódy; dcera džez lekce banka Afghánistán, ägypt xylofon leckdy podzim 1 234 567! kdo, přes, tři sta třicet tři stříbrných stříkaček: qu wx é ó ch dz dž") {
		if !known[n.Symbol] {
			t.Errorf("unknown symbol %q", n.Symbol)
		}
	}
}
