package dock

import (
	"image"
	"image/color"
	"strings"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"github.com/unra73d/x11-aura-go/internal/widget"
)

// Prompt asks the user for a text, as a widget asked with aura.ask.
type Prompt struct {
	ask  *widget.Ask
	text []byte
	show bool
	err  string
	busy bool
}

const promptW, promptH = 300, 96

func (d *Dock) openWidgetAsk(it *Item, a *widget.Ask) {
	i := d.indexOf(it)
	if i < 0 || a == nil {
		return
	}
	if d.menu != nil {
		d.closeMenu()
	}
	p := &Prompt{ask: a, show: !a.Secret}
	d.showMenu(&Menu{item: it, prompt: p, rect: d.beside(i, promptW, promptH)}, 0)
	if d.menu != nil && d.menu.prompt != p {
		// the menu could not take the pointer
		return
	}
}

func (p *Prompt) clear() {
	for i := range p.text {
		p.text[i] = 0
	}
	p.text = nil
}

func (d *Dock) drawPrompt(img *image.RGBA) {
	pr, p, w := d.menu.prompt, d.paint, img.Rect.Dx()
	const pad = 12
	a := pr.ask
	title := "Text"
	action := "OK"
	if a != nil {
		title = a.Title
		if title == "" {
			title = "Text"
		}
		action = a.Action
		if action == "" {
			action = "OK"
		}
	}
	p.LabelIn(img, image.Rect(pad, 8, w-pad-36, 28), title, ui.Title, ui.Left, color.NRGBA{})
	lang := d.x.LayoutName(d.group)
	p.LabelIn(img, image.Rect(w-pad-60, 8, w-pad, 28), lang, ui.Hint, ui.Right, p.Accent)

	text := string(pr.text)
	if a != nil && a.Secret && !pr.show {
		text = strings.Repeat("•", len(pr.text))
	}
	f := ui.NewField(text)
	p.FieldBox(img, image.Rect(pad, 34, w-pad, 34+ui.ControlHeight), &f, "", true, nil)

	hint := "Enter: " + action + "   Esc: cancel"
	if a != nil && a.Secret {
		hint = "Enter: " + action + "   Tab: show   Esc: cancel"
	}
	c := color.NRGBA{}
	if pr.err != "" {
		hint, c = pr.err, ui.Red
	}
	p.LabelIn(img, image.Rect(pad, 70, w-pad, 90), hint, ui.Hint, ui.Left, c)
}

func (d *Dock) promptKey(e xproto.KeyPressEvent) {
	p := d.menu.prompt
	if p == nil || p.busy {
		return
	}
	key := d.x.Key(e)
	k := key.Sym
	switch {
	case k == ui.KeyBackspace:
		if len(p.text) > 0 {
			p.text = p.text[:len(p.text)-1]
		}
		p.err = ""
	case k == ui.KeyTab:
		if p.ask != nil && p.ask.Secret {
			p.show = !p.show
		}
	case k == ui.KeyReturn:
		d.submitPrompt(p)
		return
	case e.State&xproto.ModMaskControl != 0:
		if e.Detail == 55 { // V, in any layout
			xproto.ConvertSelection(d.x.Conn, d.menuWin, d.x.Atom("CLIPBOARD"),
				d.x.Atom("UTF8_STRING"), d.x.Atom("AURA_PASTE"), e.Time)
		}
		return
	case key.Text >= ' ' && key.Text <= '~':
		p.add(key, string(key.Text))
	default:
		return
	}
	d.drawMenu()
}

func (d *Dock) submitPrompt(p *Prompt) {
	text := string(p.text)
	a := p.ask
	if a == nil {
		d.closeMenu()
		return
	}
	p.busy = true
	p.err = ""
	widget.Shared().AskCheck(a, text, func(msg string, err error) {
		if d.menu == nil || d.menu.prompt != p {
			return
		}
		p.busy = false
		if err != nil {
			p.err = err.Error()
			d.drawMenu()
			return
		}
		if msg != "" {
			p.err = msg
			d.drawMenu()
			return
		}
		d.closeMenu()
		widget.Shared().AskDone(a, text)
	})
}

// add appends printable ASCII, up to what the question allows.
func (p *Prompt) add(key ui.Key, s string) {
	maxLen := 4096
	if p.ask != nil && p.ask.Max > 0 {
		maxLen = p.ask.Max
	}
	for _, r := range strings.TrimRight(s, "\r\n") {
		if r >= ' ' && r <= '~' && len(p.text) < maxLen {
			p.text = append(p.text, byte(r))
		}
	}
	p.err = ""
}

func (d *Dock) paste() {
	if d.menu == nil || d.menu.prompt == nil {
		return
	}
	p := d.menu.prompt
	p.add(ui.Key{}, string(d.x.Prop(d.menuWin, "AURA_PASTE", 256)))
	xproto.DeleteProperty(d.x.Conn, d.menuWin, d.x.Atom("AURA_PASTE"))
	d.drawMenu()
}
