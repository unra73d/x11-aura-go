package settings

import (
	"cmp"
	"image"
	"image/color"
	_ "image/jpeg"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/unra73d/x11-aura-go/internal/conf"
	aura "github.com/unra73d/x11-aura-go/internal/light"
	"github.com/unra73d/x11-aura-go/internal/sky"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"golang.org/x/image/draw"
	"golang.org/x/image/font/sfnt"
)

func readFile(path string) string { b, _ := os.ReadFile(path); return string(b) }

func dirExists(p string) bool { st, err := os.Stat(p); return err == nil && st.IsDir() }

func shortPath(p string) string {
	if h := conf.Home(); p == h || strings.HasPrefix(p, h+"/") {
		p = "~" + p[len(h):]
	}
	return printable(p)
}

func printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return '?'
	}, s)
}

// --- pictures ---

// look lists the pictures and the folders of a folder.
func look(dir string) (pictures, folders []string) {
	list, _ := os.ReadDir(dir)
	for _, e := range list {
		p := filepath.Join(dir, e.Name())
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		if dirExists(p) {
			folders = append(folders, p)
			continue
		}
		switch strings.ToLower(filepath.Ext(p)) {
		case ".png", ".jpg", ".jpeg":
			pictures = append(pictures, p)
		}
	}
	return pictures, folders
}

// thumbs are made in the background, the last wanted one first.
type thumbs struct {
	mu   sync.Mutex
	done map[string]*image.RGBA // nil while it is being made, or if it is not a picture
	want []string
	busy bool
}

// thumb returns a small picture, or nil if it is not ready yet.
func (w *window) thumb(path string) *image.RGBA {
	t := w.thumbs
	t.mu.Lock()
	defer t.mu.Unlock()
	img, ok := t.done[path]
	if ok {
		return img
	}
	t.done[path] = nil
	t.want = append(t.want, path)
	if !t.busy {
		t.busy = true
		go t.work(func() { w.posts <- func() {} })
	}
	return nil
}

func (w *window) forgetThumbs() {
	t := w.thumbs
	t.mu.Lock()
	defer t.mu.Unlock()
	t.want = nil
	for p, img := range t.done { // what was never made may be wanted later
		if img == nil || len(t.done) > 200 || sky.Is(p) { // the sky follows the theme
			delete(t.done, p)
		}
	}
}

func (t *thumbs) work(ready func()) {
	for {
		t.mu.Lock()
		n := len(t.want)
		if n == 0 {
			t.busy = false
			t.mu.Unlock()
			return
		}
		p := t.want[n-1]
		t.want = t.want[:n-1]
		t.mu.Unlock()
		img := smallPicture(p, image.Pt(thumbW, thumbH))
		t.mu.Lock()
		t.done[p] = img
		t.mu.Unlock()
		ready()
	}
}

// smallPicture reads a picture and cuts it to the shape of size.
func smallPicture(path string, size image.Point) *image.RGBA {
	if sky.Is(path) {
		theme, _ := conf.LoadTheme()
		return sky.Draw(path, sky.Own(), aura.Of(theme), size)
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	if c, _, err := image.DecodeConfig(f); err != nil || c.Width*c.Height > 100e6 || c.Width*c.Height == 0 {
		return nil
	}
	f.Seek(0, 0)
	src, _, err := image.Decode(f)
	if err != nil {
		return nil
	}
	b := src.Bounds()
	if b.Dx()*size.Y > b.Dy()*size.X {
		cut := (b.Dx() - b.Dy()*size.X/size.Y) / 2
		b.Min.X, b.Max.X = b.Min.X+cut, b.Max.X-cut
	} else {
		cut := (b.Dy() - b.Dx()*size.Y/size.X) / 2
		b.Min.Y, b.Max.Y = b.Min.Y+cut, b.Max.Y-cut
	}
	if b.Empty() {
		return nil
	}
	dst := image.NewRGBA(image.Rectangle{Max: size})
	draw.ApproxBiLinear.Scale(dst, dst.Rect, src, b, draw.Src, nil)
	return dst
}

// --- fonts ---

type fontFile struct{ family, path string }

// readFamily finds the name in a font file. Fonts without Latin letters have none here.
func readFamily(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	font, err := sfnt.ParseReaderAt(f)
	if err != nil {
		return ""
	}
	var b sfnt.Buffer
	for _, r := range "Aaz09" {
		if g, err := font.GlyphIndex(&b, r); err != nil || g == 0 {
			return ""
		}
	}
	name, err := font.Name(&b, sfnt.NameIDTypographicFamily)
	if err != nil || name == "" {
		name, _ = font.Name(&b, sfnt.NameIDFamily)
	}
	return strings.TrimSpace(name)
}

var otherStyles = []string{"bold", "italic", "oblique", "light", "thin", "black", "medium", "condensed", "extra", "heavy", "semi", "demi", "-bdita", "symbol", "d050000l"}

// fontFiles lists the regular font of each family.
var fontFiles = sync.OnceValue(func() (list []fontFile) {
	seen := map[string]bool{}
	for _, dir := range []string{filepath.Join(conf.Home(), ".fonts"), filepath.Join(conf.Home(), ".local/share/fonts"), "/usr/local/share/fonts", "/usr/share/fonts"} {
		filepath.WalkDir(dir, func(p string, e os.DirEntry, err error) error {
			low := strings.ToLower(filepath.Base(p))
			if ext := filepath.Ext(low); err != nil || e.IsDir() || ext != ".ttf" && ext != ".otf" ||
				slices.ContainsFunc(otherStyles, func(s string) bool { return strings.Contains(low, s) }) {
				return nil
			}
			if n := readFamily(p); n != "" && !seen[n] {
				seen[n] = true
				list = append(list, fontFile{n, p})
			}
			return nil
		})
	}
	slices.SortFunc(list, func(a, b fontFile) int { return cmp.Compare(strings.ToLower(a.family), strings.ToLower(b.family)) })
	return list
})

var fontNames = map[string]string{}

func fontName(path string) string {
	if path == "" {
		return "Automatic"
	}
	if fontNames[path] == "" {
		fontNames[path] = cmp.Or(readFamily(conf.Expand(path)), filepath.Base(path))
	}
	return fontNames[path]
}

func fontMenu(first choice, id func(fontFile) string) []choice {
	list := []choice{first}
	for _, f := range fontFiles() {
		list = append(list, choice{id: id(f), label: f.family, font: f.path})
	}
	return list
}

func chooseFont(w *window) {
	o := w.rows[w.sel].option
	w.popup = newMenu("Font", fontMenu(choice{id: "", label: "Automatic"}, func(f fontFile) string { return f.path }),
		func(w *window, c choice) { w.save(o, c.id) }).under(w.control, o.get())
}

// The font of GTK is a name with a size, such as Noto Sans 11.
func splitGTKFont(v string) (family, size string) {
	i := strings.LastIndexByte(v, ' ')
	if n, err := strconv.ParseFloat(v[i+1:], 64); err == nil && n > 0 {
		return strings.TrimSpace(v[:max(0, i)]), strconv.Itoa(int(n + .5))
	}
	return strings.TrimSpace(v), "11"
}

func gtkFontValue() string { return (&option{file: "session", key: "gtk_font"}).get() }

func gtkFontName(v string) string {
	family, _ := splitGTKFont(v)
	return cmp.Or(family, "Automatic")
}

func gtkFontSize() string { _, size := splitGTKFont(gtkFontValue()); return size }

func setGTKFontSize(size string) error {
	family, _ := splitGTKFont(gtkFontValue())
	return (&option{file: "session", key: "gtk_font"}).set(cmp.Or(family, "Sans") + " " + size)
}

func chooseGTKFont(w *window) {
	o := w.rows[w.sel].option
	family, size := splitGTKFont(o.get())
	w.popup = newMenu("Font of GTK programs", fontMenu(choice{id: "", label: "Automatic"}, func(f fontFile) string { return f.family }),
		func(w *window, c choice) {
			v := ""
			if c.id != "" {
				v = c.id + " " + size
			}
			w.save(o, v)
		}).under(w.control, family)
}

// --- whole themes ---

type preset struct{ name, background, text, accent, highlight string }

var themes = []preset{
	{"Midnight", "#181a20b0", "#eeeeee", "#8fc7ff", "#ffffff30"},
	{"Gothic", "#000000d0", "#f2f2f2", "#ffffff", "#ffffff2c"},
	{"Ash", "#1e1e1ed0", "#dcdcdc", "#a6a6a6", "#ffffff24"},
	{"Crypt", "#0b0b0dd8", "#d8d4cf", "#b3263a", "#ffffff22"},
	{"Raven", "#0c0a12d8", "#e6e1f0", "#8b7bb8", "#ffffff26"},
	{"North", "#2e3440d0", "#eceff4", "#88c0d0", "#ffffff28"},
	{"Moss", "#141a16d0", "#e4ebe4", "#7fb685", "#ffffff28"},
	{"Paper", "#f3f1ece8", "#1f1f1f", "#3a3a3a", "#00000022"},
	{"Bone", "#e6e6e6ec", "#101010", "#000000", "#00000026"},
}

func (p preset) values() [][2]string {
	return [][2]string{{"background", p.background}, {"text", p.text}, {"accent", p.accent}, {"highlight", p.highlight}}
}

// inUse reports whether the colours are the ones of the theme.
func (p preset) inUse(t conf.Theme) bool {
	c := func(s string) color.NRGBA { c, _ := conf.ParseColor(s); return c }
	return t.Background == c(p.background) && t.Text == c(p.text) && t.Accent == c(p.accent) && t.Highlight == c(p.highlight)
}

func (p preset) use() error {
	return save("theme", func(f *conf.File) {
		for _, v := range p.values() {
			f.Set(v[0], v[1])
		}
	}, false)
}

// mixed is a over b, both as solid colours; share is how much of b.
func mixed(a, b color.NRGBA, share uint8) color.NRGBA {
	return color.NRGBA{R: mix(b.R, a.R, share), G: mix(b.G, a.G, share), B: mix(b.B, a.B, share), A: 255}
}

func (w *window) drawPreset(img *image.RGBA, p preset, r image.Rectangle, use func()) {
	c := func(s string) color.NRGBA { c, _ := conf.ParseColor(s); return c }
	bg, text, accent, high := c(p.background), c(p.text), c(p.accent), c(p.highlight)
	hover := w.Spot(r, use)
	theme := w.real
	switch {
	case p.inUse(theme):
		ui.RoundRect(img, r.Inset(-3), 12, w.Accent)
		ui.RoundRect(img, r.Inset(-1), 10, w.Background)
	case hover:
		ui.RoundRect(img, r.Inset(-2), 11, w.Highlight)
	}
	ui.RoundRect(img, r, 9, ui.Fade(w.Text, 0x40))
	in := r.Inset(1)
	bg.A = 255
	ui.RoundRect(img, in, 8, bg)
	side := image.Rect(in.Min.X+7, in.Min.Y+8, in.Min.X+19, in.Max.Y-8)
	ui.RoundRect(img, side, 4, high)
	for i := range 3 {
		ui.RoundRect(img, image.Rect(side.Min.X+2, side.Min.Y+4+i*12, side.Max.X-2, side.Min.Y+12+i*12), 3, ui.Fade(text, uint8(0xd0-i*0x30)))
	}
	x := side.Max.X + 9
	w.Bold.Left(img, w.Bold.Clip(p.name, 13, in.Max.X-x-6), x, in.Min.Y+18, 13, text)
	ui.RoundRect(img, image.Rect(x, in.Max.Y-27, in.Max.X-9, in.Max.Y-21), 3, high)
	ui.RoundRect(img, image.Rect(x, in.Max.Y-15, x+(in.Max.X-9-x)*3/5, in.Max.Y-9), 3, accent)
}
