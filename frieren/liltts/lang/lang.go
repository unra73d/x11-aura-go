// Package lang turns text into the symbols that the model speaks. Every language but Ukrainian has symbols
// of its own, named "cs/ř", so that learning one language does not change how another sounds.
package lang

// Note is one symbol of an utterance: a sound, a punctuation mark or a special symbol.
type Note struct {
	Symbol string
	// On the stressed vowel 1, or 2 in Czech: there it does not make the vowel longer, as 1 does in Ukrainian.
	Stress int
}

const (
	Start = "<bos>"
	End   = "<eos>"
	Gap   = "<sp>"
)

const punctuation = ",.?!;:\"'()—…"

// Sound is a symbol of a language and the Ukrainian one whose learned values it starts from.
type Sound struct{ Symbol, Near string }
