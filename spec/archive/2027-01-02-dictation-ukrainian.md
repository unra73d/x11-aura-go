# Short Ukrainian phrases stay Ukrainian (model `after`)

**In short:** With the language Ukrainian, Aura hears a phrase that looks Russian once more, with a short Ukrainian lead-in before it. It cuts the lead-in off by time. The first result stays unless the second is clearly usable.

## 1. Why we change this
`after` gets no language. It takes short Ukrainian phrases for Russian.

## 2. What will be different
- Short Ukrainian phrases come out in Ukrainian. Such a phrase takes about half a second longer.
- English and normal Ukrainian phrases are as before.
- A text with three English words in a row stays as first heard. One or two English words in a phrase heard again may come out in Cyrillic.
- The settings show Language also for By phrases. Only Ukrainian changes anything there. The help of `-lang` says the same.
- While you speak, Aura shows no words that look Russian.
- Not in this change: other languages, the `live` model.

## 3. How it works
All of it belongs to `afterModel` in `listen/`. `loadModel` gives it the language, as it does for `liveModel`.

- **Looks Russian**: the text has a Cyrillic letter, and either has one of ы э ъ ё or has none of і ї є ґ (any case).
- **Finished phrase** (each one in a long recording): decode. If the language starts with `uk`, the text looks Russian and it has no three words in Latin letters in a row, decode `lead-in + 1 s silence + phrase`. Keep only the words after the cut.
- **Take the second result** only if it has a Cyrillic letter, has no ы э ъ ё, and has at least three quarters as many letters as the first. Else take the first. This keeps what was said from being lost.
- **Attempt while you speak**: decode once. If the text looks Russian, it counts as empty.

**The cut.** sherpa-onnx gives each token a start time (`timestamps`, seconds, parallel to `tokens_arr`, `count`). A token that starts a word begins with a space. Aura keeps the text from the first word that starts at or after *lead-in length + 0.5 s*, the middle of the silence. It then drops leading punctuation. No timestamps means an empty second result.

**The lead-in** is "Сьогодні ввечері йде дощ." (2.09 s), so the cut is at 2.59 s. It lives in `listen/leadin-uk.raw` (16 kHz, mono, 16 bit, about 67 KB), built in with `//go:embed`. Build and package need no change. It is the project's own voice: frieren-tts is GPL 3 as a whole, its base weights MIT, as Aura is GPL 3. A comment says how it was made.

Why this one:

- A lead-in that shares words with the phrase can suggest them.
- A long lead-in let the model swallow a phrase that starts without a pause.
- Of 5 lead-ins, 3 gaps, 3 kinds of silence and 8 phrases, only this one with 1 s of plain silence cured every phrase in every setting.

## 4. What we decided, and what could go wrong
- **There already**: the sherpa-onnx v2.0.4 C API has no language for this model but gives timestamps. The `live` model is no replacement (measured).
- **Lost: cut by the lead-in's words.** They can come out differently each time.
- **Lost: lead-in on every phrase.** English disappears completely, and each phrase gets slower.
- **Lost: second decode also while you speak.** Attempts would take twice as long and slow the end. Hiding the words costs nothing. Price: a Ukrainian start without і ї є ґ shows a little later.
- **Lost: count words to compare the two results.** At half of the words, a whole English sentence written in Cyrillic was lost. Letters do not change when the model splits or joins a word.
- **Three words in Latin letters in a row** keep the first result: the second hearing would turn the English into Cyrillic.
- **A lead-in partly swallowed** does no harm: the cut uses time, not words.
- **The user's first word before the cut** would be lost. The cut leaves 0.5 s of silence on each side. The three-quarters rule catches only a large loss.
- **Still Russian**: a second result with a Russian word but no ы э ъ ё is taken. It is no worse than the first.
- **Correct Ukrainian without і ї є ґ** is heard twice, and may come back slightly different.
- **Other offline models** of the user take the same path.
