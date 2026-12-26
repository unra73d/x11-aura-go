package ui

import (
	"cmp"
	"io/fs"
	"slices"
	"sync"

	"image"
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Fonts reads glyphs from the file on demand, so the font is never held in memory.
type Fonts struct {
	font  *opentype.Font
	faces map[int]font.Face

	Cache  bool // keep drawn glyphs, for windows with much text
	glyphs map[glyphKey]*glyph
}

type glyphKey struct {
	px int
	r  rune
}

type glyph struct {
	mask    *image.Alpha
	at      image.Point // of the mask, from the pen
	advance fixed.Int26_6
}

// boldOf returns the bold font beside a regular one, or the same file if there is none.
func boldOf(path string) string {
	ext := filepath.Ext(path)
	name := strings.TrimSuffix(path, ext)
	for _, s := range []string{"-Regular", "-Roman", "-Book", "Regular", ""} {
		if base, ok := strings.CutSuffix(name, s); ok {
			for _, bold := range []string{"-Bold", "Bold", "-Demi"} {
				if _, err := os.Stat(base + bold + ext); err == nil {
					return base + bold + ext
				}
			}
		}
	}
	return path
}

// OpenFonts opens the given file or the bold one beside it, or else a system font in bold or regular weight.
func OpenFonts(path string, bold bool) *Fonts {
	fs := &Fonts{faces: map[int]font.Face{}}
	paths := []string{path}
	if bold && path != "" {
		paths = []string{boldOf(path), path}
	}
	for _, p := range paths {
		if fs.open(p) {
			return fs
		}
	}
	for _, p := range systemFonts(bold) {
		if fs.open(p) && fs.Has("Aa1я") {
			return fs
		}
	}
	return fs
}

func (fs *Fonts) open(path string) bool {
	if path == "" {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	if fs.font, err = opentype.ParseReaderAt(f); err != nil {
		f.Close()
		fs.font = nil
		return false
	}
	return true
}

// Has reports whether the font can show a text. Many fonts are only for one script.
func (fs *Fonts) Has(text string) bool {
	if fs.font == nil {
		return false
	}
	for _, r := range text {
		if i, err := fs.font.GlyphIndex(nil, r); err != nil || i == 0 {
			return false
		}
	}
	return true
}

// systemFonts lists the files that could be the font of the desktop, the best ones first. Each system has other folders.
var systemFonts = func() func(bool) []string {
	var all []string
	var once sync.Once
	return func(bold bool) []string {
		once.Do(func() {
			filepath.WalkDir("/usr/share/fonts", func(p string, d fs.DirEntry, err error) error {
				if err == nil && !d.IsDir() && strings.Contains(p, "Sans") && (strings.HasSuffix(p, ".ttf") || strings.HasSuffix(p, ".otf")) {
					all = append(all, p)
				}
				return nil
			})
		})
		first := []string{"NotoSans-Regular", "DejaVuSans", "LiberationSans-Regular", "Sans-Regular", ""}
		if bold {
			first = append([]string{"NotoSans-Bold", "NotoSans-SemiCondensedBold", "DejaVuSans-Bold", "LiberationSans-Bold", "Sans-Bold"}, first...)
		}
		rank := func(p string) int {
			name := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
			return slices.IndexFunc(first, func(f string) bool { return name == f || f == "" || f[0] == 'S' && strings.HasSuffix(name, f) })
		}
		list := slices.Clone(all)
		slices.SortStableFunc(list, func(a, b string) int { return cmp.Compare(rank(a), rank(b)) })
		return list
	}
}()

// kerned corrects the kerning of a face, which package opentype gives in units of the font.
type kerned struct {
	font.Face
	px, em int
}

func (k kerned) Kern(a, b rune) fixed.Int26_6 {
	units := float64(k.Face.Kern(a, b))
	return fixed.I(int(math.Round(units * float64(k.px) / float64(k.em))))
}

func (fs *Fonts) face(px int) font.Face {
	if fs.font == nil {
		return nil
	}
	f := fs.faces[px]
	if f == nil {
		of, err := opentype.NewFace(fs.font, &opentype.FaceOptions{Size: float64(px), DPI: 72, Hinting: font.HintingFull})
		if err != nil {
			return nil
		}
		f = kerned{of, px, int(fs.font.UnitsPerEm())}
		fs.faces[px] = f
	}
	return f
}

func (fs *Fonts) Width(s string, px int) int {
	f := fs.face(px)
	if f == nil {
		return 0
	}
	if fs.Cache {
		w := fixed.Int26_6(0)
		for _, r := range s {
			if g := fs.glyph(px, r); g != nil {
				w += g.advance
			}
		}
		return w.Ceil()
	}
	return font.MeasureString(f, s).Ceil()
}

// Clip shortens s with an ellipsis until it fits maxW.
func (fs *Fonts) Clip(s string, px, maxW int) string {
	if fs.Width(s, px) <= maxW {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && fs.Width(string(r)+"…", px) > maxW {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

// Center draws s with its middle at (cx, cy); px is lowered until it fits maxW.
func (fs *Fonts) Center(dst *image.RGBA, s string, cx, cy, px, maxW int, c color.Color) {
	for px > 7 && fs.Width(s, px) > maxW {
		px--
	}
	fs.Left(dst, s, cx-fs.Width(s, px)/2, cy, px, c)
}

// Left draws s starting at x, with its capitals centered on cy.
func (fs *Fonts) Left(dst *image.RGBA, s string, x, cy, px int, c color.Color) {
	f := fs.face(px)
	if f == nil {
		return
	}
	if fs.Cache {
		fs.leftCached(dst, s, x, cy, px, c)
		return
	}
	caps, _ := font.BoundString(f, "H")
	d := font.Drawer{Dst: dst, Src: image.NewUniform(c), Face: f}
	d.Dot = fixed.P(x, cy-caps.Min.Y.Round()/2)
	d.DrawString(s)
}

// RoundRect fills an antialiased rounded rectangle.
func RoundRect(dst *image.RGBA, r image.Rectangle, rad float64, c color.NRGBA) {
	rad = math.Min(rad, float64(min(r.Dx(), r.Dy()))/2)
	cx, cy := float64(r.Min.X+r.Max.X)/2, float64(r.Min.Y+r.Max.Y)/2
	hw, hh := float64(r.Dx())/2-rad, float64(r.Dy())/2-rad
	in := r.Intersect(dst.Rect)
	// Only the corners need care: the rest of a row is filled at once.
	edge := int(math.Ceil(rad))
	for y := in.Min.Y; y < in.Max.Y; y++ {
		from, to := in.Min.X, in.Max.X
		if y < r.Min.Y+edge || y >= r.Max.Y-edge {
			from, to = min(max(from, r.Min.X+edge), in.Max.X), max(min(to, r.Max.X-edge), in.Min.X)
			if from > to {
				from, to = in.Max.X, in.Max.X
			}
			dy := math.Max(math.Abs(float64(y)+.5-cy)-hh, 0)
			for x := in.Min.X; x < in.Max.X; x++ {
				if x == from {
					x = to
					if x >= in.Max.X {
						break
					}
				}
				dx := math.Max(math.Abs(float64(x)+.5-cx)-hw, 0)
				if cov := rad + .5 - math.Hypot(dx, dy); cov > 0 {
					Blend(dst, x, y, c, math.Min(cov, 1))
				}
			}
		}
		if from < to {
			fill(dst, from, to, y, c)
		}
	}
}

// Bordered fills a rounded rectangle with a faint line around it, so that a
// popup stands out from a window of the same colour.
func Bordered(dst *image.RGBA, r image.Rectangle, rad float64, c, text color.NRGBA) {
	text.A = 0x38
	RoundRect(dst, r, rad, c)
	line := image.NewRGBA(r)
	RoundRect(line, r, rad, text)
	in := r.Inset(1)
	for y := in.Min.Y; y < in.Max.Y; y++ { // cut out the inside
		for x := in.Min.X; x < in.Max.X; x++ {
			d := math.Hypot(math.Max(math.Abs(float64(x)+.5-float64(in.Min.X+in.Max.X)/2)-float64(in.Dx())/2+rad-1, 0),
				math.Max(math.Abs(float64(y)+.5-float64(in.Min.Y+in.Max.Y)/2)-float64(in.Dy())/2+rad-1, 0))
			if keep := 1 - math.Max(0, math.Min(1, rad-1+.5-d)); keep < 1 {
				p := line.Pix[line.PixOffset(x, y):][:4]
				for i := range p {
					p[i] = uint8(float64(p[i]) * keep)
				}
			}
		}
	}
	draw.Draw(dst, r, line, r.Min, draw.Over)
}

// fill blends one colour over a part of a row.
func fill(dst *image.RGBA, from, to, y int, c color.NRGBA) {
	row := dst.Pix[dst.PixOffset(from, y):][:4*(to-from)]
	if c.A == 255 {
		for i := 0; i < len(row); i += 4 {
			row[i], row[i+1], row[i+2], row[i+3] = c.R, c.G, c.B, 255
		}
		return
	}
	a := uint32(c.A)
	add := [4]uint32{uint32(c.R)*a + 127, uint32(c.G)*a + 127, uint32(c.B)*a + 127, 255*a + 127}
	for i := 0; i < len(row); i += 4 {
		for k := range add {
			row[i+k] = uint8((add[k] + uint32(row[i+k])*(255-a)) / 255)
		}
	}
}

func Blend(dst *image.RGBA, x, y int, c color.NRGBA, cov float64) {
	a := float64(c.A) / 255 * cov
	p := dst.Pix[dst.PixOffset(x, y):]
	for i, v := range [4]uint8{c.R, c.G, c.B, 255} {
		p[i] = uint8(float64(v)*a + float64(p[i])*(1-a) + .5)
	}
}

func DrawIcon(dst *image.RGBA, icon *image.RGBA, at image.Rectangle) {
	if at.Dx() == icon.Rect.Dx() {
		draw.Draw(dst, at, icon, image.Point{}, draw.Over)
	} else {
		draw.ApproxBiLinear.Scale(dst, at, icon, icon.Rect, draw.Over, nil)
	}
}

// LetterIcon stands in for an app that has no usable PNG icon.
func LetterIcon(fs *Fonts, name string, size int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	h := uint32(2166136261)
	for _, b := range []byte(name) {
		h = (h ^ uint32(b)) * 16777619
	}
	bg := color.NRGBA{uint8(60 + h%110), uint8(60 + h>>8%110), uint8(60 + h>>16%110), 255}
	RoundRect(img, img.Rect.Inset(size/12), float64(size)/5, bg)
	for _, r := range name {
		fs.Center(img, string(r), size/2, size/2, size/2, size, color.White)
		break
	}
	return img
}

// Fan draws the Wi-Fi sign: a dot at (cx, cy) with three arcs above it.
func Fan(dst *image.RGBA, cx, cy, size float64, c color.NRGBA) {
	half := size * .045
	for y := int(cy - size*.7); y < int(cy+size*.1); y++ {
		for x := int(cx - size/2); x < int(cx+size/2); x++ {
			dx, dy := float64(x)+.5-cx, cy-float64(y)-.5
			dist := math.Hypot(dx, dy)
			cov := size*.065 + .5 - dist
			for i := 1.; i <= 3; i++ {
				edge := (dy-math.Abs(dx))*math.Sqrt2/2 + half + .5 // arcs span 90 degrees
				cov = math.Max(cov, math.Min(half+.5-math.Abs(dist-size*.18*i), edge))
			}
			if cov > 0 && (image.Point{X: x, Y: y}).In(dst.Rect) {
				Blend(dst, x, y, c, math.Min(cov, 1))
			}
		}
	}
}

// Slash draws a diagonal line across r.
func Slash(dst *image.RGBA, r image.Rectangle, width float64, c color.NRGBA) {
	in := r.Inset(r.Dx() / 5)
	for y := in.Min.Y; y < in.Max.Y; y++ {
		for x := in.Min.X; x < in.Max.X; x++ {
			d := math.Abs(float64(x-in.Min.X)-float64(y-in.Min.Y)) / math.Sqrt2
			if cov := width/2 + .5 - d; cov > 0 && (image.Point{X: x, Y: y}).In(dst.Rect) {
				Blend(dst, x, y, c, math.Min(cov, 1))
			}
		}
	}
}

// Wrap breaks s into lines no wider than maxW. The last of max lines ends with an ellipsis if there is more.
func (fs *Fonts) Wrap(s string, px, maxW, max int) (lines []string) {
	for _, par := range strings.Split(strings.TrimSpace(s), "\n") {
		line := ""
		for _, word := range strings.Fields(par) {
			next := word
			if line != "" {
				next = line + " " + word
			}
			if fs.Width(next, px) <= maxW {
				line = next
				continue
			}
			if line != "" {
				lines = append(lines, line)
			}
			for fs.Width(word, px) > maxW && len(lines) <= max { // longer than a line
				r, n := []rune(word), 1
				for n < len(r) && fs.Width(string(r[:n+1]), px) <= maxW {
					n++
				}
				if n >= len(r) {
					break
				}
				lines, word = append(lines, string(r[:n])), string(r[n:])
			}
			line = word
			if len(lines) > max {
				break
			}
		}
		if line != "" {
			lines = append(lines, line)
		}
		if len(lines) > max {
			break
		}
	}
	if len(lines) > max {
		lines = lines[:max]
		lines[max-1] = fs.Clip(lines[max-1]+" …", px, maxW)
	}
	return lines
}

func (fs *Fonts) glyph(px int, r rune) *glyph {
	k := glyphKey{px, r}
	if g, ok := fs.glyphs[k]; ok {
		return g
	}
	if fs.glyphs == nil || len(fs.glyphs) > 3000 {
		fs.glyphs = map[glyphKey]*glyph{}
	}
	var g *glyph
	if at, mask, mp, advance, ok := fs.face(px).Glyph(fixed.Point26_6{}, r); ok {
		g = &glyph{mask: image.NewAlpha(image.Rectangle{Max: at.Size()}), at: at.Min, advance: advance}
		draw.Draw(g.mask, g.mask.Rect, mask, mp, draw.Src) // the face uses its own mask again
	}
	fs.glyphs[k] = g
	return g
}

func (fs *Fonts) leftCached(dst *image.RGBA, s string, x, cy, px int, c color.Color) {
	pen, src := fixed.I(x), image.NewUniform(c)
	if h := fs.glyph(px, 'H'); h != nil {
		cy -= h.at.Y / 2
	}
	for _, r := range s {
		g := fs.glyph(px, r)
		if g == nil {
			continue
		}
		at := g.mask.Rect.Add(image.Pt(pen.Round(), cy).Add(g.at))
		draw.DrawMask(dst, at, src, image.Point{}, g.mask, image.Point{}, draw.Over)
		pen += g.advance
	}
}

// Advance is how far a character moves the pen when the text is drawn with a cache.
func (fs *Fonts) Advance(r rune, px int) fixed.Int26_6 {
	if fs.font == nil {
		return 0
	}
	if g := fs.glyph(px, r); g != nil {
		return g.advance
	}
	return 0
}
