package ui

import (
	"image"
	"image/color"
	"math"
	"strings"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
)

// ColorPicker is the colour picker that the settings and the screenshot editor
// share. It draws itself over a window and takes the pointer and keys while open.
type ColorPicker struct {
	*Paint
	Alpha  bool            // show the transparency bar
	Anchor image.Rectangle // opens under this control, or in the middle when empty

	Hold    func(func(at image.Point, done bool)) // follows the pointer while the button is down
	Changed func(c color.NRGBA, done bool)        // a new colour; done means the button is up
	Closed  func()                                // the picker goes away

	h, s, v float64 // 0 to 1
	a       uint8
	field   Field
	square  *image.RGBA // the picture of the hue square
	squareH float64
	was     string
}

var swatches = []string{"#ffffff", "#d0d0d0", "#808080", "#404040", "#000000", "#e5484d", "#f76b15", "#ffc53d", "#46a758", "#12a594", "#8fc7ff", "#3e63dd", "#8e4ec6", "#d6409f"}

// NewColorPicker starts the picker at a colour. Without alpha the picker has no
// transparency bar and every colour is opaque.
func NewColorPicker(p *Paint, c color.NRGBA, alpha bool, anchor image.Rectangle) *ColorPicker {
	cp := &ColorPicker{Paint: p, Alpha: alpha, Anchor: anchor, squareH: -1, was: HexColour(c)}
	cp.take(c)
	return cp
}

func (p *ColorPicker) take(c color.NRGBA) {
	if !p.Alpha {
		c.A = 0xff
	}
	h, s, v := toHSV(c)
	if s > 0 && v > 0 {
		p.h = h // a grey has no hue, so the old one stays
	}
	p.s, p.v, p.a = s, v, c.A
	p.field = NewField(HexColour(c))
}

func (p *ColorPicker) colour() color.NRGBA {
	c := fromHSV(p.h, p.s, p.v)
	c.A = p.a
	if !p.Alpha {
		c.A = 0xff
	}
	return c
}

// HexColour writes a colour as #rrggbb, or #rrggbbaa when it is not opaque.
func HexColour(c color.NRGBA) string {
	const digits = "0123456789abcdef"
	b := []byte{'#'}
	for _, v := range []uint8{c.R, c.G, c.B, c.A} {
		b = append(b, digits[v>>4], digits[v&15])
	}
	if c.A == 0xff {
		b = b[:7]
	}
	return string(b)
}

func toHSV(c color.NRGBA) (h, s, v float64) {
	r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
	hi, lo := max(r, g, b), min(r, g, b)
	d := hi - lo
	if d == 0 {
		return 0, 0, hi
	}
	switch hi {
	case r:
		h = math.Mod((g-b)/d+6, 6)
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h / 6, d / hi, hi
}

func fromHSV(h, s, v float64) color.NRGBA {
	f := func(n float64) uint8 {
		k := math.Mod(n+h*6, 6)
		return uint8(math.Round(255 * (v - v*s*max(0, min(k, 4-k, 1)))))
	}
	return color.NRGBA{R: f(5), G: f(3), B: f(1), A: 255}
}

func (p *ColorPicker) closePicker() {
	if p.Closed != nil {
		p.Closed()
	}
}

func (p *ColorPicker) hold(f func(at image.Point, done bool)) {
	if p.Hold != nil {
		p.Hold(f)
	}
}

// ColorPickerSize is the space the picker needs in a window, with or without the transparency bar.
func ColorPickerSize(alpha bool) image.Point {
	high := 288
	if alpha {
		high += 28
	}
	return image.Pt(264+32, high)
}

// Draw shows the picker on img, at anchor or in the middle. A click outside it closes it.
func (p *ColorPicker) Draw(img *image.RGBA, size image.Point) image.Rectangle {
	const squareW, squareHigh = 264, 150
	r := p.sheet(img, size, ColorPickerSize(p.Alpha))
	x, y := r.Min.X+16, r.Min.Y+16

	sq := image.Rect(x, y, x+squareW, y+squareHigh)
	if p.squareH != p.h {
		p.squareH, p.square = p.h, image.NewRGBA(image.Rect(0, 0, squareW, squareHigh))
		for j := range squareHigh {
			for i := range squareW {
				c := fromHSV(p.h, float64(i)/(squareW-1), 1-float64(j)/(squareHigh-1))
				o := p.square.PixOffset(i, j)
				p.square.Pix[o], p.square.Pix[o+1], p.square.Pix[o+2], p.square.Pix[o+3] = c.R, c.G, c.B, 255
			}
		}
	}
	DrawIcon(img, p.square, sq)
	p.Spot(sq, func() {
		p.hold(func(at image.Point, done bool) {
			p.s = clamp(float64(at.X-sq.Min.X) / float64(squareW-1))
			p.v = 1 - clamp(float64(at.Y-sq.Min.Y)/float64(squareHigh-1))
			p.changed(done)
		})
	})
	knob(img, sq.Min.X+int(p.s*(squareW-1)), sq.Min.Y+int((1-p.v)*(squareHigh-1)), p.colour())
	y = sq.Max.Y + 12

	line := func(fill func(share float64) color.NRGBA, at float64, set func(float64)) {
		b := image.Rect(x, y, x+squareW, y+14)
		for i := range squareW {
			c := fill(float64(i) / (squareW - 1))
			for j := b.Min.Y; j < b.Max.Y; j++ {
				g := uint8(0x50)
				if (i/7+(j-b.Min.Y)/7)%2 == 0 {
					g = 0x90
				}
				img.SetRGBA(b.Min.X+i, j, color.RGBA{mix(c.R, g, c.A), mix(c.G, g, c.A), mix(c.B, g, c.A), 255})
			}
		}
		p.Spot(b.Inset(-4), func() {
			p.hold(func(to image.Point, done bool) {
				set(clamp(float64(to.X-b.Min.X) / float64(squareW-1)))
				p.changed(done)
			})
		})
		knob(img, b.Min.X+int(at*(squareW-1)), (b.Min.Y+b.Max.Y)/2, fill(at))
		y += 28
	}
	line(func(s float64) color.NRGBA { return fromHSV(s, 1, 1) }, p.h, func(s float64) { p.h = min(s, 0.9999) })
	if p.Alpha {
		line(func(s float64) color.NRGBA { c := p.colour(); c.A = uint8(s * 255); return c }, float64(p.a)/255,
			func(s float64) { p.a = uint8(math.Round(s * 255)) })
	}
	for i, s := range swatches {
		c, _ := conf.ParseColor(s)
		b := image.Rect(x+i%14*19, y, x+i%14*19+16, y+16)
		if p.Spot(b.Inset(-1), func() {
			c.A = p.a
			p.take(c)
			p.notify(c, true)
		}) {
			RoundRect(img, b.Inset(-2), 6, p.Text)
		}
		RoundRect(img, b.Inset(-1), 5, Fade(p.Text, 0x50))
		RoundRect(img, b, 4, c)
	}
	y += 28
	f := image.Rect(x, y, x+126, y+32)
	p.fieldBox(img, f)
	p.Button(img, image.Rect(x+squareW-62, y, x+squareW, y+32), "Done", p.closePicker)
	p.Button(img, image.Rect(x+squareW-130, y, x+squareW-68, y+32), "Undo", func() {
		if c, err := conf.ParseColor(p.was); err == nil {
			p.take(c)
			p.notify(c, true)
		}
	})
	return r
}

// sheet draws the ground of the picker and returns where it is.
func (p *ColorPicker) sheet(img *image.RGBA, size, pane image.Point) image.Rectangle {
	s := pane
	s.X, s.Y = min(s.X, size.X-20), min(s.Y, size.Y-20)
	at := size.Sub(s).Div(2)
	p.Spot(img.Rect, p.closePicker)
	if p.Anchor.Empty() {
		RoundRect(img, img.Rect, 0, color.NRGBA{A: 0x80})
	} else {
		at = image.Pt(p.Anchor.Max.X-s.X, p.Anchor.Max.Y+4)
		if at.Y+s.Y > size.Y-10 {
			at.Y = p.Anchor.Min.Y - 4 - s.Y
		}
		at.X, at.Y = max(10, min(at.X, size.X-10-s.X)), max(10, min(at.Y, size.Y-10-s.Y))
	}
	r := image.Rectangle{Min: at, Max: at.Add(s)}
	RoundRect(img, r.Inset(-1), 13, Fade(p.Text, 0x50))
	RoundRect(img, r, 12, p.Background)
	RoundRect(img, r, 12, Fade(p.Text, 0x08))
	p.Spot(r, func() {})
	return r
}

func (p *ColorPicker) fieldBox(img *image.RGBA, r image.Rectangle) {
	RoundRect(img, r, 8, Fade(p.Highlight, p.Highlight.A/2))
	in := image.Rect(r.Min.X+12, r.Min.Y, r.Max.X-10, r.Max.Y)
	p.field.Draw(img, p.Thin, in, 15, p.Text, p.Accent)
}

func mix(c, ground, a uint8) uint8 {
	return uint8((int(c)*int(a) + int(ground)*(255-int(a))) / 255)
}

func knob(img *image.RGBA, x, y int, c color.NRGBA) {
	c.A = 255
	at := image.Rect(x-8, y-8, x+8, y+8)
	RoundRect(img, at.Inset(-1), 9, color.NRGBA{A: 0x90})
	RoundRect(img, at, 8, color.NRGBA{255, 255, 255, 255})
	RoundRect(img, at.Inset(3), 5, c)
}

// changed shows the colour, and says it changed when the button is up.
func (p *ColorPicker) changed(done bool) {
	p.field = NewField(HexColour(p.colour()))
	p.notify(p.colour(), done)
}

func (p *ColorPicker) notify(c color.NRGBA, done bool) {
	if p.Changed != nil {
		p.Changed(c, done)
	}
}

func (p *ColorPicker) typed() {
	if c, err := conf.ParseColor(strings.TrimSpace(p.field.String())); err == nil {
		if !p.Alpha {
			c.A = 0xff
		}
		at := p.field.At
		p.take(c)
		p.field.At = min(at, len(p.field.Text))
		p.notify(c, true)
	}
}

// Key handles a key while the picker is open. Escape and Enter close it.
func (p *ColorPicker) Key(x *X, win xproto.Window, k Key, e xproto.KeyPressEvent) {
	switch k.Sym {
	case KeyEscape, KeyReturn:
		p.closePicker()
	default:
		before := p.field.String()
		p.field.Press(x, win, k, e.Time)
		if s := p.field.String(); s != before && (len(s) == 7 || len(s) == 9) {
			p.typed()
		}
	}
}

// Paste takes the text that has arrived with a SelectionNotify event.
func (p *ColorPicker) Paste(x *X, win xproto.Window) {
	p.field.Paste(x, win)
	p.typed()
}
