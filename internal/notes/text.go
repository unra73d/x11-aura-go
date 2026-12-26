package notes

import (
	"slices"
	"strings"
	"time"
	"unicode"
)

// pos is a place in a text: a line and a character in it.
type pos struct{ Line, Col int }

func (a pos) before(b pos) bool { return a.Line < b.Line || a.Line == b.Line && a.Col < b.Col }

// text is what a tab holds. There is always at least one line.
type text struct {
	lines [][]rune
	rows  [][]int // where each line breaks in the window, or nil if that is not known
	wide  int     // the width that rows are for

	at, mark   pos // the cursor, and the other end of the selection
	undos      []edit
	redos      []edit
	changes    int // counts all changes
	keepColumn int // for moving up and down, in pixels, or -1
}

type edit struct {
	from     pos
	old, new string
	at, mark pos // before it
	typed    bool
	when     time.Time
}

const maxUndos = 2000

func newText(s string) *text {
	t := &text{keepColumn: -1}
	for l := range strings.SplitSeq(s, "\n") {
		t.lines = append(t.lines, []rune(l))
	}
	t.rows = make([][]int, len(t.lines))
	return t
}

func (t *text) String() string { return t.get(pos{}, t.end()) }

func (t *text) end() pos { n := len(t.lines) - 1; return pos{n, len(t.lines[n])} }

// inside moves a place into the text.
func (t *text) inside(p pos) pos {
	p.Line = max(0, min(p.Line, len(t.lines)-1))
	p.Col = max(0, min(p.Col, len(t.lines[p.Line])))
	return p
}

func (t *text) get(a, b pos) string {
	if a.Line == b.Line {
		return string(t.lines[a.Line][a.Col:b.Col])
	}
	var s strings.Builder
	s.WriteString(string(t.lines[a.Line][a.Col:]))
	for _, l := range t.lines[a.Line+1 : b.Line] {
		s.WriteByte('\n')
		s.WriteString(string(l))
	}
	s.WriteByte('\n')
	s.WriteString(string(t.lines[b.Line][:b.Col]))
	return s.String()
}

// after is where s ends when it starts at a.
func after(a pos, s string) pos {
	if i := strings.LastIndexByte(s, '\n'); i >= 0 {
		return pos{a.Line + strings.Count(s, "\n"), len([]rune(s[i+1:]))}
	}
	return pos{a.Line, a.Col + len([]rune(s))}
}

// put replaces the text between two places.
func (t *text) put(a, b pos, s string) {
	var add [][]rune
	for l := range strings.SplitSeq(s, "\n") {
		add = append(add, []rune(l))
	}
	tail := slices.Clone(t.lines[b.Line][b.Col:])
	add[0] = append(slices.Clone(t.lines[a.Line][:a.Col]), add[0]...)
	add[len(add)-1] = append(add[len(add)-1], tail...)
	t.lines = slices.Replace(t.lines, a.Line, b.Line+1, add...)
	t.rows = slices.Replace(t.rows, a.Line, b.Line+1, make([][]int, len(add))...)
	t.changes++
	t.keepColumn = -1
}

func (t *text) selection() (a, b pos) {
	if t.mark.before(t.at) {
		return t.mark, t.at
	}
	return t.at, t.mark
}

func (t *text) selected() string { return t.get(t.selection()) }

// change replaces a part and puts the cursor behind it. Letters that are typed one after another are undone together.
func (t *text) change(a, b pos, s string, typed bool) {
	old := t.get(a, b)
	if old == "" && s == "" {
		return
	}
	now := time.Now()
	e := edit{a, old, s, t.at, t.mark, typed, now}
	t.put(a, b, s)
	t.at = after(a, s)
	t.mark = t.at
	t.redos = nil
	if n := len(t.undos); typed && n > 0 && old == "" && s != "\n" {
		if l := &t.undos[n-1]; l.typed && l.new != "\n" && after(l.from, l.new) == a && now.Sub(l.when) < 2*time.Second && !(strings.HasSuffix(l.new, " ") && s != " ") {
			l.new += s
			l.when = now
			return
		}
	}
	t.undos = append(t.undos, e)
	if len(t.undos) > maxUndos {
		t.undos = slices.Delete(t.undos, 0, len(t.undos)-maxUndos)
	}
}

// insert puts s in the place of the selection.
func (t *text) insert(s string, typed bool) {
	a, b := t.selection()
	t.change(a, b, s, typed)
}

func (t *text) undo() bool {
	n := len(t.undos)
	if n == 0 {
		return false
	}
	e := t.undos[n-1]
	t.undos = t.undos[:n-1]
	t.put(e.from, after(e.from, e.new), e.old)
	t.at, t.mark = e.at, e.mark
	t.redos = append(t.redos, e)
	return true
}

func (t *text) redo() bool {
	n := len(t.redos)
	if n == 0 {
		return false
	}
	e := t.redos[n-1]
	t.redos = t.redos[:n-1]
	t.put(e.from, after(e.from, e.old), e.new)
	t.at = after(e.from, e.new)
	t.mark = t.at
	e.typed = false
	t.undos = append(t.undos, e)
	return true
}

func (t *text) left(p pos) pos {
	switch {
	case p.Col > 0:
		p.Col--
	case p.Line > 0:
		p.Line--
		p.Col = len(t.lines[p.Line])
	}
	return p
}

func (t *text) right(p pos) pos {
	switch {
	case p.Col < len(t.lines[p.Line]):
		p.Col++
	case p.Line < len(t.lines)-1:
		p = pos{p.Line + 1, 0}
	}
	return p
}

func kind(r rune) int {
	switch {
	case unicode.IsSpace(r):
		return 0
	case unicode.IsLetter(r), unicode.IsDigit(r), unicode.Is(unicode.M, r), r == '_', r == '\'', r == '’':
		return 1
	}
	return 2
}

func (t *text) wordLeft(p pos) pos {
	if p.Col == 0 {
		return t.left(p)
	}
	l := t.lines[p.Line]
	for p.Col > 0 && kind(l[p.Col-1]) == 0 {
		p.Col--
	}
	for k := p.Col; k > 0 && p.Col > 0 && kind(l[p.Col-1]) == kind(l[k-1]); {
		p.Col--
	}
	return p
}

func (t *text) wordRight(p pos) pos {
	l := t.lines[p.Line]
	if p.Col == len(l) {
		return t.right(p)
	}
	for k := kind(l[p.Col]); p.Col < len(l) && kind(l[p.Col]) == k; {
		p.Col++
	}
	for p.Col < len(l) && kind(l[p.Col]) == 0 {
		p.Col++
	}
	return p
}

// word is the word around a place.
func (t *text) word(p pos) (a, b pos) {
	l := t.lines[p.Line]
	if len(l) == 0 {
		return p, p
	}
	i := min(p.Col, len(l)-1)
	a, b = pos{p.Line, i}, pos{p.Line, i}
	for a.Col > 0 && kind(l[a.Col-1]) == kind(l[i]) {
		a.Col--
	}
	for b.Col < len(l) && kind(l[b.Col]) == kind(l[i]) {
		b.Col++
	}
	return a, b
}

// indent moves the selected lines, or takes the space before them away.
func (t *text) indent(out bool) {
	a, b := t.selection()
	last := b.Line
	if b.Col == 0 && b.Line > a.Line {
		last--
	}
	var lines []string
	for i := a.Line; i <= last; i++ {
		s := string(t.lines[i])
		switch {
		case !out && s != "":
			s = "\t" + s
		case out && strings.HasPrefix(s, "\t"):
			s = s[1:]
		case out:
			s = s[min(4, len(s)-len(strings.TrimLeft(s, " "))):]
		}
		lines = append(lines, s)
	}
	from := pos{a.Line, 0}
	t.change(from, pos{last, len(t.lines[last])}, strings.Join(lines, "\n"), false)
	t.mark = from
}

// find looks for s from a place on, and starts again at the other end. Large and small letters are the same.
func (t *text) find(s string, from pos, back bool) (a, b pos, ok bool) {
	want := lower([]rune(s))
	n := len(t.lines)
	if len(want) == 0 {
		return
	}
	for i := 0; i <= n; i++ {
		k := (from.Line + i) % n
		if back {
			k = (from.Line - i%n + n) % n
		}
		l := lower(t.lines[k])
		try := func(c int) bool { return slices.Equal(l[c:c+len(want)], want) }
		if back {
			c := len(l) - len(want)
			if i == 0 {
				c = min(c, from.Col-1)
			}
			for ; c >= 0; c-- {
				if try(c) {
					return pos{k, c}, pos{k, c + len(want)}, true
				}
			}
			continue
		}
		c := 0
		if i == 0 {
			c = from.Col
		}
		for ; c+len(want) <= len(l); c++ {
			if try(c) {
				return pos{k, c}, pos{k, c + len(want)}, true
			}
		}
	}
	return
}

// replaceAll puts to in every place that has s, as one change, and counts them.
func (t *text) replaceAll(s, to string) (n int) {
	want := lower([]rune(s))
	if len(want) == 0 {
		return 0
	}
	first, last := -1, 0
	lines := make([]string, len(t.lines))
	for i, line := range t.lines {
		l, had := lower(line), n
		var b strings.Builder
		from := 0
		for c := 0; c+len(want) <= len(l); {
			if !slices.Equal(l[c:c+len(want)], want) {
				c++
				continue
			}
			b.WriteString(string(line[from:c]))
			b.WriteString(to)
			c += len(want)
			from = c
			n++
		}
		b.WriteString(string(line[from:]))
		lines[i] = b.String()
		if n > had {
			if last = i; first < 0 {
				first = i
			}
		}
	}
	if n > 0 {
		at := t.at
		t.change(pos{first, 0}, pos{last, len(t.lines[last])}, strings.Join(lines[first:last+1], "\n"), false)
		t.at = t.inside(at)
		t.mark = t.at
	}
	return n
}

func lower(r []rune) []rune {
	l := make([]rune, len(r))
	for i, c := range r {
		l[i] = unicode.ToLower(c)
	}
	return l
}
