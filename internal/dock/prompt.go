package dock

import (
	"image"
	"image/color"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/keyboard"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"github.com/unra73d/x11-aura-go/internal/widget"
)

// Prompt asks the user for a text, as a widget asked with aura.ask.
type Prompt struct {
	ask   *widget.Ask
	field ui.Secret
	err   string
	busy  bool
}

const promptW, promptH = 300, 96

func promptMax(a *widget.Ask) int {
	if a != nil && a.Max > 0 {
		return a.Max
	}
	return 4096
}

func (d *Dock) openWidgetAsk(it *Item, a *widget.Ask) {
	i := d.indexOf(it)
	if i < 0 || a == nil {
		return
	}
	if d.menu != nil {
		d.closeMenu()
	}
	p := &Prompt{ask: a, field: ui.NewSecret(promptMax(a))}
	p.field.SetMasked(a.Secret)
	p.field.SetASCII(true)
	d.showMenu(&Menu{item: it, prompt: p, rect: d.beside(i, promptW, promptH)}, 0)
	if d.menu != nil && d.menu.prompt != p {
		// the menu could not take the pointer
		return
	}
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
	lang := keyboard.ShortAt(d.x.Layouts(), d.group)
	p.LabelIn(img, image.Rect(w-pad-60, 8, w-pad, 28), lang, ui.Hint, ui.Right, p.Accent)

	p.SecretBox(img, image.Rect(pad, 34, w-pad, 34+ui.ControlHeight), &pr.field, "", true, nil)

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
	switch {
	case key.Sym == ui.KeyTab:
		if p.ask != nil && p.ask.Secret {
			p.field.ToggleMasked()
		}
	case key.Sym == ui.KeyReturn:
		d.submitPrompt(p)
		return
	default:
		if !p.field.Press(d.x, d.menuWin, key, e.Time) {
			return
		}
		p.err = ""
	}
	d.drawMenu()
}

func (d *Dock) submitPrompt(p *Prompt) {
	text := p.field.String()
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

func (d *Dock) paste() {
	if d.menu == nil || d.menu.prompt == nil {
		return
	}
	p := d.menu.prompt
	p.field.Paste(d.x, d.menuWin)
	p.err = ""
	d.drawMenu()
}
