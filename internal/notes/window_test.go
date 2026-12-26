package notes

import (
	"image"
	"image/draw"
	"image/png"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

func testWindow(t *testing.T) *window {
	s := &store{dir: t.TempDir()}
	s.load()
	return &window{Paint: ui.NewPaint(conf.DefaultTheme()), store: s, size: image.Pt(500, 300), saver: time.NewTimer(time.Hour)}
}

func TestUkrainianKeys(t *testing.T) {
	w := testWindow(t)
	for _, r := range "Привіт, їжачку" {
		w.key(ui.Key{Text: r}, 0)
	}
	w.key(ui.Key{Sym: ui.KeyReturn}, 0)
	w.key(ui.Key{Text: 'ґ'}, 0)
	if s := w.tab().String(); s != "Привіт, їжачку\nґ" {
		t.Fatalf("%q", s)
	}
	ctrl := func(sym uint32, latin rune, shift bool) {
		w.key(ui.Key{Sym: sym, Other: latin, Ctrl: true, Shift: shift}, 0)
	}
	ctrl(0x6c6, 'a', false) // ф
	if a, b := w.tab().selection(); a != (pos{}) || b != w.tab().end() {
		t.Error("select all", a, b)
	}
	w.key(ui.Key{Sym: ui.KeyDelete}, 0)
	ctrl(0x6d1, 'z', false) // я
	if s := w.tab().String(); s != "Привіт, їжачку\nґ" {
		t.Errorf("undo: %q", s)
	}
	ctrl(0x6c5, 't', false) // е
	if len(w.Tabs) != 2 || w.Active != 1 {
		t.Error("new tab", len(w.Tabs))
	}
	ctrl(0x6c3, 'w', false) // ц
	ctrl(0x6c3, 'w', false)
	if len(w.Tabs) != 1 || !w.tab().empty() {
		t.Error("close")
	}
	ctrl(0x6e5, 't', true) // Е
	if s := w.tab().String(); s != "Привіт, їжачку\nґ" {
		t.Errorf("reopen: %q", s)
	}
}

// Rows break between words, and every place of a row is found again from its pixels.
func TestRows(t *testing.T) {
	w := testWindow(t)
	w.tab().insert(strings.Repeat("слово та ще\tщось ", 30)+"\n\n"+strings.Repeat("w", 300), false)
	x := w.tab()
	for l := range x.lines {
		rows := w.rowsOf(l)
		if l != 1 && len(rows) < 3 {
			t.Fatal("line", l, "has too few rows:", rows)
		}
		for i, from := range rows[1:] {
			if l == 0 && kind(x.lines[0][from-1]) != 0 {
				t.Error("broken inside of a word at", from)
			}
			if from <= rows[i] {
				t.Fatal(rows)
			}
		}
		for c := range len(x.lines[l]) + 1 {
			p := pos{l, c}
			row, _, _ := w.rowOf(p)
			if got := w.colAt(l, row, w.xOf(p)); got != c && w.xOf(p) < w.page().Dx() {
				t.Errorf("%v is found as %d", p, got)
			}
		}
	}
	// Up and down go through all rows, and back.
	x.at = pos{}
	n := 0
	for ; x.at != x.end() && n < 100; n++ {
		w.key(ui.Key{Sym: ui.KeyDown}, 0)
	}
	if want := len(w.rowsOf(0)) + 1 + len(w.rowsOf(2)); n != want {
		t.Error("steps down:", n, "of", want)
	}
	img := w.Begin(w.size) // must not fail
	w.drawText(img)
	w.drawHead(img)
	w.drawFoot(img)
}

func TestMenu(t *testing.T) {
	w := testWindow(t)
	w.mainMenu()
	for range 4 { // a new tab has nothing to save or undo: open, paste, all, find
		w.key(ui.Key{Sym: ui.KeyDown}, 0)
	}
	w.drawMenu(w.Begin(w.size))
	w.key(ui.Key{Sym: ui.KeyReturn}, 0)
	if w.menu != nil || w.bar == nil || w.bar.label != "Find" {
		t.Error("the menu should start the search")
	}
	w.mainMenu()
	w.key(ui.Key{Text: 'x'}, 0)
	if w.menu == nil || !w.tab().empty() {
		t.Error("letters must not go through the menu")
	}
}

func TestNoWrap(t *testing.T) {
	w := testWindow(t)
	x := w.tab()
	x.insert(strings.Repeat("слово\t", 200)+"\nend", false)
	x.at = pos{0, len(x.lines[0])}
	x.mark = pos{0, 3}
	w.wrap()
	if len(w.rowsOf(0)) != 1 || x.Left == 0 {
		t.Fatal("the line should not break, and the cursor should be seen", x.Left)
	}
	img := w.Begin(w.size)
	w.drawText(img)
	for _, c := range []int{len(x.lines[0]), len(x.lines[0]) - 7} {
		p := image.Pt(w.page().Min.X+w.xOf(pos{0, c})-x.Left, w.page().Min.Y+3)
		if got := w.placeAt(p); got != (pos{0, c}) {
			t.Error(got, c)
		}
	}
	w.keep()
	n := again(t, w.store)
	if !n.NoWrap {
		t.Error("it should be remembered")
	}
	w.wrap()
	if x.Left != 0 || len(w.rowsOf(0)) < 2 {
		t.Error("the line should break again")
	}
}

func TestReplace(t *testing.T) {
	w := testWindow(t)
	const text = "Чай і чай,\nкава\nЧАЙ і чайник"
	w.tab().insert(text, false)
	w.tab().at, w.tab().mark = pos{}, pos{}
	typed := func(s string) {
		for _, r := range s {
			w.key(ui.Key{Text: r}, 0)
		}
	}
	enter := ui.Key{Sym: ui.KeyReturn}
	w.key(ui.Key{Sym: 'h', Ctrl: true}, 0)
	typed("чай")
	w.key(ui.Key{Sym: ui.KeyTab}, 0)
	typed("сік")
	w.key(enter, 0) // the first one, which typing has found
	if s := w.tab().String(); s != "сік і чай,\nкава\nЧАЙ і чайник" || w.tab().selected() != "чай" {
		t.Fatalf("%q %q", s, w.tab().selected())
	}
	if p := os.Getenv("PICTURE"); p != "" {
		theme, _ := conf.LoadTheme()
		w.setTheme(theme)
		w.add(blank())
		w.Active = 0
		img := w.Begin(image.Pt(500, 300))
		draw.Draw(img, img.Rect, image.NewUniform(w.Background), image.Point{}, draw.Src)
		w.drawText(img)
		w.drawHead(img)
		w.drawFoot(img)
		f, _ := os.Create(p)
		png.Encode(f, img)
		f.Close()
		return
	}
	enter.Ctrl = true
	w.key(enter, 0)
	if s := w.tab().String(); s != "сік і сік,\nкава\nсік і сікник" || w.note != "3 replaced" {
		t.Fatalf("%q %q", s, w.note)
	}
	w.key(ui.Key{Sym: ui.KeyEscape}, 0)
	w.key(ui.Key{Sym: 'z', Ctrl: true}, 0) // all of them at once
	w.key(ui.Key{Sym: 'z', Ctrl: true}, 0)
	if s := w.tab().String(); s != text {
		t.Errorf("undo: %q", s)
	}
	x := newText("aaa")
	if n := x.replaceAll("a", "aa"); n != 3 || x.String() != "aaaaaa" {
		t.Error("it must not replace what it has put:", n, x.String())
	}
}

func TestTabStrip(t *testing.T) {
	w := testWindow(t)
	for range 9 {
		w.newTab()
	}
	img := w.Begin(w.size)
	w.drawHead(img)
	last := w.strip().Max.X
	if r := w.tabs[9]; r.Max.X < last-4 || r.Dx() < tabW-4 {
		t.Fatal("a new tab must be seen:", r)
	}
	head := xproto.ButtonPressEvent{Detail: 4, EventX: 50, EventY: 10}
	for range 40 { // to the beginning
		w.button(head)
	}
	w.drawHead(w.Begin(w.size))
	if w.Active != 9 || w.moved != 0 || w.tabs[0].Dx() != tabW-2 || !w.tabs[9].Empty() {
		t.Fatal("the wheel should only scroll:", w.Active, w.moved, w.tabs)
	}
	head.Detail = 1
	head.EventX = int16(w.tabs[1].Min.X + 30)
	w.button(head)
	if w.Active != 1 {
		t.Error("a click chooses:", w.Active)
	}
	w.pick(9)
	w.drawHead(w.Begin(w.size))
	head.EventX, head.EventY = int16(w.size.X-54), 20
	w.button(head)
	if len(w.Tabs) != 11 || w.Active != 10 {
		t.Error("the plus is always there:", len(w.Tabs), w.Active)
	}
	for len(w.Tabs) > 1 {
		w.closeTab(0)
	}
	w.drawHead(w.Begin(w.size))
	if w.moved != 0 {
		t.Error("one tab stands at the beginning:", w.moved)
	}
}
