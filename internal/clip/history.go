package clip

import (
	"bytes"
	"fmt"
	"image"
	"image/png"
	"slices"
	"strings"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xfixes"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/picker"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const (
	maxText  = 1 << 20
	maxImage = 32 << 20
	maxTotal = 64 << 20 // of all things together
)

// The types worth keeping, when a program offers them.
var kept = []string{"UTF8_STRING", "text/html", "text/uri-list", "x-special/gnome-copied-files", "image/png"}

// Password managers mark what must not be remembered.
var secret = []string{"x-kde-passwordManagerHint", "org.nspasteboard.ConcealedType"}

// thing is something that was copied, in all of its types.
type thing struct {
	data map[string][]byte
	icon *image.RGBA
}

func (t *thing) size() (n int) {
	for _, b := range t.data {
		n += len(b)
	}
	return n
}

func (t *thing) same(o *thing) bool {
	if a, b := t.data["UTF8_STRING"], o.data["UTF8_STRING"]; a != nil || b != nil {
		return bytes.Equal(a, b)
	}
	return bytes.Equal(t.data["image/png"], o.data["image/png"])
}

// label is the first line of a text, or what else it is.
func (t *thing) label() (name, hint string) {
	s := string(t.data["UTF8_STRING"])
	if t.data["x-special/gnome-copied-files"] != nil {
		hint = "Files"
	}
	if strings.TrimSpace(s) == "" {
		if b := t.data["image/png"]; b != nil {
			if c, err := png.DecodeConfig(bytes.NewReader(b)); err == nil {
				return "Picture", fmt.Sprintf("%d × %d", c.Width, c.Height)
			}
			return "Picture", ""
		}
		return "Blank text", ""
	}
	s = strings.TrimSpace(s)
	if n := strings.Count(s, "\n"); n > 0 && hint == "" {
		hint = fmt.Sprintf("%d lines", n+1)
	}
	if r := []rune(s[:min(len(s), 2000)]); len(r) > 200 {
		s = string(r[:200])
	}
	return strings.Join(strings.Fields(s), " "), hint
}

type history struct {
	x      *ui.X
	box    *picker.Box
	clip   *ui.Clipboard
	max    int
	things []*thing // the newest first
	holds  *thing   // to offer when its owner ends
	brief  bool     // the content goes when its program does
	hidden bool     // the owner does not want it remembered
	settle *time.Timer
	serial int // of the clipboard; an answer to an older question is ignored
}

func newHistory(x *ui.X) (*history, error) {
	h := &history{x: x, box: picker.New(x, "aura-clip"), settle: time.NewTimer(time.Hour)}
	h.settle.Stop()
	h.clip = ui.NewClipboard(x, h.box.Window())
	if err := ui.Extension(x.Conn, "XFIXES"); err != nil {
		return nil, err
	}
	if _, err := xfixes.QueryVersion(x.Conn, 5, 0).Reply(); err != nil {
		return nil, err
	}
	xfixes.SelectSelectionInput(x.Conn, h.box.Window(), x.Atom("CLIPBOARD"), xfixes.SelectionEventMaskSetSelectionOwner|
		xfixes.SelectionEventMaskSelectionWindowDestroy|xfixes.SelectionEventMaskSelectionClientClose)
	h.box.Hint = "Find something you copied"
	h.box.Search = h.search
	h.box.Delete = func(c *picker.Choice) { h.forget(c.Is) }
	return h, nil
}

// forget removes one thing. It must also not come back when its program ends.
func (h *history) forget(is any) {
	h.things = slices.DeleteFunc(h.things, func(t *thing) bool { return is == t })
	if is == h.holds {
		h.holds = nil
	}
}

func (h *history) apply(c *Config) {
	h.max = c.Max
	h.trim()
	h.box.Theme, h.box.Key, h.box.Rows = c.Theme, c.Key, c.Rows
	h.box.Apply()
}

func (h *history) search(text, other string) (list []*picker.Choice) {
	q := []string{strings.ToLower(strings.TrimSpace(text)), strings.ToLower(strings.TrimSpace(other))}
	for _, t := range h.things {
		name, hint := t.label()
		if q[0] != "" {
			s := strings.ToLower(string(t.data["UTF8_STRING"]) + "\n" + name)
			if !strings.Contains(s, q[0]) && (q[1] == "" || !strings.Contains(s, q[1])) {
				continue
			}
		}
		list = append(list, &picker.Choice{Name: name, Hint: hint, Is: t, Icon: t.picture,
			Run: func() error { h.offer(t); return nil }})
	}
	if q[0] == "" && len(h.things) > 0 {
		list = append(list, &picker.Choice{Name: "Forget everything", Confirm: "Forget everything that was copied?",
			Run: func() error {
				h.things, h.holds = nil, nil
				h.clip.Own(map[string][]byte{}, 0)
				return nil
			}})
	}
	return list
}

func (t *thing) picture(size int) *image.RGBA {
	b := t.data["image/png"]
	if b == nil {
		return nil
	}
	if t.icon == nil {
		if c, err := png.DecodeConfig(bytes.NewReader(b)); err != nil || c.Width*c.Height > 50e6 {
			return nil
		}
		if img, err := png.Decode(bytes.NewReader(b)); err == nil {
			t.icon = ui.Fit(img, size)
		}
	}
	return t.icon
}

// offer makes a thing the content of the clipboard.
func (h *history) offer(t *thing) {
	h.remember(t)
	h.holds, h.brief = t, false
	data := map[string][]byte{}
	for k, v := range t.data {
		data[k] = v
	}
	h.clip.Own(data, 0)
}

// remember puts a thing first in the list. What has no text and no picture is kept for its
// program's end, but it is nothing to show there.
func (h *history) remember(t *thing) {
	if len(t.data["UTF8_STRING"]) == 0 && t.data["image/png"] == nil {
		return
	}
	h.things = slices.DeleteFunc(h.things, func(o *thing) bool { return o == t || o.same(t) })
	h.things = slices.Insert(h.things, 0, t)
	h.trim()
}

func (h *history) trim() {
	if len(h.things) > h.max && h.max > 0 {
		h.things = slices.Delete(h.things, h.max, len(h.things))
	}
	total := 0
	for i, t := range h.things {
		if total += t.size(); total > maxTotal && i > 0 {
			h.things = slices.Delete(h.things, i, len(h.things))
			return
		}
	}
}

func (h *history) handle(ev xgb.Event) {
	if h.x.Poked(ev, selection) {
		h.box.Show(0)
		return
	}
	e, ok := ev.(xfixes.SelectionNotifyEvent)
	if !ok {
		if !h.clip.Handle(ev) {
			h.box.Handle(ev)
		}
		return
	}
	h.serial++
	switch {
	case e.Owner == h.box.Window():
	case e.Owner == xproto.WindowNone:
		if h.brief {
			h.holds = nil
		}
		if h.holds != nil && !h.hidden { // the program has ended: keep what it had
			h.offer(h.holds)
		}
	default:
		h.settle.Reset(100 * time.Millisecond) // some programs copy the same thing several times
	}
}

// changed reads what another program has copied.
func (h *history) changed() {
	serial := h.serial
	h.clip.Targets(func(types []string) { h.take(serial, types, h.clip.Read) })
}

// take reads the offered types one after the other, and keeps what it may.
func (h *history) take(serial int, types []string, read func(string, func([]byte))) {
	if serial != h.serial || len(types) == 0 {
		return
	}
	h.brief = slices.Contains(types, ui.Brief)
	h.hidden = slices.ContainsFunc(types, func(t string) bool { return slices.Contains(secret, t) })
	if h.hidden {
		h.holds = nil
		return
	}
	t := &thing{data: map[string][]byte{}}
	var next func(left []string)
	next = func(left []string) {
		for len(left) > 0 && !slices.Contains(types, left[0]) {
			left = left[1:]
		}
		if len(left) > 0 {
			read(left[0], func(b []byte) {
				limit := maxText
				if left[0] == "image/png" {
					limit = maxImage
				}
				if len(b) > 0 && len(b) <= limit {
					t.data[left[0]] = b
				}
				if serial == h.serial {
					next(left[1:])
				}
			})
			return
		}
		if len(t.data) == 0 {
			return
		}
		h.holds = t
		h.remember(t)
	}
	next(kept)
}
