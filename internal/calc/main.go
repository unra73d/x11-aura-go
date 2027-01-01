// Package calc is a calculator. It shows the result while the sum is typed, and remembers the last ones.
package calc

import (
	"errors"
	"fmt"
	"image"
	"image/draw"
	"log"
	"math/big"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"unicode"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/part"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const (
	pad     = 14
	gap     = 6
	screenH = 96 // the sum and its result
	lineH   = 24 // of the history
	maxKept = 100
)

type window struct {
	*ui.Paint
	x      *ui.X
	win    xproto.Window
	gc     xproto.Gcontext
	size   image.Point
	clip   *ui.Clipboard
	closed bool
	dirty  bool

	field ui.Field
	ans   *big.Float
	now   *big.Float // of what is typed, or nil
	err   error
	box   image.Rectangle // of the sum
	fresh bool            // the field has a result, and the next digit starts a new sum
	past  []string
	up    int // how far the history was moved
	path  string
}

func Main() {
	log.SetFlags(0)
	log.SetPrefix("aura-calc: ")
	if len(os.Args) > 1 { // without a window
		v, err := Eval(strings.Join(os.Args[1:], " "), nil)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(Format(v))
		return
	}
	hup := make(chan os.Signal, 1)
	signal.Notify(hup, syscall.SIGHUP)
	part.Frugal(1)
	theme := conf.Logged(conf.LoadTheme())
	if err := ui.Prepare(); err != nil {
		log.Fatal(err)
	}
	x, err := ui.Open()
	if err != nil {
		log.Fatal(err)
	}
	w := &window{x: x, path: filepath.Join(conf.DataDir(), "aura", "calc"), dirty: true}
	w.setTheme(theme)
	if b, err := os.ReadFile(w.path); err == nil {
		w.past = strings.Split(strings.TrimSpace(string(b)), "\n")
		if w.past[0] == "" {
			w.past = nil
		}
	}
	icon := ui.LoadIcon(apps.FindIcon("aura-calc", "", 48), 48)
	w.win, w.gc, w.size = x.Normal("aura-calc", "Calculator", image.Pt(340, 520), image.Pt(280, 400), icon, xproto.EventMaskPropertyChange)
	w.clip = ui.NewClipboard(x, w.win)
	x.Solid(w.win, w.Background)
	w.draw()
	x.Raise(w.win)
	events := x.Events()
	for !w.closed {
		select {
		case ev, ok := <-events:
			if !ok {
				return
			}
			w.handle(ev)
		case <-hup:
			w.setTheme(conf.Logged(conf.LoadTheme()))
		}
		if len(events) == 0 {
			w.draw()
		}
	}
}

func (w *window) setTheme(t conf.Theme) {
	t.Background.A = 0xff
	w.Paint, w.dirty = ui.NewPaint(t), true
	w.x.Solid(w.win, t.Background)
}

func (w *window) compute() {
	w.now, w.err = nil, nil
	if s := strings.TrimSpace(w.field.String()); s != "" {
		w.now, w.err = Eval(s, w.ans)
	}
	w.dirty = true
}

// put types into the sum. After a result an operator goes on with it, and anything else starts anew.
func (w *window) put(s string) {
	if w.fresh && !strings.ContainsAny(s[:1], "+-*/^%!)") && !strings.HasPrefix(s, "×") && !strings.HasPrefix(s, "÷") && !strings.HasPrefix(s, "−") {
		w.field = ui.Field{}
	}
	w.fresh = false
	w.field.Insert(s)
	w.compute()
}

func (w *window) enter() {
	w.compute()
	if w.now == nil {
		return
	}
	s, r := strings.TrimSpace(w.field.String()), Format(w.now)
	w.ans = w.now
	if s != r {
		w.past = append(w.past, s+" = "+r)
		w.past = w.past[max(0, len(w.past)-maxKept):]
		err := errors.Join(os.MkdirAll(filepath.Dir(w.path), 0o700), conf.WriteFile(w.path, []byte(strings.Join(w.past, "\n")+"\n")))
		if err != nil {
			log.Print(err)
		}
	}
	w.field, w.fresh, w.up = ui.NewField(r), true, 0
	w.compute()
}

func (w *window) back() {
	if w.fresh {
		w.field, w.fresh = ui.Field{}, false
	} else if w.field.At > 0 {
		w.field.Text = append(w.field.Text[:w.field.At-1:w.field.At-1], w.field.Text[w.field.At:]...)
		w.field.At--
	}
	w.compute()
}

func (w *window) clear() {
	w.field, w.fresh = ui.Field{}, false
	w.compute()
}

func (w *window) handle(ev xgb.Event) {
	if w.clip.Handle(ev) {
		return
	}
	switch e := ev.(type) {
	case xproto.ExposeEvent:
		w.dirty = true
	case xproto.ConfigureNotifyEvent:
		if s := image.Pt(int(e.Width), int(e.Height)); s != w.size {
			w.size, w.dirty = s, true
		}
	case xproto.ClientMessageEvent:
		w.closed = w.closed || w.x.Asked(e)
	case xproto.MotionNotifyEvent:
		w.dirty = w.Point(e.EventX, e.EventY) || w.dirty
		w.x.OverText(w.win, image.Pt(int(e.EventX), int(e.EventY)).In(w.box))
	case xproto.LeaveNotifyEvent:
		w.dirty = w.Leave() || w.dirty
	case xproto.ButtonPressEvent:
		switch e.Detail {
		case 1:
			w.Click(e.EventX, e.EventY)
		case 4:
			w.up = min(w.up+1, max(0, len(w.past)-1))
		case 5:
			w.up = max(0, w.up-1)
		}
		w.dirty = true
	case xproto.KeyPressEvent:
		w.key(w.x.Key(e), e.Time)
		w.dirty = true
	}
}

func (w *window) key(k ui.Key, t xproto.Timestamp) {
	is := func(r rune) bool { return unicode.ToLower(ui.Rune(k.Sym)) == r || unicode.ToLower(k.Other) == r }
	switch {
	case k.Ctrl && is('c'):
		if w.now != nil {
			s := strings.ReplaceAll(Format(w.now), " ", "") // other programs want plain digits
			w.clip.Own(map[string][]byte{"UTF8_STRING": []byte(s)}, t)
		}
	case k.Ctrl && is('v'):
		w.clip.Read("UTF8_STRING", func(b []byte) {
			if s := strings.TrimSpace(strings.ToValidUTF8(string(b), "")); s != "" {
				w.put(s)
			}
		})
	case k.Ctrl && (is('q') || is('w')):
		w.closed = true
	case k.Sym == ui.KeyEscape:
		if len(w.field.Text) == 0 {
			w.closed = true
		}
		w.clear()
	case k.Sym == ui.KeyReturn, k.Text == '=':
		w.enter()
	case k.Sym == ui.KeyBackspace && !k.Ctrl:
		w.back()
	case k.Sym >= 0xffaa && k.Sym <= 0xffaf: // the number pad
		w.put(string("*+,-./"[k.Sym-0xffaa]))
	case k.Sym == ui.KeyUp && len(w.past) > 0: // the last sum again
		s, _, _ := strings.Cut(w.past[len(w.past)-1], " = ")
		w.field, w.fresh = ui.NewField(s), false
		w.compute()
	case !k.Ctrl && k.Text > ' ':
		w.put(string(k.Text))
	default:
		if w.field.Press(w.x, w.win, k, t) {
			w.fresh = false
			w.compute()
		}
	}
}

var keys = [][]string{
	{"C", "(", ")", "⌫"},
	{"√", "^", "%", "÷"},
	{"7", "8", "9", "×"},
	{"4", "5", "6", "−"},
	{"1", "2", "3", "+"},
	{"0", ".", "="},
}

func (w *window) press(k string) {
	switch k {
	case "C":
		w.clear()
	case "⌫":
		w.back()
	case "=":
		w.enter()
	default:
		w.put(k)
	}
}

func (w *window) draw() {
	if !w.dirty {
		return
	}
	w.dirty = false
	img := w.Begin(w.size)
	draw.Draw(img, img.Rect, image.NewUniform(w.Background), image.Point{}, draw.Src)
	dim := ui.Fade(w.Text, 0x80)
	keyH := min(54, (w.size.Y*6/10)/len(keys))
	top := w.size.Y - pad - keyH*len(keys) + gap
	wide := w.size.X - 2*pad

	y := top - screenH - lineH
	for i := len(w.past) - 1 - w.up; i >= 0 && y > 4; i-- {
		line := w.past[i]
		_, result, _ := strings.Cut(line, " = ")
		r := image.Rect(pad-6, y, w.size.X-pad+6, y+lineH)
		w.ButtonAs(img, r, "", ui.ButtonStyle{Kind: ui.Quiet}, func() { w.put(strings.ReplaceAll(result, " ", "")) })
		s := w.ClipText(line, ui.Small, wide)
		w.LabelIn(img, image.Rect(w.size.X-pad-w.TextWidth(s, ui.Small), y, w.size.X-pad, y+lineH), s, ui.Small, ui.Right, dim)
		y -= lineH
	}

	w.box = image.Rect(pad, top-screenH, w.size.X-pad, top-gap*2)
	box := w.box
	field := image.Rect(box.Min.X+ui.FieldPadLeft, box.Min.Y+4, box.Max.X-ui.FieldPadRight, box.Min.Y+4+ui.ControlHeight)
	w.FieldBoxIn(img, box, field, &w.field, "", true, nil)
	result, c := "", w.Text
	switch {
	case w.fresh:
	case w.now != nil:
		result = "= " + Format(w.now)
	case w.err != nil && w.err != errSyntax: // unfinished sums are no mistake
		result, c = strings.ToUpper(w.err.Error()[:1])+w.err.Error()[1:], ui.Red
	}
	resultR := image.Rect(field.Min.X, box.Max.Y-24-13, field.Max.X, box.Max.Y-24+13)
	w.ContentTextIn(img, resultR, result, true, ui.Right, c)

	for i, row := range keys {
		for j, k := range row {
			from, to := j, j+1
			if len(row) == 3 { // the zero is wide
				if to = j + 2; j > 0 {
					from = j + 1
				}
			}
			r := image.Rect(pad+from*(wide+gap)/4, top+i*keyH, pad+to*(wide+gap)/4-gap, top+(i+1)*keyH-gap)
			st := ui.ButtonStyle{}
			switch {
			case k == "=":
				st.Kind = ui.Primary
			case i < 2 || j == 3:
				st.Color = w.Accent
			}
			label := k
			if label == "⌫" { // fonts rarely have it
				label = "Del"
			}
			w.ButtonAs(img, r, label, st, func() { w.press(k) })
		}
	}
	w.x.Put(w.win, w.gc, img)
}
