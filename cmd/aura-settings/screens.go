package main

import (
	"fmt"
	"image"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/screens"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// trial is a new arrangement of the monitors. It goes back by itself, in case nothing can be seen.
type trial struct {
	x      *ui.X
	list   []*screens.Output
	places []string // of each monitor, seen from the one before it that is on
	before string   // the arrangement to go back to, or "" if nothing is on trial
	end    time.Time
}

const trialTime = 15 * time.Second

var placeNames = []string{"right|To the right", "left|To the left", "below|Below", "above|Above", "same|Same picture"}

func (t *trial) read() error {
	list, _, err := screens.Read(t.x)
	if err != nil {
		return err
	}
	t.list, t.places = list, make([]string, len(list))
	for i, o := range list {
		t.places[i] = "right"
		if ref := t.next(i); ref != nil && o.On {
			t.places[i] = placeOf(o.Area(), ref.Area())
		}
	}
	return nil
}

// next is the monitor that monitor i is placed next to.
func (t *trial) next(i int) *screens.Output {
	for _, o := range slices.Backward(t.list[:i]) {
		if o.On {
			return o
		}
	}
	return nil
}

func placeOf(r, ref image.Rectangle) string {
	switch {
	case r.Min.X >= ref.Max.X:
		return "right"
	case r.Max.X <= ref.Min.X:
		return "left"
	case r.Min.Y >= ref.Max.Y:
		return "below"
	case r.Max.Y <= ref.Min.Y:
		return "above"
	}
	return "same"
}

// arrange computes where every monitor goes.
func (t *trial) arrange() {
	for i, o := range t.list {
		ref := t.next(i)
		if !o.On || ref == nil {
			o.At = image.Point{}
			continue
		}
		r, s := ref.Area(), o.Size()
		switch t.places[i] {
		case "left":
			o.At = image.Pt(r.Min.X-s.X, r.Min.Y)
		case "below":
			o.At = image.Pt(r.Min.X, r.Max.Y)
		case "above":
			o.At = image.Pt(r.Min.X, r.Min.Y-s.Y)
		case "same":
			o.At = r.Min
		default:
			o.At = image.Pt(r.Max.X, r.Min.Y)
		}
	}
}

// try applies a change, and starts the time after which it goes back.
func (t *trial) try(change func()) error {
	before := t.before
	if before == "" {
		before = screens.Encode(t.list)
	}
	change()
	t.arrange()
	err := screens.Apply(t.x, t.list)
	t.before, t.end = before, time.Now().Add(trialTime)
	if err != nil {
		t.back()
	}
	return err
}

func (t *trial) back() error {
	err := t.read()
	if err == nil {
		if err = screens.Decode(t.before, t.list); err == nil {
			err = screens.Apply(t.x, t.list)
		}
	}
	t.before = ""
	t.read()
	return err
}

func (t *trial) keep() error {
	t.before = ""
	return screens.Save(t.list)
}

// options makes the rows of the page.
func (t *trial) options() (list []option) {
	if t.before == "" {
		if err := t.read(); err != nil {
			return []option{{kind: heading, label: err.Error()}}
		}
	}
	on := 0
	for _, o := range t.list {
		if o.On {
			on++
		}
	}
	for i, o := range t.list {
		list = append(list, option{kind: heading, label: o.Name})
		if len(t.list) > 1 {
			list = append(list, option{kind: toggle, label: "Use this screen",
				read:  func() string { return strconv.FormatBool(o.On) },
				write: func(v string) error { return t.try(func() { o.On = v == "true" }) }})
		}
		if !o.On {
			continue
		}
		mode := option{kind: pick, label: "Size", read: func() string { return o.Mode.String() },
			write: func(v string) error {
				return t.try(func() {
					for _, m := range o.Modes {
						if m.String() == v {
							o.Mode = m
						}
					}
				})
			}}
		for _, m := range o.Modes {
			mode.choices = append(mode.choices, fmt.Sprintf("%s|%d × %d, %.0f Hz", m, m.W, m.H, m.Hz))
		}
		list = append(list, mode)
		var turned []string
		for i, name := range []string{"0|No", "1|Clockwise", "2|Upside down", "3|Counterclockwise"} {
			if o.CanTurn[i] {
				turned = append(turned, name)
			}
		}
		if len(turned) > 1 {
			list = append(list, option{kind: pick, label: "Turned", choices: turned,
				read: func() string { return strconv.Itoa(o.Turn) },
				write: func(v string) error {
					return t.try(func() { o.Turn, _ = strconv.Atoi(v) })
				}})
		}
		if on > 1 {
			list = append(list, option{kind: toggle, label: "Main screen", help: "The dock and the notifications are there",
				read: func() string { return strconv.FormatBool(o.Primary) },
				write: func(string) error {
					return t.try(func() {
						for _, p := range t.list {
							p.Primary = p == o
						}
					})
				}})
		}
		if ref := t.next(i); ref != nil {
			list = append(list, option{kind: pick, label: "Place", help: "Seen from " + ref.Name, choices: placeNames,
				read:  func() string { return t.places[i] },
				write: func(v string) error { return t.try(func() { t.places[i] = v }) }})
		}
	}
	return list
}

// drawTrial asks whether the new arrangement is good.
func (w *window) drawTrial(img *image.RGBA) {
	t := w.trial
	if t.before == "" {
		return
	}
	r := image.Rect(navW+12, w.size.Y-64, w.size.X-12, w.size.Y-10)
	ui.RoundRect(img, r, 10, ui.Fade(w.Accent, 0xff))
	ui.RoundRect(img, r.Inset(2), 8, w.Background)
	left := max(0, int(time.Until(t.end).Round(time.Second)/time.Second))
	mid := (r.Min.Y + r.Max.Y) / 2
	w.Thin.Left(img, fmt.Sprintf("Is the picture good? It goes back in %d s", left), r.Min.X+16, mid, textPx, w.Text)
	done := func(f func() error) func() {
		return func() {
			if err := f(); err != nil {
				w.failure = err.Error()
			}
			w.build()
		}
	}
	w.Button(img, image.Rect(r.Max.X-200, mid-16, r.Max.X-106, mid+16), "Go back", done(t.back))
	w.Button(img, image.Rect(r.Max.X-100, mid-16, r.Max.X-10, mid+16), "Keep", done(t.keep))
}

// --- hotkeys ---

func hotkeyOption() option {
	o := option{kind: list, label: "Add a hotkey", help: "keys = command, for example super+t = xterm. none turns one off"}
	o.check = func(v string) error {
		k, cmd, ok := strings.Cut(v, "=")
		if !ok || strings.TrimSpace(cmd) == "" {
			return fmt.Errorf("write keys = command")
		}
		_, _, err := ui.ParseHotkey(strings.TrimSpace(k))
		return err
	}
	path := conf.Path("session")
	o.lines = func() (list []string) {
		if f, err := conf.Open(path); err == nil {
			for _, k := range f.Keys("key.") {
				list = append(list, strings.TrimPrefix(k, "key.")+" = "+f.Get(k, ""))
			}
		}
		return list
	}
	o.store = func(lines []string) error {
		f, err := conf.Open(path)
		if err != nil {
			return err
		}
		have := map[string]string{}
		for _, l := range lines {
			k, cmd, _ := strings.Cut(l, "=")
			have["key."+strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(cmd)
		}
		for _, k := range f.Keys("key.") {
			if _, ok := have[k]; !ok {
				f.Set(k, "none") // without a line the default would come back
			}
		}
		for _, k := range slices.Sorted(maps.Keys(have)) {
			f.Set(k, have[k])
		}
		if err := f.Save(); err != nil {
			return err
		}
		return (&option{file: "session"}).tell()
	}
	return o
}
