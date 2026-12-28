package files

import (
	"errors"
	"image"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const programH = 36

// programs is a list in a dialog to choose a program from. The field of the dialog searches in it.
type programs struct {
	all, found []*apps.App
	usual      int      // how many at the start of all are made for the file
	other      ui.Field // the search in the other keyboard layout
	asked      string   // what found is for
	at, top    int
	rows       int // how many fit; known after drawing

	clicked   *apps.App
	clickedAt time.Time
}

func newPrograms(usual, all []*apps.App) *programs {
	p := &programs{all: slices.Clone(usual), usual: len(usual), rows: 1}
	// Programs that say that they take files come before the others.
	for _, takes := range []bool{true, false} {
		for _, a := range all {
			if a.TakesFiles() == takes && !slices.ContainsFunc(usual, func(u *apps.App) bool { return u.ID == a.ID }) {
				p.all = append(p.all, a)
			}
		}
	}
	p.found = p.all
	return p
}

// fits rates how well a program fits a search in lower case; 0 is no match.
func fits(a *apps.App, q string) int {
	names := []string{a.Local, a.Name}
	for _, n := range names {
		if strings.HasPrefix(strings.ToLower(n), q) {
			return 3
		}
	}
	for _, n := range names {
		if strings.Contains(strings.ToLower(n), q) {
			return 2
		}
	}
	more := append([]string{a.Generic, a.ID}, a.Keywords...)
	if len(a.Exec) > 0 {
		more = append(more, filepath.Base(a.Exec[0]))
	}
	for _, n := range more {
		if strings.Contains(strings.ToLower(n), q) {
			return 1
		}
	}
	return 0
}

// search fits the list to what is typed.
func (p *programs) search(f *ui.Field) {
	q := strings.ToLower(strings.TrimSpace(f.String()))
	if q == p.asked {
		return
	}
	p.asked, p.at, p.top = q, 0, 0
	if q == "" {
		p.found = p.all
		return
	}
	other := ""
	if len(p.other.Text) == len(f.Text) { // it is not after a paste
		other = strings.ToLower(strings.TrimSpace(p.other.String()))
	}
	score := map[*apps.App]int{}
	p.found = nil
	for _, a := range p.all {
		s := 2 * fits(a, q)
		if other != "" {
			s = max(s, 2*fits(a, other)-1)
		}
		if s > 0 {
			score[a] = s
			p.found = append(p.found, a)
		}
	}
	slices.SortStableFunc(p.found, func(a, b *apps.App) int { return score[b] - score[a] })
}

func (p *programs) chosen() *apps.App {
	if p.at >= len(p.found) {
		return nil
	}
	return p.found[p.at]
}

func (p *programs) move(by int) {
	p.at = max(0, min(len(p.found)-1, p.at+by))
	p.top = max(min(p.top, p.at), p.at-p.rows+1)
}

func (p *programs) scroll(by int) {
	p.top = max(0, min(p.top+by, len(p.found)-p.rows))
}

// key reports whether the key was for the list.
func (p *programs) key(k ui.Key) bool {
	switch k.Sym {
	case ui.KeyDown, ui.KeyTab:
		if k.Shift {
			p.move(-1)
		} else {
			p.move(1)
		}
	case ui.KeyUp:
		p.move(-1)
	case ui.KeyPageDown:
		p.move(p.rows)
	case ui.KeyPageUp:
		p.move(-p.rows)
	default:
		return false
	}
	return true
}

func (w *window) appIcon(a *apps.App, size int) *image.RGBA {
	key := "program " + a.ID
	img, ok := w.icons[key]
	if !ok {
		if img = ui.LoadIcon(apps.FindIcon(a.Icon, w.IconTheme, size), size); img == nil {
			img = ui.LetterIcon(w.Bold, a.Local, size)
		}
		w.icons[key] = img
	}
	return img
}

// drawPrograms fills r with the list. open is what a double click does.
func (w *window) drawPrograms(img *image.RGBA, p *programs, r image.Rectangle, open func()) {
	p.rows = max(1, r.Dy()/programH)
	p.top = max(0, min(p.top, len(p.found)-p.rows))
	dim := ui.Fade(w.Text, 0x90)
	if len(p.found) == 0 {
		w.Thin.Left(img, "No program was found", r.Min.X+10, r.Min.Y+programH/2, 14, dim)
		return
	}
	for i := p.top; i < min(len(p.found), p.top+p.rows); i++ {
		a := p.found[i]
		row := image.Rect(r.Min.X, r.Min.Y+(i-p.top)*programH, r.Max.X-10, r.Min.Y+(i-p.top+1)*programH)
		hover := w.Spot(row, func() {
			double := p.clicked == a && time.Since(p.clickedAt) < ui.DoubleClick*time.Millisecond
			p.at, p.clicked, p.clickedAt = i, a, time.Now()
			if double {
				open()
			}
		})
		if i == p.at {
			ui.RoundRect(img, row, 6, w.Highlight)
		} else if hover {
			ui.RoundRect(img, row, 6, ui.Fade(w.Highlight, w.Highlight.A/2))
		}
		mid := (row.Min.Y + row.Max.Y) / 2
		ui.DrawIcon(img, w.appIcon(a, 24), image.Rect(row.Min.X+8, mid-12, row.Min.X+32, mid+12))
		hint := a.Generic
		if slices.Index(p.all, a) < p.usual {
			hint = "Suggested"
		} else if hint == a.Local {
			hint = ""
		}
		hint = w.Thin.Clip(hint, 12, row.Dx()/3)
		hw := w.Thin.Width(hint, 12)
		w.Thin.Left(img, hint, row.Max.X-10-hw, mid, 12, dim)
		w.Thin.Left(img, w.Thin.Clip(a.Local, 14, row.Dx()-64-hw), row.Min.X+42, mid, 14, w.Text)
	}
	if n := len(p.found); n > p.rows {
		long := max(20, r.Dy()*p.rows/n)
		y := r.Min.Y + (r.Dy()-long)*p.top/(n-p.rows)
		ui.RoundRect(img, image.Rect(r.Max.X-4, y, r.Max.X, y+long), 2, w.Highlight)
	}
}

// otherProgram lets the user choose what opens the files.
func (w *window) otherProgram(paths []string, mime string) {
	name := "“" + printable(filepath.Base(paths[0])) + "”"
	if len(paths) > 1 {
		name = things(len(paths))
	}
	d := &dialog{title: "Open " + name + " with", check: "Always for files of this type (" + mime + ")",
		field: &ui.Field{}, hint: "Type to search", list: newPrograms(apps.Handlers(mime), apps.All())}
	d.accept = func(string) error {
		d.list.search(d.field)
		a := d.list.chosen()
		if a == nil {
			return errors.New("choose a program")
		}
		if err := a.Open(paths, w.dir); err != nil {
			return err
		}
		if d.checked {
			return apps.SetDefault(mime, a.ID)
		}
		return nil
	}
	d.buttons = []button{{"Cancel", false, nil}, {"Open", false, nil}}
	w.ask(d)
}
