package settings

import (
	"fmt"
	"image"
	"image/color"
	"slices"
	"strconv"
	"time"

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
	if on > 1 {
		list = append(list, option{kind: monitors, label: "Arrangement"})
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
	w.Card(img, r, ui.CardStyle{Fill: w.Background, Accent: ui.Fade(w.Accent, 0xff)})
	left := max(0, int(time.Until(t.end).Round(time.Second)/time.Second))
	mid := (r.Min.Y + r.Max.Y) / 2
	w.Spot(r, func() {})
	w.LabelIn(img, image.Rect(r.Min.X+16, r.Min.Y, r.Max.X-210, r.Max.Y),
		fmt.Sprintf("Is the picture good? It goes back in %d s", left), ui.Body, ui.Left, color.NRGBA{})
	w.Button(img, image.Rect(r.Max.X-200, mid-ui.ButtonHeight/2, r.Max.X-106, mid+ui.ButtonHeight/2), "Go back", func() { w.report(t.back()) })
	w.Button(img, image.Rect(r.Max.X-100, mid-ui.ButtonHeight/2, r.Max.X-10, mid+ui.ButtonHeight/2), "Keep", func() { w.report(t.keep()) })
}

// drawMonitors shows how the monitors stand. They can be dragged around each other.
func (w *window) drawMonitors(img *image.RGBA, r image.Rectangle) {
	t := w.trial
	var all image.Rectangle
	for _, o := range t.list {
		if o.On {
			all = all.Union(o.Area())
		}
	}
	if all.Empty() {
		return
	}
	w.Card(img, r, ui.CardStyle{Fill: ui.Mixed(w.Background, color.NRGBA{A: 255}, 0x40)})
	scale := min(float64(r.Dx()-60)/float64(all.Dx()), float64(r.Dy()-40)/float64(all.Dy()), 0.16)
	size := image.Pt(int(float64(all.Dx())*scale), int(float64(all.Dy())*scale))
	origin := r.Min.Add(r.Size().Sub(size).Div(2))
	small := func(a image.Rectangle) image.Rectangle {
		f := func(p image.Point) image.Point {
			return origin.Add(image.Pt(int(float64(p.X-all.Min.X)*scale), int(float64(p.Y-all.Min.Y)*scale)))
		}
		return image.Rectangle{Min: f(a.Min), Max: f(a.Max)}
	}
	for i, o := range t.list {
		if !o.On {
			continue
		}
		b := small(o.Area()).Inset(2)
		if w.moving == i+1 {
			b = b.Add(w.movedBy)
		}
		hover := w.Spot(b, func() {
			start := w.mouse
			w.hold(func(at image.Point, done bool) {
				w.moving, w.movedBy = i+1, at.Sub(start)
				if !done {
					return
				}
				w.moving = 0
				by := at.Sub(start)
				if by.X*by.X+by.Y*by.Y < 100 {
					return
				}
				centre := b.Min.Add(b.Size().Div(2))
				w.report(t.drop(i, centre.Add(by), small))
			})
		})
		c := ui.Mixed(w.Background, w.Text, 0x30)
		if hover || w.moving == i+1 {
			c = ui.Mixed(w.Background, w.Accent, 0x60)
		}
		w.Card(img, b, ui.CardStyle{Fill: c, Border: true})
		mid := b.Min.Add(b.Size().Div(2))
		w.LabelIn(img, image.Rect(b.Min.X+5, b.Min.Y, b.Max.X-5, mid.Y+2), o.Name, ui.Title, ui.Center, color.NRGBA{})
		w.LabelIn(img, image.Rect(b.Min.X+5, mid.Y, b.Max.X-5, b.Max.Y), fmt.Sprintf("%d × %d", o.Size().X, o.Size().Y), ui.Hint, ui.Center, ui.Fade(w.Text, 0xb0))
	}
}

var opposite = map[string]string{"right": "left", "left": "right", "below": "above", "above": "below", "same": "same"}

// drop puts monitor i to the side of its neighbour where it was let go. small gives the places on the map.
func (t *trial) drop(i int, at image.Point, small func(image.Rectangle) image.Rectangle) error {
	ref, turned := t.next(i), false
	k := i
	if ref == nil { // the first one: the next one moves instead
		for j := i + 1; j < len(t.list); j++ {
			if t.list[j].On && t.next(j) == t.list[i] {
				ref, turned, k = t.list[j], true, j
				break
			}
		}
	}
	if ref == nil {
		return nil
	}
	place := side(at, small(ref.Area()))
	if turned {
		place = opposite[place]
	}
	if place == t.places[k] {
		return nil
	}
	return t.try(func() { t.places[k] = place })
}

// side tells where a point is, seen from the middle of r.
func side(at image.Point, r image.Rectangle) string {
	d := at.Sub(r.Min.Add(r.Size().Div(2)))
	x, y := float64(d.X)/float64(max(1, r.Dx())), float64(d.Y)/float64(max(1, r.Dy()))
	switch {
	case x >= 0 && x >= max(y, -y):
		return "right"
	case x < 0 && -x >= max(y, -y):
		return "left"
	case y > 0:
		return "below"
	}
	return "above"
}
