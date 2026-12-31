package ui

import (
	"fmt"
	"image"
	"image/color"
	"strings"
)

// The sizes, radii, paddings and fades of the controls are the same in every
// window. Windows lay the controls out, but these values stay here.
const (
	ButtonRadius = 6
	ChipRadius   = 8

	ButtonHeight  = 32
	ControlHeight = 34
	ChipHeight    = 34
	ButtonPad     = 16
	ChipPad       = 12

	IconButtonSize   = 34
	IconButtonRadius = 8
	IconSize         = 20
	IconStroke       = 1.8
	RoundButtonSize  = 48
	RoundIconSize    = 26

	FieldRadius   = 6
	FieldPadLeft  = 12
	FieldPadRight = 10
	FieldMarkPad  = 44

	ToggleWidth  = 46
	ToggleHeight = 26
	ToggleKnob   = 20
	CheckSize    = 18
	CheckRadius  = 4

	SliderHeight = 32
	SliderPad    = 16
	SliderRadius = 8
	SliderTrack  = 6
	SliderKnob   = 16

	ChoiceHeight  = 34
	ChoiceRadius  = 6
	ChoicePad     = 12
	ChoiceIcon    = 24
	ChoiceIconGap = 10

	CardRadius  = 12
	SheetRadius = 12
	TabRadius   = 7
	TabHoverGap = 4

	MenuRadius     = 8
	MenuInset      = 6
	MenuRowHeight  = 30
	MenuRowMin     = 15
	MenuSepHeight  = 9
	MenuPad        = 12
	MenuMargin     = 6
	MenuMinWidth   = 200
	MenuMarkBox    = 12
	MenuMarkIndent = 24
	MenuIconGap    = 8
	MenuKeyGap     = 10

	ProgressHeight = 6
	ProgressRadius = 3
	ScrollRadius   = 2
)

const (
	FadeHint         = 0x90
	fadeOff          = 0x50
	fadeDisabled     = 0x60
	fadeDisabledIcon = 0x70
	fadeKey          = 0x80
	fadeDrop         = 0x70
	fadeTextAreaSel  = 0x50
	bodyPx           = 15
	smallPx          = 13
	hintPx           = 12
	contentMinPx     = 12
)

// Role is the part a label plays in a window.
type Role uint8

const (
	Title Role = iota // bold 15 px Text
	Body              // regular 15 px Text
	Small             // regular 13 px Text
	Hint              // regular 12 px Text, faded
)

// Align places a label inside its rectangle.
type Align uint8

const (
	Left Align = iota
	Center
	Right
)

func (p *Paint) role(r Role) (fs *Fonts, px int, c color.NRGBA) {
	switch r {
	case Title:
		return p.Bold, bodyPx, p.Text
	case Body:
		return p.Thin, bodyPx, p.Text
	case Small:
		return p.Thin, smallPx, p.Text
	default:
		return p.Thin, hintPx, Fade(p.Text, FadeHint)
	}
}

// Light reports whether dark text can be read better on a colour.
func Light(c color.NRGBA) bool { return 299*int(c.R)+587*int(c.G)+114*int(c.B) > 150000 }

// Ink returns the colour of text that can be read on c.
func Ink(c color.NRGBA) color.NRGBA {
	if Light(c) {
		return color.NRGBA{R: 0x14, G: 0x14, B: 0x14, A: 0xff}
	}
	return color.NRGBA{R: 255, G: 255, B: 255, A: 0xff}
}

// Mix blends c over ground by a, from 0 to 255.
func Mix(c, ground, a uint8) uint8 {
	return uint8((int(c)*int(a) + int(ground)*(255-int(a))) / 255)
}

// Mixed is c over ground, with share of c, both as solid colours.
func Mixed(ground, c color.NRGBA, share uint8) color.NRGBA {
	return color.NRGBA{R: Mix(c.R, ground.R, share), G: Mix(c.G, ground.G, share), B: Mix(c.B, ground.B, share), A: 255}
}

func faded(c color.NRGBA, k uint8) color.NRGBA {
	c.A = uint8(int(c.A) * int(k) / 0xff)
	return c
}

// TextWidth is the width of s in a label role.
func (p *Paint) TextWidth(s string, role Role) int {
	fs, px, _ := p.role(role)
	return fs.Width(s, px)
}

// ClipText shortens s with an ellipsis until it fits maxW in a label role.
func (p *Paint) ClipText(s string, role Role, maxW int) string {
	fs, px, _ := p.role(role)
	return fs.Clip(s, px, maxW)
}

// Label draws one line of text in a role, clipped to r and centred vertically.
func (p *Paint) Label(img *image.RGBA, r image.Rectangle, s string, role Role) {
	p.LabelIn(img, r, s, role, Left, color.NRGBA{})
}

// LabelIn is Label with an alignment and a colour of its own. A colour with no
// alpha means the colour of the role.
func (p *Paint) LabelIn(img *image.RGBA, r image.Rectangle, s string, role Role, align Align, c color.NRGBA) {
	if r.Empty() {
		return
	}
	fs, px, col := p.role(role)
	if c.A != 0 {
		col = c
	}
	s = fs.Clip(s, px, r.Dx())
	x := r.Min.X
	switch align {
	case Center:
		x = (r.Min.X + r.Max.X - fs.Width(s, px)) / 2
	case Right:
		x = r.Max.X - fs.Width(s, px)
	}
	fs.Left(img, s, x, (r.Min.Y+r.Max.Y)/2, px, col)
}

// LabelFont is LabelIn with the regular face of another font, still in a role.
func (p *Paint) LabelFont(img *image.RGBA, r image.Rectangle, s string, fs *Fonts, role Role, align Align, c color.NRGBA) {
	if r.Empty() {
		return
	}
	_, px, col := p.role(role)
	if c.A != 0 {
		col = c
	}
	if fs == nil {
		fs = p.Thin
	}
	s = fs.Clip(s, px, r.Dx())
	x := r.Min.X
	switch align {
	case Center:
		x = (r.Min.X + r.Max.X - fs.Width(s, px)) / 2
	case Right:
		x = r.Max.X - fs.Width(s, px)
	}
	fs.Left(img, s, x, (r.Min.Y+r.Max.Y)/2, px, col)
}

// LabelLineHeight is the step between the wrapped lines of a role.
func (p *Paint) LabelLineHeight(role Role) int {
	_, px, _ := p.role(role)
	return px + 4
}

// WrapText breaks s into lines that fit maxW in a role, at most max lines.
func (p *Paint) WrapText(s string, role Role, maxW, max int) []string {
	fs, px, _ := p.role(role)
	return fs.Wrap(s, px, maxW, max)
}

// ContentText draws large text that is content, as large as fits r, in regular
// or bold weight, in the middle. It returns the size that was used.
func (p *Paint) ContentText(img *image.RGBA, r image.Rectangle, s string, bold bool, c color.NRGBA) int {
	return p.ContentTextIn(img, r, s, bold, Center, c)
}

// ContentTextIn is ContentText with an alignment.
func (p *Paint) ContentTextIn(img *image.RGBA, r image.Rectangle, s string, bold bool, align Align, c color.NRGBA) int {
	if r.Empty() || s == "" {
		return 0
	}
	fs := p.Thin
	if bold {
		fs = p.Bold
	}
	if c.A == 0 {
		c = p.Text
	}
	px := max(contentMinPx, r.Dy())
	for px > contentMinPx && (fs.Width(s, px) > r.Dx() || px > r.Dy()) {
		px--
	}
	x := r.Min.X
	switch align {
	case Center:
		x = (r.Min.X + r.Max.X - fs.Width(s, px)) / 2
	case Right:
		x = r.Max.X - fs.Width(s, px)
	}
	fs.Left(img, s, x, (r.Min.Y+r.Max.Y)/2, px, c)
	return px
}

// ButtonKind is the look of a text button.
type ButtonKind uint8

const (
	Tonal   ButtonKind = iota // ordinary button
	Primary                   // the main action
	Quiet                     // shows its shape only under the pointer
	Chip                      // chosen or not, with a mark underneath when chosen
)

// ButtonStyle changes the look of a button of a kind.
type ButtonStyle struct {
	Kind     ButtonKind
	On       bool        // Chip: chosen
	Disabled bool        // faded and it does nothing
	Color    color.NRGBA // text of its own, such as Red; zero means the kind's text
}

// Button draws a tonal text button.
func (p *Paint) Button(img *image.RGBA, r image.Rectangle, label string, do func()) {
	p.ButtonAs(img, r, label, ButtonStyle{}, do)
}

// ButtonAs draws a text button of a kind.
func (p *Paint) ButtonAs(img *image.RGBA, r image.Rectangle, label string, st ButtonStyle, do func()) {
	if r.Empty() {
		return
	}
	hover := false
	if st.Disabled {
		if do != nil {
			p.Spot(r, func() {})
		}
	} else if do != nil {
		hover = p.Spot(r, do)
	}
	var fill, text color.NRGBA
	radius := float64(ButtonRadius)
	switch st.Kind {
	case Primary:
		fill = p.Accent
		if hover {
			fill = faded(p.Accent, 0xd0)
		}
		text = p.Background
	case Quiet:
		text = Fade(p.Text, FadeHint)
		if hover {
			fill = Fade(p.Highlight, p.Highlight.A/2)
			text = p.Text
		}
	case Chip:
		radius = ChipRadius
		fill, text = Fade(p.Background, 0x90), Fade(p.Text, 0xd0)
		if st.On || hover {
			fill, text = Fade(p.Background, 0xe0), p.Text
		}
	default:
		fill = Fade(p.Highlight, p.Highlight.A/2)
		if hover {
			fill = p.Highlight
		}
		text = p.Text
	}
	if st.Color.A != 0 && st.Kind != Primary {
		text = st.Color
	}
	mark := p.Accent
	if st.Disabled {
		fill, text, mark = faded(fill, fadeDisabled), faded(text, fadeDisabled), faded(mark, fadeDisabled)
	}
	if fill.A > 0 {
		RoundRect(img, r, radius, fill)
	}
	if st.Kind == Chip && st.On {
		underline := image.Rect(r.Min.X+ChipPad, r.Max.Y-3, r.Max.X-ChipPad, r.Max.Y-1)
		if underline.Dx() > 0 {
			RoundRect(img, underline, 1, mark)
		}
	}
	if label != "" {
		p.Bold.Center(img, label, (r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2, bodyPx, r.Dx()-6, text)
	}
}

// ButtonWidth is the width a text button needs for a label.
func (p *Paint) ButtonWidth(label string, kind ButtonKind) int {
	pad := 2 * ButtonPad
	if kind == Chip {
		pad = 2 * ChipPad
	}
	return p.Bold.Width(label, bodyPx) + pad
}

// IconButtonStyle changes the look of an icon button.
type IconButtonStyle struct {
	Color    color.NRGBA // zero means Text
	Hover    color.NRGBA // colour under the pointer; zero means brighter Color
	Stroke   float64     // width of an SVG line; zero means IconStroke
	On       bool        // shown as chosen, such as while its menu is open
	Disabled bool        // faded and it does nothing
	Round    bool        // a round button with a faint line around it
}

// IconButton draws a square button with an SVG path icon in a 24 unit box.
func (p *Paint) IconButton(img *image.RGBA, r image.Rectangle, path string, st IconButtonStyle, do func()) {
	p.iconButton(img, r, nil, path, st, do)
}

// ImageIconButton draws a square button with an icon picture.
func (p *Paint) ImageIconButton(img *image.RGBA, r image.Rectangle, icon *image.RGBA, st IconButtonStyle, do func()) {
	p.iconButton(img, r, icon, "", st, do)
}

func (p *Paint) iconButton(img *image.RGBA, r image.Rectangle, icon *image.RGBA, path string, st IconButtonStyle, do func()) {
	if r.Empty() {
		return
	}
	c := st.Color
	if c.A == 0 {
		c = p.Text
	}
	stroke := st.Stroke
	if stroke <= 0 {
		stroke = IconStroke
	}
	radius, size := float64(IconButtonRadius), IconSize
	if st.Round {
		radius, size = float64(r.Dy())/2, RoundIconSize
	}
	hover := false
	if st.Disabled {
		if do != nil {
			p.Spot(r, func() {})
		}
		c = faded(c, fadeDisabledIcon)
	} else if do != nil {
		hover = p.Spot(r, do)
	}
	if st.Round {
		fill, line := Fade(p.Background, 0x90), p.Text
		if hover || st.On {
			fill = Fade(p.Background, 0xf0)
		}
		if st.Disabled {
			fill, line = faded(fill, fadeDisabled), faded(line, fadeDisabled)
		} else if hover {
			if st.Hover.A != 0 {
				c = st.Hover
			} else {
				c = Bright(c)
			}
		}
		Bordered(img, r, radius, fill, line)
	} else {
		if !st.Disabled && (st.On || hover) {
			RoundRect(img, r, radius, p.Highlight)
		}
		if !st.Disabled && hover {
			if st.Hover.A != 0 {
				c = st.Hover
			} else {
				c = Bright(c)
			}
		}
	}
	cx, cy := (r.Min.X+r.Max.X)/2, (r.Min.Y+r.Max.Y)/2
	switch {
	case icon != nil:
		at := image.Pt(cx-icon.Rect.Dx()/2, cy-icon.Rect.Dy()/2)
		DrawIcon(img, icon, image.Rectangle{Min: at, Max: at.Add(icon.Rect.Size())})
	case path != "":
		svg := fmt.Sprintf(`<svg viewBox="0 0 24 24" fill="none" stroke="#%02x%02x%02x" stroke-opacity="%.3f" stroke-width="%.1f" stroke-linecap="round" stroke-linejoin="round">%s</svg>`,
			c.R, c.G, c.B, float64(c.A)/255, stroke, path)
		if i, err := DrawSVG(strings.NewReader(svg), size); err == nil {
			at := image.Pt(cx-size/2, cy-size/2)
			DrawIcon(img, i, image.Rectangle{Min: at, Max: at.Add(image.Pt(size, size))})
		}
	}
}

// Swatch makes a round picture of a colour the size of a control icon.
func (p *Paint) Swatch(c color.NRGBA, size int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, size, size))
	RoundRect(img, img.Rect, float64(size)/2, Fade(p.Text, 0x60))
	RoundRect(img, img.Rect.Inset(2), float64(size-4)/2, Fade(c, 0xff))
	return img
}

// FieldBox draws the rounded box around a field, with a hint while it is empty.
// active shows the cursor. A click calls do, if there is one.
func (p *Paint) FieldBox(img *image.RGBA, r image.Rectangle, f *Field, hint string, active bool, do func()) {
	p.FieldBoxSel(img, r, f, hint, active, 0, 0, do)
}

// FieldBoxSel is FieldBox with the runes between from and to marked as chosen.
func (p *Paint) FieldBoxSel(img *image.RGBA, r image.Rectangle, f *Field, hint string, active bool, from, to int, do func()) {
	in := image.Rect(r.Min.X+FieldPadLeft, r.Min.Y, r.Max.X-FieldPadRight, r.Max.Y)
	p.fieldBoxIn(img, r, in, f, hint, active, from, to, do)
}

// FieldBoxIn is FieldBox with the field drawn inside text, for a box that keeps
// room for a mark or another part of the window.
func (p *Paint) FieldBoxIn(img *image.RGBA, r, text image.Rectangle, f *Field, hint string, active bool, do func()) {
	p.fieldBoxIn(img, r, text, f, hint, active, 0, 0, do)
}

func (p *Paint) fieldBoxIn(img *image.RGBA, r, text image.Rectangle, f *Field, hint string, active bool, from, to int, do func()) {
	if r.Empty() {
		return
	}
	if do != nil {
		p.Spot(r, do)
	}
	RoundRect(img, r, FieldRadius, Fade(p.Highlight, p.Highlight.A/2))
	cursor := color.NRGBA{}
	if active {
		cursor = p.Accent
	}
	if len(f.Text) == 0 && hint != "" {
		p.LabelIn(img, image.Rect(text.Min.X+6, text.Min.Y, text.Max.X, text.Max.Y), hint, Hint, Left, color.NRGBA{})
	}
	f.DrawSel(img, p.Thin, text, bodyPx, p.Text, cursor, Fade(p.Accent, fadeTextAreaSel), from, to)
}

// Toggle draws the switch in r. When it cannot act it is faded and does nothing.
func (p *Paint) Toggle(img *image.RGBA, r image.Rectangle, on, enabled bool, do func()) {
	if r.Empty() {
		return
	}
	hover := false
	if !enabled {
		if do != nil {
			p.Spot(r, func() {})
		}
	} else if do != nil {
		hover = p.Spot(r, do)
	}
	if hover {
		RoundRect(img, r, float64(r.Dy())/2, Fade(p.Highlight, p.Highlight.A/2))
	}
	track := p.Highlight
	x := r.Min.X + ToggleHeight/2
	if on {
		track = p.Accent
		x = r.Max.X - ToggleHeight/2
	}
	knob := color.NRGBA{R: 255, G: 255, B: 255, A: 255}
	if on && Light(p.Accent) {
		knob = color.NRGBA{R: 0x20, G: 0x20, B: 0x20, A: 255}
	}
	if !enabled {
		track, knob = faded(track, fadeDisabled), faded(knob, fadeDisabled)
	}
	RoundRect(img, r, float64(r.Dy())/2, track)
	mid := (r.Min.Y + r.Max.Y) / 2
	half := ToggleKnob / 2
	if r.Dy() < ToggleHeight {
		half = r.Dy() * 10 / 26
	}
	RoundRect(img, image.Rect(x-half, mid-half, x+half, mid+half), float64(half), knob)
}

// Checkbox draws the square check mark in r. When it cannot act it is faded and does nothing.
func (p *Paint) Checkbox(img *image.RGBA, r image.Rectangle, on, enabled bool, do func()) {
	if r.Empty() {
		return
	}
	hover := false
	if !enabled {
		if do != nil {
			p.Spot(r, func() {})
		}
	} else if do != nil {
		hover = p.Spot(r, do)
	}
	if hover {
		RoundRect(img, r, CheckRadius, Fade(p.Highlight, p.Highlight.A/2))
	}
	boxCol, mark := p.Highlight, p.Accent
	if !enabled {
		boxCol, mark = faded(boxCol, fadeDisabled), faded(mark, fadeDisabled)
	}
	RoundRect(img, r, CheckRadius, boxCol)
	if on {
		RoundRect(img, r.Inset(4), CheckRadius-2, mark)
	}
}

// Slider draws a track and a knob in r, from 0 to 1. stops, when given, are the
// places the knob may rest at. do follows the pointer while the button is down.
func (p *Paint) Slider(img *image.RGBA, r image.Rectangle, share float64, stops []float64, enabled bool, do func(share float64, done bool)) {
	if r.Empty() {
		return
	}
	track := image.Rect(r.Min.X+SliderPad, (r.Min.Y+r.Max.Y)/2-SliderTrack/2, r.Max.X-SliderPad, (r.Min.Y+r.Max.Y)/2+SliderTrack/2)
	if track.Dx() < 1 {
		return
	}
	hover := false
	if !enabled {
		if do != nil {
			p.Spot(r, func() {})
		}
	} else if do != nil {
		hover = p.Spot(r, func() {
			move := func(at image.Point, done bool) {
				s := float64(at.X-track.Min.X) / float64(track.Dx())
				do(max(0, min(1, s)), done)
			}
			p.Hold(move)
		})
	}
	if hover {
		RoundRect(img, r, SliderRadius, Fade(p.Highlight, p.Highlight.A/2))
	}
	at := max(0, min(1, share))
	if len(stops) > 0 {
		at = nearestStop(at, stops)
	}
	x := track.Min.X + int(at*float64(track.Dx()))
	trackCol, fillCol, knobCol := p.Highlight, p.Accent, p.Text
	if !enabled {
		trackCol, fillCol, knobCol = faded(trackCol, fadeDisabled), faded(fillCol, fadeDisabled), faded(knobCol, fadeDisabled)
	}
	RoundRect(img, track, float64(SliderTrack)/2, trackCol)
	filled := image.Rect(track.Min.X, track.Min.Y, max(x, track.Min.X+SliderTrack), track.Max.Y)
	RoundRect(img, filled, float64(SliderTrack)/2, fillCol)
	mid := (r.Min.Y + r.Max.Y) / 2
	outer := image.Rect(x-SliderKnob/2-1, mid-SliderKnob/2-1, x+SliderKnob/2+1, mid+SliderKnob/2+1)
	RoundRect(img, outer, float64(SliderKnob)/2+1, Mixed(p.Background, color.NRGBA{A: 255}, 0x80))
	knob := image.Rect(x-SliderKnob/2, mid-SliderKnob/2, x+SliderKnob/2, mid+SliderKnob/2)
	RoundRect(img, knob, float64(SliderKnob)/2, knobCol)
}

func nearestStop(share float64, stops []float64) float64 {
	best := stops[0]
	for _, s := range stops {
		if abs(s-share) < abs(best-share) {
			best = s
		}
	}
	return best
}

func abs(n float64) float64 {
	if n < 0 {
		return -n
	}
	return n
}

// ChoiceItem is one row of a list to choose from.
type ChoiceItem struct {
	Label    string
	Hint     string
	Icon     *image.RGBA
	Font     *Fonts // for the label, such as a font of its own
	Chosen   bool   // the value that is set, with a mark at the right
	Selected bool   // the row that the keys or the pointer are on
	Bar      bool   // a mark at the left of the row
	Drop     bool   // something would be dropped on the row
	Disabled bool
	Dim      bool            // faded, but it still acts
	Hit      image.Rectangle // the click area, when larger than the row; empty means the row
}

// ChoiceLayout is where Choice puts the parts of a row inside its rectangle.
// A window that has to line another thing up with a choice row, such as a name
// flying to it, uses this instead of working the places out again.
type ChoiceLayout struct {
	Mid      int             // the middle line of the row
	Icon     image.Rectangle // the icon; empty when there is none
	Mark     image.Rectangle // the chosen mark; empty when the row is not chosen
	Hint     image.Rectangle // the hint; empty when there is none
	HintText string          // the hint as it is clipped to its room
	Label    image.Rectangle // the area of the label
}

// ChoiceLayout works out the places of the parts of a choice row in r.
func (p *Paint) ChoiceLayout(r image.Rectangle, icon bool, hint string, chosen bool) ChoiceLayout {
	mid := (r.Min.Y + r.Max.Y) / 2
	x := r.Min.X + ChoicePad
	right := r.Max.X - ChoicePad
	l := ChoiceLayout{Mid: mid}
	if chosen {
		l.Mark = image.Rect(right-12, mid-2, right-1, mid+6)
		right -= 24
	}
	if hint != "" {
		l.HintText = p.ClipText(hint, Hint, r.Dx()/3)
		hw := p.TextWidth(l.HintText, Hint)
		l.Hint = image.Rect(right-hw, r.Min.Y, right, r.Max.Y)
		right -= hw + 10
	}
	if icon {
		l.Icon = image.Rect(x, mid-ChoiceIcon/2, x+ChoiceIcon, mid+ChoiceIcon/2)
		x += ChoiceIcon + ChoiceIconGap
	}
	l.Label = image.Rect(x, r.Min.Y, right, r.Max.Y)
	return l
}

// Choice draws one row with an icon, a label and a hint. It reports whether the pointer is on it.
func (p *Paint) Choice(img *image.RGBA, r image.Rectangle, c ChoiceItem, do func()) bool {
	if r.Empty() {
		return false
	}
	hit := r
	if !c.Hit.Empty() {
		hit = c.Hit
	}
	hover := false
	if c.Disabled {
		if do != nil {
			p.Spot(hit, func() {})
		}
	} else if do != nil {
		hover = p.Spot(hit, do)
	}
	if !c.Disabled && (c.Drop || c.Selected || hover) {
		fill := Fade(p.Highlight, p.Highlight.A/2)
		if c.Drop {
			fill = Fade(p.Accent, fadeDrop)
		} else if c.Selected {
			fill = p.Highlight
		}
		RoundRect(img, r, ChoiceRadius, fill)
	}
	if c.Bar {
		bar := p.Accent
		if c.Disabled {
			bar = faded(bar, fadeDisabled)
		} else if c.Dim {
			bar = faded(bar, FadeHint)
		}
		p.RowMark(img, r, bar)
	}
	l := p.ChoiceLayout(r, c.Icon != nil, c.Hint, c.Chosen)
	text := p.Text
	if c.Disabled {
		text = faded(text, fadeDisabled)
	} else if c.Dim {
		text = faded(text, FadeHint)
	}
	if c.Chosen {
		mark := p.Accent
		if c.Disabled {
			mark = faded(mark, fadeDisabled)
		} else if c.Dim {
			mark = faded(mark, FadeHint)
		}
		p.tick(img, l.Mark.Min.X, l.Mid, mark)
	}
	if c.Hint != "" {
		hintCol := Fade(p.Text, FadeHint)
		if c.Disabled {
			hintCol = faded(hintCol, fadeDisabled)
		} else if c.Dim {
			hintCol = faded(hintCol, FadeHint)
		}
		p.LabelIn(img, l.Hint, l.HintText, Hint, Left, hintCol)
	}
	if c.Icon != nil {
		DrawIcon(img, c.Icon, l.Icon)
	}
	if !l.Label.Empty() {
		fs, px := p.Thin, bodyPx
		if c.Font != nil {
			fs = c.Font
		}
		fs.Left(img, fs.Clip(c.Label, px, l.Label.Dx()), l.Label.Min.X, l.Mid, px, text)
	}
	return hover
}

// RowMark draws the accent line at the left of a chosen row.
func (p *Paint) RowMark(img *image.RGBA, r image.Rectangle, c color.NRGBA) {
	mid := (r.Min.Y + r.Max.Y) / 2
	RoundRect(img, image.Rect(r.Min.X, mid-10, r.Min.X+3, mid+10), 1.5, c)
}

func (p *Paint) tick(img *image.RGBA, x, mid int, c color.NRGBA) {
	for i := range 9 {
		dx, dy := i, i
		if i > 3 {
			dy = 6 - i
		}
		RoundRect(img, image.Rect(x+dx, mid+dy, x+dx+3, mid+dy+3), 1.2, c)
	}
}

// Surface is the kind of floating surface behind a card or a menu.
type Surface uint8

const (
	NoSurface       Surface = iota
	MenuSurface             // menus, prompts, popups and the view toast
	DialogSurface           // the picker box and the run bar
	NoticeSurface           // a notification card
	CriticalSurface         // a notification card that must be seen
)

const (
	surfaceMenu   = 0xf0
	surfaceDialog = 0xec
	surfaceNotice = 0xe6
	surfaceSolid  = 0xff
)

type surfaceLook struct {
	strength uint8
	atLeast  bool // a stronger background of the theme stays
}

var surfaceLooks = [...]surfaceLook{
	MenuSurface:     {strength: surfaceMenu},
	DialogSurface:   {strength: surfaceDialog, atLeast: true},
	NoticeSurface:   {strength: surfaceNotice, atLeast: true},
	CriticalSurface: {strength: surfaceSolid},
}

// surfaceFill returns fill with the strength of a floating surface.
func surfaceFill(fill color.NRGBA, s Surface) color.NRGBA {
	if s == NoSurface {
		return fill
	}
	look := surfaceLooks[s]
	if look.atLeast {
		fill.A = max(fill.A, look.strength)
	} else {
		fill.A = look.strength
	}
	return fill
}

// CardStyle is the look of a card behind the content of a window.
type CardStyle struct {
	Fill        color.NRGBA // zero means Background
	Surface     Surface     // the floating surface behind it; zero uses Fill as it is
	Border      bool        // a faint line around it
	BorderColor color.NRGBA // the line colour, when Border is set; zero means Fade(Text, 0x40)
	Hover       bool        // a light ring around it under the pointer
	Accent      color.NRGBA // a ring around it when chosen; zero means none
}

// Card draws a rounded background with an optional border and ring.
func (p *Paint) Card(img *image.RGBA, r image.Rectangle, st CardStyle) {
	if r.Empty() {
		return
	}
	switch {
	case st.Accent.A != 0:
		RoundRect(img, r.Inset(-3), CardRadius+3, st.Accent)
		RoundRect(img, r.Inset(-1), CardRadius+1, p.Background)
	case st.Hover:
		RoundRect(img, r.Inset(-2), CardRadius+2, p.Highlight)
	}
	fill := st.Fill
	if fill.A == 0 {
		fill = p.Background
	}
	fill = surfaceFill(fill, st.Surface)
	if st.Border {
		line := st.BorderColor
		if line.A == 0 {
			line = Fade(p.Text, 0x40)
		}
		RoundRect(img, r, CardRadius, line)
		RoundRect(img, r.Inset(1), CardRadius-1, fill)
	} else {
		RoundRect(img, r, CardRadius, fill)
	}
}

// Tab draws the ground of a tab in a strip. The active tab joins the page
// under the strip, and a hovered one gets a soft light.
func (p *Paint) Tab(img *image.RGBA, r image.Rectangle, active, hover bool) {
	if r.Empty() {
		return
	}
	if active {
		RoundRect(img, r, TabRadius, p.Background)
		RoundRect(img, image.Rect(r.Min.X, max(r.Min.Y, r.Max.Y-TabRadius), r.Max.X, r.Max.Y), 0, p.Background)
	} else if hover {
		h := image.Rect(r.Min.X, r.Min.Y, r.Max.X, max(r.Min.Y, r.Max.Y-TabHoverGap))
		if !h.Empty() {
			RoundRect(img, h, TabRadius, Fade(p.Highlight, p.Highlight.A/2))
		}
	}
}

// Sheet draws a popup sheet of pane size, under anchor or in the middle, and
// returns where it is. A click outside calls close, if there is one.
func (p *Paint) Sheet(img *image.RGBA, pane, anchor image.Rectangle, close func()) image.Rectangle {
	s := pane.Size()
	s.X, s.Y = min(s.X, img.Rect.Dx()-20), min(s.Y, img.Rect.Dy()-20)
	at := img.Rect.Max.Sub(s).Div(2)
	if close != nil {
		p.Spot(img.Rect, close)
	}
	if anchor.Empty() {
		RoundRect(img, img.Rect, 0, color.NRGBA{A: 0x80})
	} else {
		at = image.Pt(anchor.Max.X-s.X, anchor.Max.Y+4)
		if at.Y+s.Y > img.Rect.Dy()-10 {
			at.Y = anchor.Min.Y - 4 - s.Y
		}
		at.X = max(10, min(at.X, img.Rect.Dx()-10-s.X))
		at.Y = max(10, min(at.Y, img.Rect.Dy()-10-s.Y))
	}
	r := image.Rectangle{Min: at, Max: at.Add(s)}
	RoundRect(img, r.Inset(-1), SheetRadius+1, Fade(p.Text, 0x50))
	RoundRect(img, r, SheetRadius, p.Background)
	RoundRect(img, r, SheetRadius, Fade(p.Text, 0x08))
	p.Spot(r, func() {})
	return r
}

// ProgressBar draws the thin bar that shows how much time is left.
func (p *Paint) ProgressBar(img *image.RGBA, r image.Rectangle, share float64) {
	if r.Empty() {
		return
	}
	// A solid track of Highlight over Background keeps the same pixels on any surface.
	RoundRect(img, r, ProgressRadius, Mixed(p.Background, p.Highlight, p.Highlight.A))
	share = max(0, min(1, share))
	if share <= 0 {
		return
	}
	fill := image.Rect(r.Min.X, r.Min.Y, r.Min.X+int(float64(r.Dx())*share+.5), r.Max.Y)
	if fill.Dx() > 0 {
		RoundRect(img, fill, ProgressRadius, p.Accent)
	}
}

// ScrollBar draws a scroll bar in r for a list at top, with seen rows of all.
func (p *Paint) ScrollBar(img *image.RGBA, r image.Rectangle, top, seen, all int) {
	if r.Empty() || all <= seen || seen <= 0 {
		return
	}
	long := max(24, r.Dy()*seen/all)
	y := r.Min.Y + (r.Dy()-long)*max(0, min(top, all-seen))/(all-seen)
	RoundRect(img, image.Rect(r.Min.X, y, r.Max.X, y+long), ScrollRadius, p.Highlight)
}
