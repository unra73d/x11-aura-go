# Specs

What Aura does for its user, one file for each area. A spec says what and why, never how: it must survive a rewrite
of the code. Only areas that were changed since the specs exist are here.

    # Area

    One sentence about it.

    ## id: What the user can rely on
    Why: The reason in one sentence.
    - A case that has to work.

`go test ./test/spec` keeps them short: at most 7 requirements in an area and 3 to 7 cases in a requirement, one
line each. A case that no test can reach ends with `(manual)`. Who needs an eighth one makes the old ones more
general, or splits the area. A new option is hardly ever a new requirement: if it seems so, the old one is too narrow.

Each requirement has a scenario in `test/scenario` with the comment `// spec: area/id`.
