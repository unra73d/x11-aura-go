package ui

import (
	"encoding/xml"
	"errors"
	"image"
	"image/color"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/image/colornames"
	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/vector"
)

// This draws the part of SVG that icons use: shapes, paths, strokes, gradients,
// groups, transforms, clips and simple styles. Text, filters and masks are left out.

type node struct {
	name string
	attr map[string]string
	kids []*node
	text string
}

type matrix [6]float64 // a b c d e f, as in SVG

var identity = matrix{1, 0, 0, 1, 0, 0}

func (m matrix) mul(n matrix) matrix {
	return matrix{m[0]*n[0] + m[2]*n[1], m[1]*n[0] + m[3]*n[1], m[0]*n[2] + m[2]*n[3], m[1]*n[2] + m[3]*n[3],
		m[0]*n[4] + m[2]*n[5] + m[4], m[1]*n[4] + m[3]*n[5] + m[5]}
}

type pt struct{ x, y float64 }

func (m matrix) at(p pt) pt { return pt{m[0]*p.x + m[2]*p.y + m[4], m[1]*p.x + m[3]*p.y + m[5]} }

func (m matrix) inverse() (matrix, bool) {
	d := m[0]*m[3] - m[1]*m[2]
	if math.Abs(d) < 1e-12 {
		return m, false
	}
	return matrix{m[3] / d, -m[1] / d, -m[2] / d, m[0] / d, (m[2]*m[5] - m[3]*m[4]) / d, (m[1]*m[4] - m[0]*m[5]) / d}, true
}

// What a file can make us hold in memory is limited.
const (
	maxApart  = 8
	maxPoints = 1 << 18 // of one shape; a stroke takes hundreds of bytes for each
)

type svg struct {
	ids     map[string]*node
	rules   []cssRule
	img     *image.RGBA
	depth   int
	left    int // shapes that may still be drawn, so that a bad file ends
	apart   int // layers that are held at once, each as large as the picture
	parts   []Part
	thin    *Fonts
	regular *Fonts
	bold    *Fonts
}

type cssRule struct {
	selector string
	props    map[string]string
}

// Part is the box of an element that has an id, in the pixels of the picture.
type Part struct {
	ID   string
	Rect image.Rectangle
}

// DrawSVG draws an icon into a square.
func DrawSVG(r io.Reader, size int) (*image.RGBA, error) {
	root, err := parseSVG(r)
	if err != nil {
		return nil, err
	}
	img, _, _ := drawRoot(root, size)
	return img, nil
}

// DrawSVGWidget draws a widget picture of exactly w by h pixels, and gives the boxes of its ids.
func DrawSVGWidget(r io.Reader, w, h int, f FontSet) (*image.RGBA, []Part, error) {
	root, err := parseSVG(r)
	if err != nil {
		return nil, nil, err
	}
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	img, _, parts := drawRootSize(root, w, h, true, f)
	return img, parts, nil
}

var defaultFontsOnce sync.Once
var svgFonts FontSet

func defaultSVGFonts() FontSet {
	defaultFontsOnce.Do(func() {
		svgFonts = OpenFontSet("")
	})
	return svgFonts
}

// DrawSVGWhole draws a picture whose longer side gets the given size. It also tells the size that it asks for.
func DrawSVGWhole(r io.Reader, size int) (*image.RGBA, image.Point, error) {
	root, err := parseSVG(r)
	if err != nil {
		return nil, image.Point{}, err
	}
	img, box, _ := drawRoot(root, size)
	w, h := box.X, box.Y
	k := float64(size) / max(w, h)
	at := image.Rect(0, 0, min(size, max(1, int(w*k+.5))), min(size, max(1, int(h*k+.5))))
	at = at.Add(image.Pt((size-at.Dx())/2, (size-at.Dy())/2))
	cut := image.NewRGBA(image.Rect(0, 0, at.Dx(), at.Dy()))
	draw.Draw(cut, cut.Rect, img, at.Min, draw.Src)
	if v := length(root.attr["width"], 0); v > 0 && !strings.HasSuffix(root.attr["width"], "%") {
		w, h = v, v*h/w
	}
	return cut, image.Pt(max(1, int(w+.5)), max(1, int(h+.5))), nil
}

type extent struct{ X, Y float64 }

func drawRoot(root *node, size int) (*image.RGBA, extent, []Part) {
	return drawRootSize(root, size, size, false, FontSet{})
}

// drawRootSize draws root into outW by outH. with stretch, the viewBox fills the whole picture.
func drawRootSize(root *node, outW, outH int, stretch bool, f FontSet) (*image.RGBA, extent, []Part) {
	if f.Thin == nil || f.Regular == nil || f.Bold == nil {
		f = defaultSVGFonts()
	}
	s := &svg{ids: map[string]*node{}, img: image.NewRGBA(image.Rect(0, 0, outW, outH)), left: 20000, thin: f.Thin, regular: f.Regular, bold: f.Bold}
	s.index(root)
	w, h := length(root.attr["width"], 0), length(root.attr["height"], 0)
	box := numbers(root.attr["viewBox"])
	if len(box) != 4 || box[2] <= 0 || box[3] <= 0 {
		if w <= 0 || h <= 0 {
			w, h = float64(outW), float64(outH)
		}
		box = []float64{0, 0, w, h}
	}
	var m matrix
	if stretch {
		kx, ky := float64(outW)/box[2], float64(outH)/box[3]
		m = matrix{kx, 0, 0, ky, -box[0] * kx, -box[1] * ky}
	} else {
		k := float64(min(outW, outH)) / math.Max(box[2], box[3])
		m = matrix{k, 0, 0, k, (float64(outW)-box[2]*k)/2 - box[0]*k, (float64(outH)-box[3]*k)/2 - box[1]*k}
	}
	st := style{"fill": "black", "stroke": "none", "stroke-width": "1", "color": "#dddddd"}
	s.group(root, m, s.style(root, st), s.img)
	return s.img, extent{box[2], box[3]}, s.parts
}

func parseSVG(r io.Reader) (*node, error) {
	d := xml.NewDecoder(io.LimitReader(r, 8<<20))
	d.Strict = false
	d.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	var stack []*node
	for {
		t, err := d.Token()
		if err != nil {
			return nil, errors.New("this is not an SVG picture")
		}
		switch t := t.(type) {
		case xml.StartElement:
			n := &node{name: t.Name.Local, attr: map[string]string{}}
			for _, a := range t.Attr {
				n.attr[a.Name.Local] = strings.TrimSpace(a.Value)
			}
			if len(stack) == 0 && n.name != "svg" || len(stack) > 200 {
				return nil, errors.New("this is not an SVG picture")
			}
			if len(stack) > 0 {
				p := stack[len(stack)-1]
				p.kids = append(p.kids, n)
			}
			stack = append(stack, n)
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text += string(t)
			}
		case xml.EndElement:
			if len(stack) == 1 {
				return stack[0], nil
			}
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
}

var (
	cssComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	cssBlock   = regexp.MustCompile(`(?s)([^{}]+)\{([^{}]*)\}`)
)

func (s *svg) index(n *node) {
	if id := n.attr["id"]; id != "" && s.ids[id] == nil {
		s.ids[id] = n
	}
	if n.name == "style" {
		for _, m := range cssBlock.FindAllStringSubmatch(cssComment.ReplaceAllString(n.text, ""), -1) {
			p := properties(m[2]) // once: the list of selectors can be long, and so can this
			for _, sel := range strings.Split(m[1], ",") {
				s.rules = append(s.rules, cssRule{strings.TrimSpace(sel), p})
			}
		}
	}
	for _, k := range n.kids {
		s.index(k)
	}
}

func properties(text string) map[string]string {
	p := map[string]string{}
	for _, d := range strings.Split(text, ";") {
		if k, v, ok := strings.Cut(d, ":"); ok {
			p[strings.TrimSpace(k)] = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(v), "!important"))
		}
	}
	return p
}

// style holds the properties that shapes inherit.
type style map[string]string

var inherited = []string{"fill", "stroke", "stroke-width", "color", "fill-opacity", "stroke-opacity", "fill-rule",
	"stroke-linecap", "stroke-linejoin", "visibility", "stroke-miterlimit",
	"font-size", "font-weight", "text-anchor", "dominant-baseline"}

// own gives the properties of one element: attributes, then rules, then the style attribute.
func (s *svg) own(n *node) map[string]string {
	p := map[string]string{}
	for k, v := range n.attr {
		p[k] = v
	}
	for _, r := range s.rules {
		sel := strings.TrimPrefix(r.selector, n.name)
		if sel == "" || sel == "*" || sel == "#"+n.attr["id"] && n.attr["id"] != "" ||
			strings.HasPrefix(sel, ".") && slices.Contains(strings.Fields(n.attr["class"]), sel[1:]) {
			for k, v := range r.props {
				p[k] = v
			}
		}
	}
	for k, v := range properties(n.attr["style"]) {
		p[k] = v
	}
	return p
}

func (s *svg) style(n *node, parent style) style {
	st := style{}
	for k, v := range parent {
		st[k] = v
	}
	own := s.own(n)
	for _, k := range inherited {
		if v, ok := own[k]; ok && v != "inherit" {
			if v == "currentColor" && k == "color" {
				continue
			}
			st[k] = v
		}
	}
	return st
}

func (s *svg) group(n *node, m matrix, st style, to *image.RGBA) (image.Rectangle, bool) {
	var box image.Rectangle
	has := false
	for _, k := range n.kids {
		if b, ok := s.element(k, m, st, to); ok {
			box, has = unionBox(box, has, b), true
		}
	}
	return box, has
}

func unionBox(a image.Rectangle, has bool, b image.Rectangle) image.Rectangle {
	if !has {
		return b
	}
	return a.Union(b)
}

// bounds turns two corners in picture pixels into a box.
func bounds(lo, hi pt) image.Rectangle {
	return image.Rect(int(math.Floor(lo.x)), int(math.Floor(lo.y)), int(math.Ceil(hi.x)), int(math.Ceil(hi.y)))
}

func (s *svg) element(n *node, m matrix, parent style, to *image.RGBA) (bbox image.Rectangle, has bool) {
	if s.left--; s.left < 0 || s.depth > 40 {
		return
	}
	s.depth++
	defer func() { s.depth-- }()
	own := s.own(n)
	if own["display"] == "none" {
		return
	}
	st := s.style(n, parent)
	m = m.mul(transform(own["transform"]))
	target := to
	alpha := clamp(fraction(own["opacity"], 1))
	if alpha <= 0 {
		return
	}
	id := n.attr["id"]
	part := -1
	if id != "" {
		part = len(s.parts)
		s.parts = append(s.parts, Part{ID: id})
	}
	var clip *node
	if id, ok := strings.CutPrefix(own["clip-path"], "url("); ok {
		id, _, _ = strings.Cut(id, ")")
		if clip = s.ids[strings.TrimPrefix(strings.Trim(id, `"' `), "#")]; clip != nil && (clip.name != "clipPath" || clip.attr["clipPathUnits"] == "objectBoundingBox") {
			clip = nil
		}
	}
	// What is half transparent or cut out is drawn apart and then mixed in.
	if (alpha < 1 || clip != nil) && s.apart < maxApart {
		target = image.NewRGBA(to.Rect)
		s.apart++
		defer func() {
			s.apart--
			mask := image.NewAlpha(to.Rect)
			if clip != nil {
				shape := image.NewRGBA(to.Rect)
				s.group(clip, m.mul(transform(clip.attr["transform"])), style{"fill": "black", "stroke": "none"}, shape)
				for i := range mask.Pix {
					mask.Pix[i] = uint8(float64(shape.Pix[i*4+3])*alpha + .5)
				}
			} else {
				draw.Draw(mask, mask.Rect, image.NewUniform(color.Alpha{A: uint8(alpha*255 + .5)}), image.Point{}, draw.Src)
			}
			draw.DrawMask(to, to.Rect, target, image.Point{}, mask, image.Point{}, draw.Over)
		}()
	}
	switch n.name {
	case "g", "a", "switch":
		bbox, has = s.group(n, m, st, target)
	case "svg":
		bbox, has = s.group(n, m.mul(matrix{1, 0, 0, 1, length(n.attr["x"], 0), length(n.attr["y"], 0)}), st, target)
	case "use":
		if o := s.ids[strings.TrimPrefix(n.attr["href"], "#")]; o != nil {
			um := m.mul(matrix{1, 0, 0, 1, length(n.attr["x"], 0), length(n.attr["y"], 0)})
			if o.name == "symbol" {
				if b := numbers(o.attr["viewBox"]); len(b) == 4 && b[2] > 0 && b[3] > 0 {
					w, h := length(n.attr["width"], b[2]), length(n.attr["height"], b[3])
					k := math.Min(w/b[2], h/b[3])
					um = um.mul(matrix{k, 0, 0, k, -b[0] * k, -b[1] * k})
				}
				bbox, has = s.group(o, um, s.style(o, st), target)
			} else {
				bbox, has = s.element(o, um, st, target)
			}
		}
	case "text":
		bbox, has = s.text(n, m, st, target)
	default:
		if p := outline(n); len(p) > 0 {
			bbox, has = s.shapeBox(p, m, st)
			if has && st["visibility"] != "hidden" {
				s.shape(p, m, st, target)
			}
		}
	}
	if part >= 0 {
		if has {
			s.parts[part].Rect = bbox
		} else if id != "" && n.name == "rect" {
			// an empty rect marks a place that still reacts
			own := s.own(n)
			if r := shapeRect(n, m); !r.Empty() {
				s.parts[part].Rect = r
			}
			_ = own
		}
	}
	return
}

// shapeRect is the box of a rect after its transform, even if it is empty.
func shapeRect(n *node, m matrix) image.Rectangle {
	if n.name != "rect" {
		return image.Rectangle{}
	}
	x, y := length(n.attr["x"], 0), length(n.attr["y"], 0)
	w, h := length(n.attr["width"], 0), length(n.attr["height"], 0)
	if w <= 0 || h <= 0 {
		return image.Rectangle{}
	}
	pts := []pt{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}}
	lo, hi := pt{math.Inf(1), math.Inf(1)}, pt{math.Inf(-1), math.Inf(-1)}
	for _, p := range pts {
		q := m.at(p)
		lo, hi = pt{math.Min(lo.x, q.x), math.Min(lo.y, q.y)}, pt{math.Max(hi.x, q.x), math.Max(hi.y, q.y)}
	}
	return bounds(lo, hi)
}

func (s *svg) shapeBox(lines []line, m matrix, st style) (image.Rectangle, bool) {
	lo, hi := pt{math.Inf(1), math.Inf(1)}, pt{math.Inf(-1), math.Inf(-1)}
	found := false
	for _, l := range lines {
		for _, p := range l.pts {
			q := m.at(p)
			lo, hi = pt{math.Min(lo.x, q.x), math.Min(lo.y, q.y)}, pt{math.Max(hi.x, q.x), math.Max(hi.y, q.y)}
			found = true
		}
	}
	if !found {
		return image.Rectangle{}, false
	}
	width := length(st["stroke-width"], 1)
	if st["stroke"] != "none" && st["stroke"] != "" && width > 0 {
		scale := math.Sqrt(math.Abs(m[0]*m[3] - m[1]*m[2]))
		pad := width * scale / 2
		lo, hi = pt{lo.x - pad, lo.y - pad}, pt{hi.x + pad, hi.y + pad}
	}
	return bounds(lo, hi), true
}

func (s *svg) textColor(st style) color.NRGBA {
	v := st["fill"]
	if v == "none" {
		return color.NRGBA{}
	}
	if v == "currentColor" {
		v = st["color"]
	}
	if id, ok := strings.CutPrefix(v, "url("); ok {
		id, rest, _ := strings.Cut(id, ")")
		id = strings.TrimPrefix(strings.Trim(id, `"' `), "#")
		if g := s.ids[id]; g != nil {
			for _, k := range g.kids {
				if k.name == "stop" {
					o := s.own(k)
					cv := o["stop-color"]
					if cv == "currentColor" {
						cv = st["color"]
					}
					if c, ok := svgColor(cv); ok {
						return c
					}
				}
			}
		}
		v = strings.TrimSpace(rest)
	}
	c, ok := svgColor(v)
	if !ok {
		c = color.NRGBA{A: 255}
	}
	a := clamp(fraction(st["fill-opacity"], 1))
	c.A = uint8(float64(c.A)*a + .5)
	return c
}

// faceOf picks the face for an SVG font-weight: bold or 600 and up, thin or 300 and down, else regular.
func (s *svg) faceOf(weight string) *Fonts {
	switch w := strings.ToLower(strings.TrimSpace(weight)); {
	case w == "bold":
		return s.bold
	case w == "lighter":
		return s.thin
	default:
		n, err := strconv.Atoi(w)
		if err != nil {
			return s.regular
		}
		switch {
		case n >= 600:
			return s.bold
		case n <= 300:
			return s.thin
		}
		return s.regular
	}
}

func (s *svg) text(n *node, m matrix, st style, to *image.RGBA) (image.Rectangle, bool) {
	text := n.text
	if strings.TrimSpace(text) == "" {
		return image.Rectangle{}, false
	}
	if !strings.Contains(text, "\n") {
		text = strings.TrimSpace(text)
	}
	x, y := length(n.attr["x"], 0), length(n.attr["y"], 0)
	fontSz := length(st["font-size"], 16)
	if fontSz <= 0 {
		return image.Rectangle{}, false
	}
	p := m.at(pt{x, y})
	scale := math.Sqrt(math.Abs(m[0]*m[3] - m[1]*m[2]))
	px := int(math.Round(fontSz * scale))
	if px < 1 {
		return image.Rectangle{}, false
	}
	fonts := s.faceOf(st["font-weight"])
	if fonts == nil || fonts.font == nil {
		return image.Rectangle{}, false
	}
	anchor := st["text-anchor"]
	central := st["dominant-baseline"] == "central"
	c := s.textColor(st)
	if c.A == 0 {
		return image.Rectangle{}, false
	}
	w := fonts.Width(text, px)
	left := p.x
	switch anchor {
	case "middle":
		left -= float64(w) / 2
	case "end":
		left -= float64(w)
	}
	caps, _ := font.BoundString(fonts.face(px), "H")
	capH := caps.Max.Y.Round() - caps.Min.Y.Round()
	if capH <= 0 {
		capH = px * 3 / 4
	}
	leftI := int(math.Round(left))
	cy := p.y
	if central {
		cy = p.y
	} else {
		cy = p.y - float64(capH)/2
	}
	fonts.Left(to, text, leftI, int(math.Round(cy)), px, c)
	top, bottom := p.y-float64(capH)/2, p.y+float64(capH)/2
	if !central {
		top, bottom = p.y-float64(capH), p.y+float64(px)/4
	}
	box := bounds(pt{left, top}, pt{left + float64(w), bottom})
	// a text element that is only used as a click target may have no fill; still record its place
	if box.Empty() {
		return image.Rectangle{}, false
	}
	return box, true
}

// --- shapes ---

type line struct {
	pts    []pt
	closed bool
}

func outline(n *node) []line {
	f := func(k string) float64 { return length(n.attr[k], 0) }
	switch n.name {
	case "path":
		return parsePath(n.attr["d"])
	case "rect":
		x, y, w, h := f("x"), f("y"), f("width"), f("height")
		rx, ry := length(n.attr["rx"], -1), length(n.attr["ry"], -1)
		if rx < 0 {
			rx = math.Max(ry, 0)
		}
		if ry < 0 {
			ry = rx
		}
		rx, ry = math.Min(rx, w/2), math.Min(ry, h/2)
		if w <= 0 || h <= 0 {
			return nil
		}
		if rx <= 0 || ry <= 0 {
			return []line{{[]pt{{x, y}, {x + w, y}, {x + w, y + h}, {x, y + h}}, true}}
		}
		l := line{closed: true}
		for i, c := range []pt{{x + w - rx, y + ry}, {x + w - rx, y + h - ry}, {x + rx, y + h - ry}, {x + rx, y + ry}} {
			for k := 0; k <= 12; k++ {
				a := math.Pi/2*float64(i-1) + math.Pi/24*float64(k)
				l.pts = append(l.pts, pt{c.x + rx*math.Cos(a), c.y + ry*math.Sin(a)})
			}
		}
		return []line{l}
	case "circle", "ellipse":
		rx, ry := f("rx"), f("ry")
		if n.name == "circle" {
			rx, ry = f("r"), f("r")
		}
		if rx <= 0 || ry <= 0 {
			return nil
		}
		l := line{closed: true}
		for k := range 64 {
			a := math.Pi / 32 * float64(k)
			l.pts = append(l.pts, pt{f("cx") + rx*math.Cos(a), f("cy") + ry*math.Sin(a)})
		}
		return []line{l}
	case "line":
		return []line{{[]pt{{f("x1"), f("y1")}, {f("x2"), f("y2")}}, false}}
	case "polyline", "polygon":
		v := numbers(n.attr["points"])
		v = v[:min(len(v), 2*maxPoints)]
		l := line{closed: n.name == "polygon"}
		for i := 0; i+1 < len(v); i += 2 {
			l.pts = append(l.pts, pt{v[i], v[i+1]})
		}
		return []line{l}
	}
	return nil
}

// scanner reads the numbers and letters of path data, which may stick together.
type scanner struct {
	s string
	i int
}

func (c *scanner) space() {
	for c.i < len(c.s) && strings.IndexByte(" ,\t\r\n", c.s[c.i]) >= 0 {
		c.i++
	}
}

func (c *scanner) number() (float64, bool) {
	c.space()
	from, dot, exp := c.i, false, false
	for ; c.i < len(c.s); c.i++ {
		b := c.s[c.i]
		switch {
		case b >= '0' && b <= '9':
		case b == '.' && !dot && !exp:
			dot = true
		case (b == 'e' || b == 'E') && !exp && c.i > from:
			exp = true
		case (b == '-' || b == '+') && (c.i == from || c.s[c.i-1] == 'e' || c.s[c.i-1] == 'E'):
		default:
			v, err := strconv.ParseFloat(c.s[from:c.i], 64)
			return v, err == nil
		}
	}
	v, err := strconv.ParseFloat(c.s[from:], 64)
	return v, err == nil
}

func (c *scanner) flag() (bool, bool) {
	c.space()
	if c.i < len(c.s) && (c.s[c.i] == '0' || c.s[c.i] == '1') {
		c.i++
		return c.s[c.i-1] == '1', true
	}
	return false, false
}

func numbers(s string) (l []float64) {
	c := &scanner{s: s}
	for {
		v, ok := c.number()
		if !ok {
			return l
		}
		l = append(l, v)
	}
}

func parsePath(d string) (all []line) {
	c := &scanner{s: d}
	var cur line
	var at, start, ctrl pt
	var cmd, last byte
	points := 0
	flush := func() {
		if len(cur.pts) > 0 {
			all = append(all, cur)
		}
		cur = line{}
	}
	to := func(p pt) {
		if len(cur.pts) == 0 {
			cur.pts = append(cur.pts, at)
		}
		cur.pts = append(cur.pts, p)
		at = p
		points++
	}
	cubic := func(a, b, e pt) {
		p := at
		n := 4 + int(math.Min(28, math.Sqrt(math.Hypot(a.x-p.x, a.y-p.y)+math.Hypot(b.x-a.x, b.y-a.y)+math.Hypot(e.x-b.x, e.y-b.y))*2))
		for i := 1; i <= n; i++ {
			t := float64(i) / float64(n)
			u := 1 - t
			to(pt{u*u*u*p.x + 3*u*u*t*a.x + 3*u*t*t*b.x + t*t*t*e.x, u*u*u*p.y + 3*u*u*t*a.y + 3*u*t*t*b.y + t*t*t*e.y})
		}
	}
	for range 200000 {
		c.space()
		if c.i >= len(c.s) || points >= maxPoints {
			break
		}
		if b := c.s[c.i]; b >= 'A' && b <= 'Z' || b >= 'a' && b <= 'z' {
			cmd = b
			c.i++
		} else if cmd == 'M' {
			cmd = 'L'
		} else if cmd == 'm' {
			cmd = 'l'
		} else if cmd == 0 || cmd == 'z' || cmd == 'Z' {
			break
		}
		rel := cmd >= 'a'
		var v [6]float64
		ok := true
		read := func(n int) {
			for i := range n {
				var good bool
				v[i], good = c.number()
				ok = ok && good
			}
		}
		p := func(i int) pt {
			if rel {
				return pt{at.x + v[i], at.y + v[i+1]}
			}
			return pt{v[i], v[i+1]}
		}
		mirror := func(kinds string) pt {
			if strings.IndexByte(kinds, last|0x20) >= 0 {
				return pt{2*at.x - ctrl.x, 2*at.y - ctrl.y}
			}
			return at
		}
		switch cmd | 0x20 {
		case 'm':
			if read(2); ok {
				q := p(0)
				flush()
				at, start = q, q
			}
		case 'l':
			if read(2); ok {
				to(p(0))
			}
		case 'h':
			if read(1); ok {
				x := v[0]
				if rel {
					x += at.x
				}
				to(pt{x, at.y})
			}
		case 'v':
			if read(1); ok {
				y := v[0]
				if rel {
					y += at.y
				}
				to(pt{at.x, y})
			}
		case 'c':
			if read(6); ok {
				a, b, e := p(0), p(2), p(4)
				cubic(a, b, e)
				ctrl = b
			}
		case 's':
			if read(4); ok {
				a, b, e := mirror("cs"), p(0), p(2)
				cubic(a, b, e)
				ctrl = b
			}
		case 'q', 't':
			var q, e pt
			if cmd|0x20 == 'q' {
				read(4)
				q, e = p(0), p(2)
			} else {
				read(2)
				q, e = mirror("qt"), p(0)
			}
			if ok {
				s := at
				cubic(pt{s.x + (q.x-s.x)*2/3, s.y + (q.y-s.y)*2/3}, pt{e.x + (q.x-e.x)*2/3, e.y + (q.y-e.y)*2/3}, e)
				ctrl = q
			}
		case 'a':
			read(3)
			large, ok1 := c.flag()
			sweep, ok2 := c.flag()
			rx, ry, turn := math.Abs(v[0]), math.Abs(v[1]), v[2]
			read(2)
			if ok = ok && ok1 && ok2; ok {
				arc(at, p(0), rx, ry, turn*math.Pi/180, large, sweep, to)
			}
		case 'z':
			cur.closed = true
			flush()
			at = start
		default:
			ok = false
		}
		if !ok {
			break // like browsers: what was good so far is drawn
		}
		last = cmd
	}
	flush()
	return all
}

// arc turns the end points of an SVG arc into its centre, and follows it.
func arc(a, b pt, rx, ry, turn float64, large, sweep bool, to func(pt)) {
	if rx == 0 || ry == 0 || a == b {
		to(b)
		return
	}
	sin, cos := math.Sincos(turn)
	dx, dy := (a.x-b.x)/2, (a.y-b.y)/2
	x, y := cos*dx+sin*dy, -sin*dx+cos*dy
	if l := x*x/(rx*rx) + y*y/(ry*ry); l > 1 {
		rx, ry = rx*math.Sqrt(l), ry*math.Sqrt(l)
	}
	k := math.Sqrt(math.Max(0, (rx*rx*ry*ry-rx*rx*y*y-ry*ry*x*x)/(rx*rx*y*y+ry*ry*x*x)))
	if large == sweep {
		k = -k
	}
	cx, cy := k*rx*y/ry, -k*ry*x/rx
	mx, my := cos*cx-sin*cy+(a.x+b.x)/2, sin*cx+cos*cy+(a.y+b.y)/2
	from := math.Atan2((y-cy)/ry, (x-cx)/rx)
	till := math.Atan2((-y-cy)/ry, (-x-cx)/rx)
	d := till - from
	if sweep && d < 0 {
		d += 2 * math.Pi
	} else if !sweep && d > 0 {
		d -= 2 * math.Pi
	}
	n := 2 + int(math.Abs(d)*10)
	for i := 1; i < n; i++ {
		s, c := math.Sincos(from + d*float64(i)/float64(n))
		to(pt{mx + cos*rx*c - sin*ry*s, my + sin*rx*c + cos*ry*s})
	}
	to(b)
}

// --- painting ---

func (s *svg) shape(lines []line, m matrix, st style, to *image.RGBA) {
	lo, hi := pt{math.Inf(1), math.Inf(1)}, pt{math.Inf(-1), math.Inf(-1)}
	for _, l := range lines {
		for _, p := range l.pts {
			lo, hi = pt{math.Min(lo.x, p.x), math.Min(lo.y, p.y)}, pt{math.Max(hi.x, p.x), math.Max(hi.y, p.y)}
		}
	}
	if src := s.paint(st["fill"], st, fraction(st["fill-opacity"], 1), m, lo, hi); src != nil {
		var polys [][]pt
		for _, l := range lines {
			q := make([]pt, len(l.pts))
			for i, p := range l.pts {
				q[i] = m.at(p)
			}
			polys = append(polys, q)
		}
		if st["fill-rule"] == "evenodd" {
			polys = evenOdd(polys)
		}
		fillPolys(to, polys, src)
	}
	width := length(st["stroke-width"], 1)
	if src := s.paint(st["stroke"], st, fraction(st["stroke-opacity"], 1), m, lo, hi); src != nil && width > 0 {
		mask := image.NewAlpha(to.Rect)
		for _, q := range strokePolys(lines, width/2, st["stroke-linecap"], st["stroke-linejoin"], length(st["stroke-miterlimit"], 4)) {
			for i := range q {
				q[i] = m.at(q[i])
			}
			addMask(mask, q)
		}
		draw.DrawMask(to, to.Rect, src, image.Point{}, mask, image.Point{}, draw.Over)
	}
}

// fillPolys fills by the nonzero rule, which is how the rasterizer adds areas up.
func fillPolys(to *image.RGBA, polys [][]pt, src image.Image) {
	r := vector.NewRasterizer(to.Rect.Dx(), to.Rect.Dy())
	trace(r, polys)
	r.Draw(to, to.Rect, src, image.Point{})
}

func trace(r *vector.Rasterizer, polys [][]pt) {
	for _, q := range polys {
		if len(q) < 2 {
			continue
		}
		f := func(p pt) (float32, float32) { return float32(limit(p.x)), float32(limit(p.y)) }
		x, y := f(q[0])
		r.MoveTo(x, y)
		for _, p := range q[1:] {
			x, y = f(p)
			r.LineTo(x, y)
		}
		r.ClosePath()
	}
}

func limit(v float64) float64 { return math.Max(-5000, math.Min(5000, v)) }

// addMask adds a polygon to a mask, so that parts of a stroke that overlap are not darker.
func addMask(mask *image.Alpha, q []pt) {
	lo, hi := pt{math.Inf(1), math.Inf(1)}, pt{math.Inf(-1), math.Inf(-1)}
	for _, p := range q {
		lo, hi = pt{math.Min(lo.x, p.x), math.Min(lo.y, p.y)}, pt{math.Max(hi.x, p.x), math.Max(hi.y, p.y)}
	}
	b := image.Rect(int(math.Floor(limit(lo.x))), int(math.Floor(limit(lo.y))), int(math.Ceil(limit(hi.x)))+1, int(math.Ceil(limit(hi.y)))+1).Intersect(mask.Rect)
	if b.Empty() {
		return
	}
	r := vector.NewRasterizer(b.Dx(), b.Dy())
	r.DrawOp = draw.Src
	shifted := make([]pt, len(q))
	for i, p := range q {
		shifted[i] = pt{p.x - float64(b.Min.X), p.y - float64(b.Min.Y)}
	}
	trace(r, [][]pt{shifted})
	part := image.NewAlpha(image.Rect(0, 0, b.Dx(), b.Dy()))
	r.Draw(part, part.Rect, image.Opaque, image.Point{})
	for y := range b.Dy() {
		for x := range b.Dx() {
			i := mask.PixOffset(b.Min.X+x, b.Min.Y+y)
			// Neighbours that touch add up, and never beyond full.
			mask.Pix[i] = uint8(min(255, int(mask.Pix[i])+int(part.Pix[y*part.Stride+x])))
		}
	}
}

// evenOdd turns the direction of rings around, so that the nonzero rule leaves the holes of the even-odd rule.
func evenOdd(polys [][]pt) [][]pt {
	area := func(q []pt) (a float64) {
		for i, p := range q {
			n := q[(i+1)%len(q)]
			a += p.x*n.y - n.x*p.y
		}
		return a
	}
	inside := func(p pt, q []pt) bool {
		in := false
		for i, a := range q {
			b := q[(i+1)%len(q)]
			if (a.y > p.y) != (b.y > p.y) && p.x < (b.x-a.x)*(p.y-a.y)/(b.y-a.y)+a.x {
				in = !in
			}
		}
		return in
	}
	for i, q := range polys {
		if len(q) < 3 {
			continue
		}
		depth := 0
		for k, o := range polys {
			if k != i && len(o) > 2 && inside(q[0], o) {
				depth++
			}
		}
		if (area(q) > 0) != (depth%2 == 0) {
			polys[i] = slices.Clone(q)
			slices.Reverse(polys[i])
		}
	}
	return polys
}

// strokePolys makes a line with a width: a box for each part, and a piece for each corner.
func strokePolys(lines []line, r float64, capKind, join string, miter float64) (out [][]pt) {
	round := func(c pt) {
		var q []pt
		for k := range 24 {
			s, co := math.Sincos(math.Pi / 12 * float64(k))
			q = append(q, pt{c.x + r*co, c.y + r*s})
		}
		out = append(out, q)
	}
	for _, l := range lines {
		var p []pt
		for _, q := range l.pts { // without points that repeat
			if len(p) == 0 || math.Hypot(q.x-p[len(p)-1].x, q.y-p[len(p)-1].y) > 1e-6 {
				p = append(p, q)
			}
		}
		if l.closed && len(p) > 1 && math.Hypot(p[0].x-p[len(p)-1].x, p[0].y-p[len(p)-1].y) <= 1e-6 {
			p = p[:len(p)-1]
		}
		if len(p) == 1 {
			if capKind == "round" {
				round(p[0])
			}
			continue
		}
		n := len(p) - 1
		if l.closed && len(p) > 2 {
			n = len(p)
		}
		dir := func(i int) pt {
			a, b := p[i%len(p)], p[(i+1)%len(p)]
			d := math.Hypot(b.x-a.x, b.y-a.y)
			return pt{(b.x - a.x) / d, (b.y - a.y) / d}
		}
		for i := range n {
			a, b, d := p[i], p[(i+1)%len(p)], dir(i)
			if n != len(p) && capKind == "square" {
				if i == 0 {
					a = pt{a.x - d.x*r, a.y - d.y*r}
				}
				if i == n-1 {
					b = pt{b.x + d.x*r, b.y + d.y*r}
				}
			}
			o := pt{-d.y * r, d.x * r}
			out = append(out, []pt{{a.x + o.x, a.y + o.y}, {b.x + o.x, b.y + o.y}, {b.x - o.x, b.y - o.y}, {a.x - o.x, a.y - o.y}})
			if i == n-1 && n != len(p) {
				break
			}
			// The corner between this part and the next one.
			e := dir(i + 1)
			turn := d.x*e.y - d.y*e.x
			if math.Abs(turn) < 1e-4 && d.x*e.x+d.y*e.y > 0 {
				continue
			}
			c := p[(i+1)%len(p)]
			if join == "round" {
				round(c)
				continue
			}
			side := 1.
			if turn > 0 {
				side = -1
			}
			u, v := pt{c.x - d.y*r*side, c.y + d.x*r*side}, pt{c.x - e.y*r*side, c.y + e.x*r*side}
			q := []pt{c, u, v}
			half := math.Sqrt(math.Max(0, (1+d.x*e.x+d.y*e.y)/2))
			if join != "bevel" && half > 1e-6 && 1/half <= miter {
				t := r * math.Tan(math.Acos(math.Min(1, half)))
				q = []pt{c, u, {u.x + d.x*t, u.y + d.y*t}, v}
			}
			out = append(out, q)
		}
		if n != len(p) && capKind == "round" {
			round(p[0])
			round(p[len(p)-1])
		}
	}
	return out
}

// paint makes the source of a fill: a colour or a gradient. nil draws nothing.
func (s *svg) paint(v string, st style, alpha float64, m matrix, lo, hi pt) image.Image {
	alpha = clamp(alpha)
	if v == "context-fill" || v == "context-stroke" {
		v = "currentColor"
	}
	if v == "currentColor" {
		v = st["color"]
	}
	if id, ok := strings.CutPrefix(v, "url("); ok {
		id, rest, _ := strings.Cut(id, ")")
		id = strings.TrimPrefix(strings.Trim(id, `"' `), "#")
		if g := s.ids[id]; g != nil {
			if p := s.gradient(g, st, alpha, m, lo, hi); p != nil {
				return p
			}
		}
		v = strings.TrimSpace(rest)
	}
	c, ok := svgColor(v)
	if !ok || alpha == 0 {
		return nil
	}
	c.A = uint8(float64(c.A)*alpha + .5)
	return image.NewUniform(c)
}

type stop struct {
	at float64
	c  color.NRGBA
}

type gradient struct {
	inv    matrix // from the picture to the space of the gradient
	stops  []stop
	radial bool
	a, b   pt // the line, or the centre and the focus
	r      float64
	spread string
}

func (s *svg) gradient(g *node, st style, alpha float64, m matrix, lo, hi pt) image.Image {
	if g.name != "linearGradient" && g.name != "radialGradient" {
		return nil
	}
	// Attributes and stops can come from other gradients.
	attr := map[string]string{}
	var stops []*node
	for n, i := g, 0; n != nil && i < 10; n, i = s.ids[strings.TrimPrefix(n.attr["href"], "#")], i+1 {
		for k, v := range n.attr {
			if _, ok := attr[k]; !ok {
				attr[k] = v
			}
		}
		if len(stops) == 0 {
			for _, k := range n.kids {
				if k.name == "stop" {
					stops = append(stops, k)
				}
			}
		}
	}
	p := &gradient{radial: g.name == "radialGradient", spread: attr["spreadMethod"]}
	for _, k := range stops {
		o := s.own(k)
		v := o["stop-color"]
		if v == "currentColor" {
			v = st["color"]
		}
		c, ok := svgColor(v)
		if !ok {
			c = color.NRGBA{A: 255}
		}
		c.A = uint8(float64(c.A)*clamp(fraction(o["stop-opacity"], 1))*alpha + .5)
		at := clamp(fraction(o["offset"], 0))
		if n := len(p.stops); n > 0 {
			at = math.Max(at, p.stops[n-1].at)
		}
		p.stops = append(p.stops, stop{at, c})
	}
	switch len(p.stops) {
	case 0:
		return nil
	case 1:
		return image.NewUniform(p.stops[0].c)
	}
	f := func(k string, d float64) float64 { return fraction(attr[k], d) }
	if p.radial {
		p.a = pt{f("cx", .5), f("cy", .5)}
		p.b = pt{f("fx", p.a.x), f("fy", p.a.y)}
		p.r = f("r", .5)
		if p.r <= 0 {
			return image.NewUniform(p.stops[len(p.stops)-1].c)
		}
		// A focus outside of the circle has no meaning.
		if d := math.Hypot(p.b.x-p.a.x, p.b.y-p.a.y); d > p.r*.99 {
			k := p.r * .99 / d
			p.b = pt{p.a.x + (p.b.x-p.a.x)*k, p.a.y + (p.b.y-p.a.y)*k}
		}
	} else {
		p.a, p.b = pt{f("x1", 0), f("y1", 0)}, pt{f("x2", 1), f("y2", 0)}
	}
	if attr["gradientUnits"] != "userSpaceOnUse" {
		if hi.x <= lo.x || hi.y <= lo.y {
			return nil
		}
		m = m.mul(matrix{hi.x - lo.x, 0, 0, hi.y - lo.y, lo.x, lo.y})
	}
	inv, ok := m.mul(transform(attr["gradientTransform"])).inverse()
	if !ok {
		return nil
	}
	p.inv = inv
	return p
}

func (g *gradient) ColorModel() color.Model { return color.NRGBAModel }
func (g *gradient) Bounds() image.Rectangle { return image.Rect(-1e6, -1e6, 1e6, 1e6) }

func (g *gradient) At(x, y int) color.Color {
	p := g.inv.at(pt{float64(x) + .5, float64(y) + .5})
	t := 0.
	if g.radial {
		// Where the ray from the focus through p meets the circle.
		dx, dy := p.x-g.b.x, p.y-g.b.y
		fx, fy := g.b.x-g.a.x, g.b.y-g.a.y
		a, b, c := dx*dx+dy*dy, 2*(dx*fx+dy*fy), fx*fx+fy*fy-g.r*g.r
		if a > 0 {
			t = 2 * a / (-b + math.Sqrt(math.Max(0, b*b-4*a*c)))
		}
	} else {
		dx, dy := g.b.x-g.a.x, g.b.y-g.a.y
		if d := dx*dx + dy*dy; d > 0 {
			t = ((p.x-g.a.x)*dx + (p.y-g.a.y)*dy) / d
		}
	}
	switch g.spread {
	case "repeat":
		t -= math.Floor(t)
	case "reflect":
		t = math.Abs(t - 2*math.Floor((t+1)/2))
	}
	last := g.stops[len(g.stops)-1]
	if !(t > g.stops[0].at) {
		return g.stops[0].c
	}
	for i := 1; i < len(g.stops); i++ {
		a, b := g.stops[i-1], g.stops[i]
		if t < b.at {
			k := (t - a.at) / (b.at - a.at)
			mix := func(x, y uint8) uint8 { return uint8(float64(x)*(1-k) + float64(y)*k + .5) }
			return color.NRGBA{R: mix(a.c.R, b.c.R), G: mix(a.c.G, b.c.G), B: mix(a.c.B, b.c.B), A: mix(a.c.A, b.c.A)}
		}
	}
	return last.c
}

// --- values ---

func clamp(v float64) float64 { return math.Max(0, math.Min(1, v)) }

// fraction reads a number or a percentage.
func fraction(s string, d float64) float64 {
	if p, ok := strings.CutSuffix(s, "%"); ok {
		return length(p, d*100) / 100
	}
	return length(s, d)
}

var units = map[string]float64{"px": 1, "pt": 4. / 3, "pc": 16, "mm": 96 / 25.4, "cm": 96 / 2.54, "in": 96, "em": 16}

func length(s string, d float64) float64 {
	k := 1.
	if len(s) > 2 {
		if u, ok := units[s[len(s)-2:]]; ok {
			s, k = s[:len(s)-2], u
		}
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return d
	}
	return v * k
}

var transformPart = regexp.MustCompile(`(\w+)\s*\(([^)]*)\)`)

func transform(s string) matrix {
	m := identity
	for _, f := range transformPart.FindAllStringSubmatch(s, -1) {
		v := numbers(f[2])
		get := func(i int, d float64) float64 {
			if i < len(v) {
				return v[i]
			}
			return d
		}
		switch f[1] {
		case "matrix":
			if len(v) == 6 {
				m = m.mul(matrix(v))
			}
		case "translate":
			m = m.mul(matrix{1, 0, 0, 1, get(0, 0), get(1, 0)})
		case "scale":
			m = m.mul(matrix{get(0, 1), 0, 0, get(1, get(0, 1)), 0, 0})
		case "rotate":
			sin, cos := math.Sincos(get(0, 0) * math.Pi / 180)
			x, y := get(1, 0), get(2, 0)
			m = m.mul(matrix{1, 0, 0, 1, x, y}).mul(matrix{cos, sin, -sin, cos, 0, 0}).mul(matrix{1, 0, 0, 1, -x, -y})
		case "skewX":
			m = m.mul(matrix{1, 0, math.Tan(get(0, 0) * math.Pi / 180), 1, 0, 0})
		case "skewY":
			m = m.mul(matrix{1, math.Tan(get(0, 0) * math.Pi / 180), 0, 1, 0, 0})
		}
	}
	return m
}

func svgColor(s string) (c color.NRGBA, ok bool) {
	s = strings.ToLower(strings.TrimSpace(s))
	if h, is := strings.CutPrefix(s, "#"); is {
		if len(h) == 3 || len(h) == 4 {
			long := ""
			for _, r := range h {
				long += string(r) + string(r)
			}
			h = long
		}
		if len(h) == 6 {
			h += "ff"
		}
		v, err := strconv.ParseUint(h, 16, 32)
		return color.NRGBA{R: uint8(v >> 24), G: uint8(v >> 16), B: uint8(v >> 8), A: uint8(v)}, err == nil && len(h) == 8
	}
	if strings.HasPrefix(s, "rgb") {
		_, in, _ := strings.Cut(strings.TrimSuffix(s, ")"), "(")
		f := strings.FieldsFunc(in, func(r rune) bool { return r == ',' || r == ' ' || r == '/' })
		if len(f) < 3 {
			return c, false
		}
		part := func(s string) uint8 {
			v := length(strings.TrimSuffix(s, "%"), 0)
			if strings.HasSuffix(s, "%") {
				v *= 2.55
			}
			return uint8(math.Max(0, math.Min(255, v+.5)))
		}
		c = color.NRGBA{R: part(f[0]), G: part(f[1]), B: part(f[2]), A: 255}
		if len(f) > 3 {
			c.A = uint8(clamp(fraction(f[3], 1))*255 + .5)
		}
		return c, true
	}
	n, ok := colornames.Map[s]
	return color.NRGBA{R: n.R, G: n.G, B: n.B, A: n.A}, ok
}
