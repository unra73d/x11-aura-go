# Specs

What Aura does for its user, one file for each area. A spec says what and why, never how: it must survive a rewrite
of the code. Only areas that were changed since the specs exist are here.

    # Area

    One sentence about it.

    ## id: What the user can rely on
    Why: The reason in one sentence.
    - When something happens, this is what the user gets.

Write plain language, as in ISO 24495-1: short sentences, usual words, one word for one thing.

A case says when and what, so that it can be proven wrong. Older areas get this form when they are changed. Behaviour
belongs to the area that has it: what one widget does is no matter of the dock.

`go test ./test/spec` keeps them short: at most 7 requirements in an area and 3 to 7 cases in a requirement, one
line each. A case that no test can reach ends with `(manual)`. Who needs an eighth one makes the old ones more
general, or splits the area. A new option is hardly ever a new requirement: if it seems so, the old one is too narrow.

Each requirement has a scenario in `test/scenario` with the comment `// spec: area/id`. Each case is the name of a step
there, word for word, so that nobody can change the one and forget the other.

`archive/` has the designs of finished features: why they were built like this, and what was not taken. They are never
changed later, so they tell about their time and not about the code of today.
