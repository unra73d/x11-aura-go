# Architecture

How the code of Aura is built: its large parts, what each is responsible for, who may know whom, and which way data
and events go. There is one architecture for all of Aura. What the user gets is in `spec/`.

- [structure](structure.md): processes, packages and how they talk to each other.
- [ui](ui.md): windows, drawing and input.
- [data](data.md): settings, files and secrets.

A principle has this form:

    ## id: The rule in one sentence
    Why: What goes wrong without it.
    - Follows: what the code does.
    - Breaks: what a reviewer can find in a diff.

A principle belongs here if somebody who builds a new window or a new part has to know it. Details of one control, one
feature or one change stay in the code. A file has at most seven principles.

The rules say how the code should be. Older code may still break one: that is a fault of the code and no example to follow.

Review checks these rules; they have no scenarios of their own. When a change shows that a rule no longer fits,
rewrite the rule, so that the whole still reads as one thought. Do not add an exception to it.

Write plain language, as in ISO 24495-1: short sentences, usual words, one word for one thing.
