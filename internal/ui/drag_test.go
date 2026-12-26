package ui

import (
	"slices"
	"testing"
)

func TestPaths(t *testing.T) {
	in := []string{"/a b/ї%#?.txt", "/x"}
	if got := Paths(URIList(in)); !slices.Equal(got, in) {
		t.Errorf("%q became %q", in, got)
	}
	got := Paths([]byte("# a comment\r\nhttp://x/y\r\nfile://otherhost/z\r\nfile:///ok\nfile:relative\n/plain\n"))
	if !slices.Equal(got, []string{"/ok"}) {
		t.Errorf("got %q", got)
	}
}
