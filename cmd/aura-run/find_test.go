package main

import (
	"slices"
	"testing"
)

func ids(l []*choice) (s []string) {
	for _, c := range l {
		s = append(s, c.id)
	}
	return s
}

func TestSearch(t *testing.T) {
	all := append([]*choice{
		{id: "code", name: "Visual Studio Code"},
		{id: "firefox", name: "Firefox", words: []string{"Web Browser", "internet"}},
		{id: "files", name: "Файли", words: []string{"Files"}},
		{id: "conf", name: "Configure"},
	}, sessionChoices()...)
	none := map[string]int{}
	for _, c := range []struct{ text, other, want string }{
		{"fire", "", "firefox"},
		{"FIRE", "", "firefox"},
		{"ашку", "fire", "firefox"}, // typed in the Ukrainian layout
		{"afqk", "файл", "files"},
		{"vsc", "", "code"},
		{"browser", "", "firefox"},
		{"вимк", "", ":poweroff"},
		{"code", "", "code"},
	} {
		if got := search(all, c.text, c.other, none); len(got) == 0 || got[0].id != c.want {
			t.Errorf("%q found %v, want %s first", c.text, ids(got), c.want)
		}
	}
	if got := search(all, "zzz", "яяя", none); len(got) != 0 {
		t.Errorf("zzz found %v", ids(got))
	}
	if got := ids(search(all, "", "", map[string]int{"conf": 4})); !slices.Equal(got, []string{"conf", "code", "firefox", "files"}) {
		t.Errorf("an empty search shows %v", got)
	}
	if got := search(all, "co", "", map[string]int{"code": 40}); got[0].id != "conf" && got[0].id != "code" {
		t.Errorf("co found %v", ids(got))
	}
}

func TestUsed(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := saveUsed(loadUsed(), "a b"); err != nil {
		t.Fatal(err)
	}
	u := loadUsed()
	for range 30 {
		saveUsed(u, "x")
	}
	if u = loadUsed(); u["x"] == 0 || u["x"] > 40 || u["a b"] > 1 {
		t.Errorf("%v", u)
	}
}
