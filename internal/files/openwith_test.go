package files

import (
	"testing"

	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

func TestPrograms(t *testing.T) {
	vim := &apps.App{ID: "vim", Name: "Vim", Local: "Vim", Generic: "Text Editor", Exec: []string{"/usr/bin/vim"}, Line: "vim %F"}
	gimp := &apps.App{ID: "gimp", Name: "GIMP", Local: "GIMP", Keywords: []string{"photo"}}
	mpv := &apps.App{ID: "mpv", Name: "mpv", Local: "Програвач mpv"}
	p := newPrograms([]*apps.App{mpv}, []*apps.App{gimp, mpv, vim})
	if len(p.all) != 3 || p.chosen() != mpv {
		t.Fatalf("the usual one must be first, and only once: %v", p.all)
	}
	if p.all[1] != vim {
		t.Error("programs that take files must come before the others")
	}
	for _, c := range []struct {
		text, other string
		want        *apps.App
	}{
		{"vi", "", vim}, {"photo", "", gimp}, {"editor", "", vim}, {"прог", "", mpv},
		{"мшь", "vim", vim}, // typed in the other layout
		{"zzz", "", nil}, {"", "", mpv},
	} {
		f := ui.NewField(c.text)
		p.other = ui.NewField(c.other)
		p.search(&f)
		if got := p.chosen(); got != c.want {
			t.Errorf("%q found %v", c.text, got)
		}
	}
	p.rows = 2
	p.move(5)
	if p.at != 2 || p.top != 1 {
		t.Errorf("at %d, top %d", p.at, p.top)
	}
	p.move(-9)
	if p.at != 0 || p.top != 0 {
		t.Errorf("at %d, top %d", p.at, p.top)
	}
	f := ui.NewField("zzz")
	p.search(&f)
	p.move(1)
	p.scroll(3)
	if p.chosen() != nil || p.top != 0 {
		t.Error("an empty list must stay empty")
	}
}
