package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

func TestDefaultsAreValid(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	for _, p := range pages(&trial{}) {
		for _, o := range p.options {
			if o.kind == heading || o.kind == list {
				continue
			}
			if err := o.valid(o.get()); err != nil {
				t.Errorf("%s %s: %v", o.file, o.key, err)
			}
			if o.kind == pick && !slices.ContainsFunc(o.choices, func(c string) bool { id, _, _ := strings.Cut(c, "|"); return id == o.value }) {
				t.Errorf("%s: the default is not a choice", o.key)
			}
		}
	}
}

func TestSetList(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	o := option{kind: list, file: "nothing", key: "item"}
	if err := o.set("b", "a"); err != nil {
		t.Fatal(err)
	}
	if got := o.all(); !slices.Equal(got, []string{"b", "a"}) {
		t.Errorf("got %v from %s", got, conf.Path("nothing"))
	}
}

func TestValid(t *testing.T) {
	n := option{kind: number, low: 1, high: 5}
	c := option{kind: colour}
	f := option{kind: text, check: fileOrNothing}
	for _, bad := range []error{n.valid("0"), n.valid("x"), n.valid("6"), c.valid("red"), f.valid("/no/such"), f.valid("/tmp"), dockItem("no-such-app")} {
		if bad == nil {
			t.Error("a bad value was accepted")
		}
	}
	for _, err := range []error{n.valid("5"), c.valid("#fff000"), f.valid(""), dockItem("clock")} {
		if err != nil {
			t.Error(err)
		}
	}
}
