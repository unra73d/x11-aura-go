// Package spec checks that the specs are short, that each requirement has a scenario with a step for each case, and
// that no other tests exist.
package spec

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	root            = "../.."
	maxRequirements = 7
	minCases        = 3
	maxCases        = 7
	maxLine         = 160
)

var heading = regexp.MustCompile(`^## ([a-z][a-z0-9-]*): \S`)

// older areas have scenarios from before a step was called like its case. Take one out when its scenario is changed.
var older = map[string]bool{"windows": true}

// requirement is one of an area, with its cases.
type requirement struct {
	id    string
	cases []string
}

// scenario is a test with the requirements that it names, and the names of its steps.
type scenario struct {
	name       string
	ids, steps []string
}

// plain is a case or a step without what may differ: the first letter and the full stop.
func plain(s string) string { return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(s), ".")) }

// requirements reads one area, and complains about what is not in the format of spec/README.md.
func requirements(t *testing.T, path string) (list []requirement) {
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	area := strings.TrimSuffix(filepath.Base(path), ".md")
	why := false
	end := func() {
		if len(list) == 0 {
			return
		}
		last := list[len(list)-1]
		if !why {
			t.Errorf("%s has no line \"Why: \"", last.id)
		}
		if n := len(last.cases); n < minCases || n > maxCases {
			t.Errorf("%s has %d cases, not %d to %d: merge it, split it or make it more general", last.id, n, minCases, maxCases)
		}
	}
	for i, line := range strings.Split(string(b), "\n") {
		if len([]rune(line)) > maxLine {
			t.Errorf("%s:%d is longer than %d letters", path, i+1, maxLine)
		}
		switch m := heading.FindStringSubmatch(line); {
		case m != nil:
			end()
			list, why = append(list, requirement{id: area + "/" + m[1]}), false
		case strings.HasPrefix(line, "- ") && len(list) > 0:
			last := &list[len(list)-1]
			last.cases = append(last.cases, line[2:])
		case strings.HasPrefix(line, "Why: ") && len(list) > 0 && !why:
			why = true
		case line == "" || len(list) == 0 && !strings.HasPrefix(line, "##"):
		default:
			t.Errorf("%s:%d is not a requirement, a reason or a case: %s", path, i+1, line)
		}
	}
	end()
	if len(list) == 0 || len(list) > maxRequirements {
		t.Errorf("%s has %d requirements, not 1 to %d: make them more general or split the area", path, len(list), maxRequirements)
	}
	return list
}

// scenarios reads all tests.
func scenarios(t *testing.T) (list []scenario) {
	files, _ := filepath.Glob(root + "/test/scenario/*.go")
	funcs := map[string]*ast.FuncDecl{}
	for _, path := range files {
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil {
				funcs[fn.Name.Name] = fn
			}
		}
	}
	for name, fn := range funcs {
		if !strings.HasPrefix(name, "Test") {
			continue
		}
		s := scenario{name: name, steps: steps(fn, funcs, map[string]bool{})}
		if fn.Doc != nil {
			for _, c := range fn.Doc.List {
				if ids, ok := strings.CutPrefix(c.Text, "// spec: "); ok {
					s.ids = append(s.ids, strings.Fields(ids)...)
				}
			}
		}
		if len(s.ids) == 0 {
			t.Errorf("%s has no comment \"// spec: area/id\"", name)
		}
		list = append(list, s)
	}
	return list
}

// steps finds the names in step("...") of a function and of those that it calls.
func steps(fn *ast.FuncDecl, funcs map[string]*ast.FuncDecl, seen map[string]bool) (names []string) {
	if seen[fn.Name.Name] {
		return nil
	}
	seen[fn.Name.Name] = true
	ast.Inspect(fn, func(n ast.Node) bool {
		c, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		called := ""
		switch f := c.Fun.(type) {
		case *ast.Ident:
			called = f.Name
		case *ast.SelectorExpr:
			called = f.Sel.Name
		}
		if called == "step" && len(c.Args) > 0 {
			if text, ok := c.Args[0].(*ast.BasicLit); ok {
				name, _ := strconv.Unquote(text.Value)
				names = append(names, name)
			}
		} else if other := funcs[called]; other != nil {
			names = append(names, steps(other, funcs, seen)...)
		}
		return true
	})
	return names
}

func TestSpecs(t *testing.T) {
	covered, stepped := map[string]bool{}, map[string]bool{}
	tests := scenarios(t)
	for _, s := range tests {
		for _, id := range s.ids {
			covered[id] = true
			for _, step := range s.steps {
				stepped[id+" "+plain(step)] = true
			}
		}
	}
	known := map[string][]string{} // the cases of each requirement
	files, _ := filepath.Glob(root + "/spec/*.md")
	for _, path := range files {
		if filepath.Base(path) == "README.md" {
			continue
		}
		for _, r := range requirements(t, path) {
			if known[r.id] != nil {
				t.Errorf("%s is there twice", r.id)
			}
			known[r.id] = r.cases
			if !covered[r.id] {
				t.Errorf("%s has no scenario", r.id)
				continue
			}
			if area, _, _ := strings.Cut(r.id, "/"); older[area] {
				continue
			}
			for _, c := range r.cases {
				if !strings.HasSuffix(c, "(manual)") && !stepped[r.id+" "+plain(c)] {
					t.Errorf("%s has no step for: %s", r.id, c)
				}
			}
		}
	}
	for _, s := range tests {
		var cases []string
		old := false
		for _, id := range s.ids {
			if known[id] == nil {
				t.Errorf("%s covers %s, which is not in the specs", s.name, id)
			}
			for _, c := range known[id] {
				cases = append(cases, plain(c))
			}
			area, _, _ := strings.Cut(id, "/")
			old = old || older[area]
		}
		for _, step := range s.steps {
			if !old && !slices.Contains(cases, plain(step)) {
				t.Errorf("%s has a step that is no case of its requirements: %s", s.name, step)
			}
		}
	}
}

// TestNoOtherTests keeps tests of single functions away.
func TestNoOtherTests(t *testing.T) {
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() && path != root && strings.HasPrefix(name, ".") {
			return filepath.SkipDir
		}
		if dir := filepath.Base(filepath.Dir(path)); strings.HasSuffix(name, "_test.go") && dir != "scenario" && dir != "spec" {
			t.Errorf("%s: only test/scenario has tests", strings.TrimPrefix(path, root+"/"))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
