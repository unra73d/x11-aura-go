package picker

import (
	"image"
	"testing"
	"time"
)

func TestPanicsBesideTheLoop(t *testing.T) {
	broken := func(int) *image.RGBA { panic("broken file") }
	d := &disc{read: make(chan picture, 1), reading: make(chan struct{}, 2), answers: make(chan answer, 1), pictures: map[string]*image.RGBA{}}
	b := &Box{disc: d, icons: map[*Choice]*image.RGBA{}}

	if icons := firstIcons([]*Choice{{Icon: broken}}, 16); len(icons) != 0 {
		t.Error("an icon from nothing")
	}

	b.iconOf(&Choice{Key: "x", Picture: broken})
	select {
	case one := <-d.read:
		if one.key != "x" || one.img != nil {
			t.Error(one)
		}
	case <-time.After(time.Second):
		t.Error("no answer about the picture")
	}

	b.Search = func(string, string) []*Choice { panic("broken search") }
	d.late, d.asked = true, 1
	b.lookUp()
	select {
	case a := <-d.answers:
		if a.asked != 1 || len(a.found) != 0 {
			t.Error(a)
		}
	case <-time.After(time.Second):
		t.Error("no answer to the search")
	}
}
