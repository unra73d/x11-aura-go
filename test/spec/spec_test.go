// Package spec checks that the specs are short, that each requirement has a scenario, and that no other tests exist.
package spec

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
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

// requirements reads one area, and complains about what is not in the format of spec/README.md.
func requirements(t *testing.T, path string) (ids []string) {
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	area := strings.TrimSuffix(filepath.Base(path), ".md")
	cases, why := 0, false
	end := func() {
		if len(ids) == 0 {
			return
		}
		id := ids[len(ids)-1]
		if !why {
			t.Errorf("%s has no line \"Why: \"", id)
		}
		if cases < minCases || cases > maxCases {
			t.Errorf("%s has %d cases, not %d to %d: merge it, split it or make it more general", id, cases, minCases, maxCases)
		}
	}
	for i, line := range strings.Split(string(b), "\n") {
		if len([]rune(line)) > maxLine {
			t.Errorf("%s:%d is longer than %d letters", path, i+1, maxLine)
		}
		switch m := heading.FindStringSubmatch(line); {
		case m != nil:
			end()
			ids, cases, why = append(ids, area+"/"+m[1]), 0, false
		case strings.HasPrefix(line, "- ") && len(ids) > 0:
			cases++
		case strings.HasPrefix(line, "Why: ") && len(ids) > 0 && !why:
			why = true
		case line == "" || len(ids) == 0 && !strings.HasPrefix(line, "##"):
		default:
			t.Errorf("%s:%d is not a requirement, a reason or a case: %s", path, i+1, line)
		}
	}
	end()
	if len(ids) == 0 || len(ids) > maxRequirements {
		t.Errorf("%s has %d requirements, not 1 to %d: make them more general or split the area", path, len(ids), maxRequirements)
	}
	return ids
}

// scenarios finds which tests name which requirement.
func scenarios(t *testing.T) map[string][]string {
	files, _ := filepath.Glob(root + "/test/scenario/*_test.go")
	covered := map[string][]string{}
	for _, path := range files {
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Recv != nil || !strings.HasPrefix(fn.Name.Name, "Test") {
				continue
			}
			var ids []string
			if fn.Doc != nil {
				for _, c := range fn.Doc.List {
					if s, ok := strings.CutPrefix(c.Text, "// spec: "); ok {
						ids = append(ids, strings.Fields(s)...)
					}
				}
			}
			if len(ids) == 0 {
				t.Errorf("%s in %s has no comment \"// spec: area/id\"", fn.Name.Name, filepath.Base(path))
			}
			for _, id := range ids {
				covered[id] = append(covered[id], fn.Name.Name)
			}
		}
	}
	return covered
}

func TestSpecs(t *testing.T) {
	covered := scenarios(t)
	known := map[string]bool{}
	files, _ := filepath.Glob(root + "/spec/*.md")
	for _, path := range files {
		if filepath.Base(path) == "README.md" {
			continue
		}
		for _, id := range requirements(t, path) {
			if known[id] {
				t.Errorf("%s is there twice", id)
			}
			known[id] = true
			if len(covered[id]) == 0 {
				t.Errorf("%s has no scenario", id)
			}
		}
	}
	for id, tests := range covered {
		if !known[id] {
			t.Errorf("%s covers %s, which is not in the specs", strings.Join(tests, ", "), id)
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
