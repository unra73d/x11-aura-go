package ui

import (
	_ "embed"
	"log"
	"sync"

	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
)

//go:embed fonts/DejaVuSans-ExtraLight.ttf
var thinData []byte

// thinFont is the embedded ExtraLight face, parsed once.
var thinFont = sync.OnceValue(func() *opentype.Font {
	f, err := opentype.Parse(thinData)
	if err != nil {
		log.Print("the embedded thin font cannot be read: ", err)
		return nil
	}
	return f
})

// FontSet is the three faces that widgets draw their text with: thin, regular and bold.
type FontSet struct {
	Thin, Regular, Bold *Fonts
}

// OpenFontSet opens the faces for the given theme font or, without one, the system fonts.
func OpenFontSet(path string) FontSet {
	regular := OpenFonts(path, false)
	thin := regular
	if f := thinFont(); f != nil {
		thin = &Fonts{font: f, faces: map[int]font.Face{}}
	}
	return FontSet{Thin: thin, Regular: regular, Bold: OpenFonts(path, true)}
}
