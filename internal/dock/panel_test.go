package dock

import (
	"image"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestMerge(t *testing.T) {
	for _, c := range []struct {
		old, shown []string
		removed    string
		want       []string
	}{
		{[]string{"a", "b", "clock"}, []string{"b", "a", "clock"}, "", []string{"b", "a", "clock"}},
		{[]string{"a", "gone", "b"}, []string{"b", "a"}, "", []string{"b", "a", "gone"}},
		{[]string{"gone", "a"}, []string{"a", "new"}, "", []string{"gone", "a", "new"}},
		{[]string{"a", "b", "gone"}, []string{"a"}, "b", []string{"a", "gone"}},
	} {
		if got := merge(c.old, c.shown, c.removed); !slices.Equal(got, c.want) {
			t.Errorf("merge(%v, %v, %q) = %v, want %v", c.old, c.shown, c.removed, got, c.want)
		}
	}
}

func TestStrut(t *testing.T) {
	one := image.Rect(0, 0, 1000, 800)
	two := image.Rect(1000, 0, 2000, 800)
	whole := one.Union(two)
	if v := strut("left", image.Rect(0, 28, 60, 800), one, []image.Rectangle{one}); !slices.Equal(v, []uint32{60, 0, 0, 0, 28, 799, 0, 0, 0, 0, 0, 0}) {
		t.Error("left:", v)
	}
	if v := strut("top", image.Rect(1000, 0, 2000, 28), whole, []image.Rectangle{two, one}); !slices.Equal(v, []uint32{0, 0, 28, 0, 0, 0, 0, 0, 1000, 1999, 0, 0}) {
		t.Error("top:", v)
	}
	if v := strut("left", image.Rect(1000, 0, 1060, 800), whole, []image.Rectangle{two, one}); v != nil {
		t.Error("the other monitor lost its space:", v)
	}
}

func TestPreviewCells(t *testing.T) {
	cells, size := previewCells(20, 1000, false)
	if len(cells) != 4 || size.X > 1000 || cells[3].Max.X >= size.X {
		t.Error(len(cells), size)
	}
	if cells, _ := previewCells(2, 100, true); len(cells) != 1 {
		t.Error("a small screen still shows one")
	}
}

func TestShrink(t *testing.T) {
	s := newShrink(image.Pt(400, 100), image.Pt(200, 200))
	row := make([]byte, 400*4)
	for x := range 400 {
		row[x*4+2] = byte(x % 2 * 200) // red, in every second column
	}
	for y := range 100 {
		s.add(y, row)
	}
	img := s.image()
	if img.Rect.Size() != image.Pt(200, 50) || img.RGBAAt(100, 20).R != 100 || img.RGBAAt(199, 49).A != 255 {
		t.Error(img.Rect, img.RGBAAt(100, 20))
	}
	if small := newShrink(image.Pt(1, 5000), image.Pt(200, 100)); small.to != image.Pt(1, 100) {
		t.Error(small.to)
	}
}

func TestMonthDays(t *testing.T) {
	d := monthDays(time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC))
	if d[0].Format("2006-01-02") != "2026-11-30" || d[0].Weekday() != time.Monday || d[41].Format("2006-01-02") != "2027-01-10" {
		t.Error(d[0], d[41])
	}
}

func TestPanelConfig(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if c, err := loadPanel("panel.default"); err != nil || !slices.Equal(c.Items, panelItems) || c.IconSize != 28 {
		t.Error(c, err)
	}
	p := filepath.Join(t.TempDir(), "panel")
	if c, err := loadPanel(p); err != nil || len(c.Items) != len(panelItems) {
		t.Error("without a file:", err)
	}
	for _, bad := range []string{"position = left", "height = 5", "item = firefox"} {
		os.WriteFile(p, []byte(bad), 0o600)
		if _, err := loadPanel(p); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}
