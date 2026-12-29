package settings

import (
	"image"
	"strconv"
	"testing"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

func TestSidebarScroll(t *testing.T) {
	w := &window{
		pages: make([]page, 14),
		size:  image.Pt(winW, 420),
		Paint: &ui.Paint{Thin: &ui.Fonts{}, Bold: &ui.Fonts{}},
		over:  -1,
	}
	for i := range w.pages {
		w.pages[i].name = "Page " + strconv.Itoa(i)
	}

	if r0, r1 := w.navRow(0), w.navRow(1); r0.Dy() != navRowH-3 || r1.Min.Y-r0.Min.Y != navRowH {
		t.Fatalf("rows shrink: %v and %v", r0, r1)
	}

	if !w.handle(xproto.ButtonPressEvent{Detail: 5, EventX: 100, EventY: 100}) {
		t.Fatal("the window closed on the wheel")
	}
	if w.navScroll <= 0 || w.scroll != 0 {
		t.Fatalf("the wheel over the sidebar moved %d and the page %d", w.navScroll, w.scroll)
	}
	at := w.navScroll
	if !w.handle(xproto.ButtonPressEvent{Detail: 5, EventX: navW + 20, EventY: 100}) {
		t.Fatal("the window closed on the wheel")
	}
	if w.scroll <= 0 || w.navScroll != at {
		t.Fatalf("the wheel over the page moved %d and the sidebar %d", w.scroll, w.navScroll)
	}

	for _, page := range []int{0, len(w.pages) - 1} {
		w.open(page)
		v, r := w.navView(), w.navRow(page)
		if r.Min.Y < v.Min.Y || r.Max.Y > v.Max.Y {
			t.Errorf("page %d is at %v, outside %v", page, r, v)
		}
	}

	w.open(0)
	for range 2 {
		w.handle(xproto.ButtonPressEvent{Detail: 5, EventX: 100, EventY: 100})
	}
	if w.navScroll == 0 {
		t.Fatal("the sidebar did not scroll")
	}
	r := w.navRow(3)
	w.drawNav(w.Begin(w.size))
	if !w.Click(int16(100), int16((r.Min.Y+r.Max.Y)/2)) || w.page != 3 {
		t.Fatal("the click hit page", w.page, "instead of 3 at", r)
	}
}
