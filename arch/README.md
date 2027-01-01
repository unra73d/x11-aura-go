# Architecture

How the code of Aura is built: its large parts, what each is responsible for, who may know whom, and which way data
and events go. There is one architecture for all of Aura. What the user gets is in `spec/`.

- [map](map.md): what Aura consists of, as diagrams of the C4 model.
- [structure](structure.md): processes, packages and how they talk to each other.
- [ui](ui.md): windows, drawing and input.
- [data](data.md): settings, and where Aura keeps what it knows.
- [code](code.md): rules for every piece of code. Read it before you write any.
- `decisions.md`: why the architecture is like this, a few lines for each decision. It is there from the first one on.

A principle has this form:

    ## id: The rule in one sentence
    Why: What goes wrong without it.
    - Follows: what the code does.
    - Breaks: what a reviewer can find in a diff.

A principle belongs here if somebody who builds a new window or a new part has to know it. Details of one control, one
feature or one change stay in the code. A file has at most seven principles.

Each rule stands in one file only. It goes into `code.md` if a reader can judge it from one piece of code, and into one
of the others if they must know who owns what. A rule of `code.md` is one or two lines, `- **id**: rule`, and there may
be as many as the code needs. A rule that needs the rest of the program to judge is marked `- **id** (not for Jev): rule`;
people and other agents still follow it, and Jev skips it.

The rules say how the code should be. Older code may still break one: that is a fault of the code and no example to
follow.

Review checks these rules; they have no scenarios of their own. When a change shows that a rule no longer fits,
rewrite the rule, so that the whole still reads as one thought. Do not add an exception to it.

A decision is recorded in `decisions.md`, the newest first, when it shapes the structure, had a real alternative and
would be costly to undo:

    ## DATE: What we decided, in one sentence
    Why: The reason in one sentence.
    Rejected: The alternative, and why not.

An old record is not rewritten. When a new decision takes its place, it only gets the line `Replaced: DATE`.

Write plain language, as in ISO 24495-1: short sentences, usual words, one word for one thing.
