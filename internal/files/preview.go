package files

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"io/fs"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"

	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/pix"
	"github.com/unra73d/x11-aura-go/internal/ui"
	_ "golang.org/x/image/webp"
)

// preview shows a file over the list. Space opens and closes it.
type preview struct {
	path  string
	title string
	img   *image.RGBA
	lines []string
	top   int
}

const maxPixels = 120e6

func (w *window) openPreview(e *entry) {
	p := &preview{path: e.path, title: e.name, lines: []string{"Loading…"}}
	w.preview = p
	size := image.Pt(w.size.X-120, w.size.Y-140)
	go func() {
		img, lines := loadPreview(e, size)
		w.posts <- func() {
			if w.preview == p {
				p.img, p.lines = img, lines
			}
		}
	}()
}

func loadPreview(e *entry, size image.Point) (*image.RGBA, []string) {
	if e.dir {
		l, err := os.ReadDir(e.path)
		if err != nil {
			return nil, []string{plainError(err)}
		}
		lines := []string{things(len(l)), ""}
		for i, d := range l {
			if i == 200 {
				lines = append(lines, "…")
				break
			}
			lines = append(lines, d.Name())
		}
		return nil, lines
	}
	i, err := os.Stat(e.path)
	if err != nil {
		return nil, []string{plainError(err)}
	}
	if !i.Mode().IsRegular() {
		return nil, []string{"This is not a normal file"}
	}
	var big ui.TooLarge
	switch src, err := ui.ReadImageMax(e.path, maxPixels); {
	case err == nil:
		b := src.Bounds()
		k := min(1, float64(size.X)/float64(b.Dx()), float64(size.Y)/float64(b.Dy()))
		img := image.NewRGBA(image.Rect(0, 0, max(1, int(float64(b.Dx())*k)), max(1, int(float64(b.Dy())*k))))
		pix.Scale(img, img.Rect, src, b, false)
		return img, []string{fmt.Sprintf("%d × %d, %s", b.Dx(), b.Dy(), sizeText(i.Size()))}
	case errors.As(err, &big):
		return nil, []string{fmt.Sprintf("A picture of %d × %d is too large to show", big.X, big.Y)}
	case !errors.Is(err, ui.ErrNoPicture):
		return nil, []string{plainError(err)}
	}
	f, err := ui.OpenFile(e.path)
	if err != nil {
		return nil, []string{plainError(err)}
	}
	defer f.Close()
	b := make([]byte, 128<<10)
	n, _ := f.Read(b)
	b = b[:n]
	if strings.ContainsRune(string(b), 0) || !utf8.ValidString(strings.ToValidUTF8(string(b[:max(0, n-4)]), "\x00")) || strings.Count(strings.ToValidUTF8(string(b), "\x00"), "\x00") > 2 {
		return nil, []string{apps.Mime(e.path), sizeText(i.Size())}
	}
	text := strings.ReplaceAll(strings.ToValidUTF8(string(b), ""), "\t", "    ")
	lines := strings.Split(strings.ReplaceAll(text, "\r", ""), "\n")
	if i.Size() > int64(n) {
		lines = append(lines, "…")
	}
	return nil, lines
}

func (w *window) drawPreview(img *image.RGBA) {
	p := w.preview
	if p == nil {
		return
	}
	ui.RoundRect(img, img.Rect, 0, w.shade())
	w.ClipSpots(0, image.Rectangle{})
	w.Spot(img.Rect, func() { w.preview = nil })
	r := img.Rect.Inset(40)
	if p.img != nil {
		s := p.img.Rect.Size()
		s = image.Pt(max(s.X+24, 300), s.Y+64)
		r.Min = w.size.Sub(s).Div(2)
		r.Max = r.Min.Add(s)
	}
	w.Card(img, r, ui.CardStyle{Fill: w.Background})
	w.LabelIn(img, image.Rect(r.Min.X+16, r.Min.Y+9, r.Min.X+16+r.Dx()/2, r.Min.Y+39), p.title, ui.Title, ui.Left, color.NRGBA{})
	if p.img != nil {
		at := p.img.Rect.Add(image.Pt((r.Min.X+r.Max.X-p.img.Rect.Dx())/2, r.Min.Y+48))
		pix.Draw(img, at, p.img, image.Point{})
		w.LabelIn(img, image.Rect(r.Min.X+16, r.Min.Y+9, r.Max.X-16, r.Min.Y+39), p.lines[0], ui.Small, ui.Right, ui.Fade(w.Text, 0xa0))
		return
	}
	rows := (r.Dy() - 70) / 18
	p.top = max(0, min(p.top, len(p.lines)-rows))
	for i := 0; i < rows && p.top+i < len(p.lines); i++ {
		cy := r.Min.Y + 58 + i*18
		w.LabelIn(img, image.Rect(r.Min.X+16, cy-9, r.Max.X-16, cy+9), p.lines[p.top+i], ui.Small, ui.Left, w.Text)
	}
}

// --- properties ---

func (w *window) properties() {
	sel := w.selected()
	if len(sel) == 0 {
		return
	}
	d := &dialog{title: things(len(sel)), buttons: []button{{"Close", false, nil}}}
	size := "Size: counting…"
	fill := func() {}
	if len(sel) == 1 {
		e := sel[0]
		d.title = e.name
		mode := e.info.Mode()
		kind := apps.Mime(e.path)
		if e.dir {
			kind = "Folder"
		}
		if e.link {
			to, _ := os.Readlink(e.path)
			kind += ", a link to " + to
		}
		owner := ""
		if s, ok := e.info.Sys().(*syscall.Stat_t); ok {
			owner = strconv.Itoa(int(s.Uid))
			if u, err := user.LookupId(owner); err == nil {
				owner = u.Username
			}
		}
		fill = func() {
			d.text = fmt.Sprintf("Type: %s\nPlace: %s\n%s\nChanged: %s\nOwner: %s, permissions: %s", kind, short(filepath.Dir(e.path)), size,
				e.info.ModTime().Format("2 Jan 2006 15:04:05"), owner, mode.Perm())
		}
		if s, ok := e.info.Sys().(*syscall.Stat_t); ok && mode.IsRegular() && int(s.Uid) == os.Getuid() {
			d.check, d.checked = "May run as a program", mode&0o100 != 0
			was := d.checked
			d.buttons[0].do = func() {
				if d.checked == was {
					return
				}
				m := mode.Perm() &^ 0o111
				if d.checked {
					m = mode.Perm() | mode.Perm()>>2&0o111 // who may read it may run it
				}
				if err := os.Chmod(e.path, m); err != nil {
					w.showErrors([]error{err})
				}
				w.reload()
			}
		}
	} else {
		fill = func() { d.text = size }
	}
	fill()
	w.ask(d)
	go func() {
		var bytes int64
		files, folders := 0, 0
		for _, e := range sel {
			filepath.WalkDir(e.path, func(_ string, f fs.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				if f.IsDir() {
					folders++
				} else if i, err := f.Info(); err == nil {
					files++
					bytes += i.Size()
				}
				return nil
			})
		}
		w.posts <- func() {
			size = fmt.Sprintf("Size: %s (%d bytes)", sizeText(bytes), bytes)
			if len(sel) > 1 || sel[0].dir {
				size += fmt.Sprintf(", %d files in %d folders", files, folders)
			}
			fill()
		}
	}()
}
