package dock

import (
	"image"
	"strings"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// Prompt asks for a Wi-Fi password in the menu window.
type Prompt struct {
	net  network
	text []byte
	show bool
}

const promptW, promptH = 300, 96

func (d *Dock) openPrompt(it *Item, n network, t uint32) {
	i := d.indexOf(it)
	if i < 0 {
		return
	}
	d.showMenu(&Menu{item: it, prompt: &Prompt{net: n}, hover: -1, rect: d.beside(i, promptW, promptH)}, xproto.Timestamp(t))
}

func validPassword(n int) bool { return n >= 8 && n <= 63 }

func (d *Dock) drawPrompt(img *image.RGBA) {
	p, w := d.menu.prompt, img.Rect.Dx()
	const pad = 12
	d.fonts.Left(img, d.fonts.Clip("Password for "+p.net.label(), menuPx, w-2*pad-36), pad, 18, menuPx, d.cfg.Text)
	lang := d.x.LayoutName(d.group)
	d.fonts.Left(img, lang, w-pad-d.fonts.Width(lang, 12), 18, 12, d.cfg.Accent)

	field := image.Rect(pad, 34, w-pad, 62)
	ui.RoundRect(img, field, 5, d.cfg.Highlight)
	text := string(p.text)
	if !p.show {
		text = strings.Repeat("•", len(p.text))
	}
	for d.fonts.Width(text, menuPx) > field.Dx()-20 { // keep the end visible
		text = string([]rune(text)[1:])
	}
	d.fonts.Left(img, text, field.Min.X+8, 48, menuPx, d.cfg.Text)
	x := field.Min.X + 9 + d.fonts.Width(text, menuPx)
	ui.RoundRect(img, image.Rect(x, 40, x+2, 56), 0, d.cfg.Accent)

	hint := "Enter: connect   Tab: show   Esc: cancel"
	if !validPassword(len(p.text)) {
		hint = "8 to 63 characters   Tab: show   Esc: cancel"
	}
	c := d.cfg.Text
	c.A = 0x90
	d.fonts.Left(img, d.fonts.Clip(hint, 11, w-2*pad), pad, 79, 11, c)
}

func (d *Dock) promptKey(e xproto.KeyPressEvent) {
	p := d.menu.prompt
	key := d.x.Key(e)
	k := key.Sym
	switch {
	case k == ui.KeyBackspace:
		if len(p.text) > 0 {
			p.text = p.text[:len(p.text)-1]
		}
	case k == ui.KeyTab:
		p.show = !p.show
	case k == ui.KeyReturn:
		if validPassword(len(p.text)) {
			n, text := p.net, string(p.text)
			d.closeMenu()
			d.joinWifi(n, text)
		}
		return
	case e.State&xproto.ModMaskControl != 0:
		if e.Detail == 55 { // V, in any layout
			xproto.ConvertSelection(d.x.Conn, d.menuWin, d.x.Atom("CLIPBOARD"),
				d.x.Atom("UTF8_STRING"), d.x.Atom("AURA_PASTE"), e.Time)
		}
		return
	case key.Text >= ' ' && key.Text <= '~':
		p.add(string(key.Text))
	default:
		return
	}
	d.drawMenu()
}

// add appends printable ASCII, the only characters a WPA password can have.
func (p *Prompt) add(s string) {
	for _, r := range strings.TrimRight(s, "\r\n") {
		if r >= ' ' && r <= '~' && len(p.text) < 63 {
			p.text = append(p.text, byte(r))
		}
	}
}

func (d *Dock) paste() {
	p := d.menu.prompt
	if p == nil {
		return
	}
	p.add(string(d.x.Prop(d.menuWin, "AURA_PASTE", 256)))
	xproto.DeleteProperty(d.x.Conn, d.menuWin, d.x.Atom("AURA_PASTE"))
	d.drawMenu()
}
