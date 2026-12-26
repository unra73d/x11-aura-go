// Package screens reads and changes the arrangement of the monitors.
package screens

import (
	"cmp"
	"crypto/sha256"
	"errors"
	"fmt"
	"image"
	"math"
	"slices"
	"strings"

	"github.com/jezek/xgb/randr"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

type Mode struct {
	id   randr.Mode
	W, H int
	Hz   float64
}

func (m Mode) String() string { return fmt.Sprintf("%dx%d@%.2f", m.W, m.H, m.Hz) }

// Output is a socket with a monitor.
type Output struct {
	Name    string
	Modes   []Mode // the best one first
	On      bool
	Mode    Mode
	At      image.Point
	Turn    int // clockwise, in quarters
	Primary bool
	CanTurn [4]bool

	id    randr.Output
	key   string // tells this monitor from others
	crtc  randr.Crtc
	crtcs []randr.Crtc
}

// Size is the size on the desktop, after turning.
func (o *Output) Size() image.Point {
	if o.Turn%2 == 1 {
		return image.Pt(o.Mode.H, o.Mode.W)
	}
	return image.Pt(o.Mode.W, o.Mode.H)
}

func (o *Output) Area() image.Rectangle { return image.Rectangle{Min: o.At, Max: o.At.Add(o.Size())} }

var turns = []uint16{randr.RotationRotate0, randr.RotationRotate270, randr.RotationRotate180, randr.RotationRotate90}

// Probe makes the X server look at the sockets again. That can take a moment.
func Probe(x *ui.X) {
	if x.HasRandr {
		randr.GetScreenResources(x.Conn, x.Root).Reply()
	}
}

// Read lists the connected monitors. stale tells that a monitor which is gone still has a place.
func Read(x *ui.X) (list []*Output, stale bool, err error) {
	if !x.HasRandr {
		return nil, false, errors.New("the X server cannot arrange monitors")
	}
	res, err := randr.GetScreenResourcesCurrent(x.Conn, x.Root).Reply()
	if err != nil {
		return nil, false, err
	}
	modes := map[randr.Mode]Mode{}
	for _, m := range res.Modes {
		lines := float64(m.Vtotal)
		if m.ModeFlags&randr.ModeFlagDoubleScan != 0 {
			lines *= 2
		}
		if m.ModeFlags&randr.ModeFlagInterlace != 0 {
			lines /= 2
		}
		hz := 0.
		if m.Htotal > 0 && lines > 0 {
			hz = float64(m.DotClock) / float64(m.Htotal) / lines
		}
		modes[randr.Mode(m.Id)] = Mode{randr.Mode(m.Id), int(m.Width), int(m.Height), hz}
	}
	primary := randr.Output(0)
	if p, err := randr.GetOutputPrimary(x.Conn, x.Root).Reply(); err == nil {
		primary = p.Output
	}
	for _, id := range res.Outputs {
		o, err := randr.GetOutputInfo(x.Conn, id, res.ConfigTimestamp).Reply()
		if err != nil {
			continue
		}
		if o.Connection != randr.ConnectionConnected || len(o.Modes) == 0 {
			stale = stale || o.Crtc != 0
			continue
		}
		out := &Output{id: id, Name: string(o.Name), crtc: o.Crtc, crtcs: o.Crtcs, Primary: id == primary}
		for _, m := range o.Modes {
			if m, ok := modes[m]; ok {
				out.Modes = append(out.Modes, m)
			}
		}
		if len(out.Modes) == 0 {
			continue
		}
		best := out.Modes[0]
		slices.SortStableFunc(out.Modes, func(a, b Mode) int {
			return cmp.Or(cmp.Compare(b.W*b.H, a.W*a.H), cmp.Compare(b.Hz, a.Hz))
		})
		out.Modes = slices.CompactFunc(out.Modes, func(a, b Mode) bool { return a.String() == b.String() })
		if o.NumPreferred > 0 { // what the monitor itself likes comes first
			out.Modes = slices.Insert(slices.DeleteFunc(out.Modes, func(m Mode) bool { return m.String() == best.String() }), 0, best)
		}
		out.Mode = out.Modes[0]
		if o.Crtc != 0 {
			if c, err := randr.GetCrtcInfo(x.Conn, o.Crtc, res.ConfigTimestamp).Reply(); err == nil && c.Mode != 0 {
				out.On, out.Mode, out.At = true, modes[c.Mode], image.Pt(int(c.X), int(c.Y))
				out.Turn = max(0, slices.Index(turns, c.Rotation&0xf))
			}
		}
		for i, t := range turns {
			out.CanTurn[i] = i == 0
			for _, c := range o.Crtcs {
				if r, err := randr.GetCrtcInfo(x.Conn, c, res.ConfigTimestamp).Reply(); err == nil && r.Rotations&t != 0 {
					out.CanTurn[i] = true
				}
			}
		}
		out.key = out.Name + ":" + monitorID(x, id)
		list = append(list, out)
	}
	if len(list) == 0 {
		return nil, stale, errors.New("no monitor is connected")
	}
	return list, stale, nil
}

func monitorID(x *ui.X, o randr.Output) string {
	p, err := randr.GetOutputProperty(x.Conn, o, x.Atom("EDID"), 0, 0, 256, false, false).Reply()
	if err != nil || len(p.Data) == 0 {
		return ""
	}
	h := sha256.Sum256(p.Data)
	return fmt.Sprintf("%x", h[:6])
}

// Normal moves the arrangement to the corner and makes sure that one monitor is the main one.
func Normal(list []*Output) error {
	var all image.Rectangle
	for _, o := range list {
		if o.On {
			all = all.Union(o.Area())
		}
	}
	if all.Empty() {
		return errors.New("at least one monitor has to be on")
	}
	var first *Output
	for _, o := range list {
		if !o.On {
			o.Primary = false
			continue
		}
		o.At = o.At.Sub(all.Min)
		if first == nil || o.Primary {
			if first != nil {
				first.Primary = false
			}
			first = o
		}
	}
	first.Primary = true
	return nil
}

// Apply arranges the monitors like in the list, which comes from Read. If that
// fails, they go back to what they were.
func Apply(x *ui.X, list []*Output) error {
	before := ""
	if old, _, err := Read(x); err == nil {
		before = Encode(old)
	}
	err := apply(x, list)
	if err != nil && before != "" {
		if old, _, e := Read(x); e == nil && Encode(old) != before && Decode(before, old) == nil {
			apply(x, old)
		}
	}
	return err
}

func apply(x *ui.X, list []*Output) error {
	if err := Normal(list); err != nil {
		return err
	}
	size := image.Point{}
	for _, o := range list {
		if o.On {
			size.X, size.Y = max(size.X, o.Area().Max.X), max(size.Y, o.Area().Max.Y)
		}
	}
	limit, err := randr.GetScreenSizeRange(x.Conn, x.Root).Reply()
	if err != nil {
		return err
	}
	if size.X > int(limit.MaxWidth) || size.Y > int(limit.MaxHeight) {
		return fmt.Errorf("together the monitors need %d × %d, and only %d × %d is possible", size.X, size.Y, limit.MaxWidth, limit.MaxHeight)
	}
	size.X, size.Y = max(size.X, int(limit.MinWidth)), max(size.Y, int(limit.MinHeight))
	res, err := randr.GetScreenResourcesCurrent(x.Conn, x.Root).Reply()
	if err != nil {
		return err
	}
	use, err := share(list)
	if err != nil {
		return err
	}
	// Nobody else may draw between the steps.
	xproto.GrabServer(x.Conn)
	defer func() { xproto.UngrabServer(x.Conn); x.Sync() }()
	old := x.Whole().Max
	set := func(c randr.Crtc, at image.Point, m randr.Mode, turn uint16, outs []randr.Output) error {
		r, err := randr.SetCrtcConfig(x.Conn, c, 0, res.ConfigTimestamp, int16(at.X), int16(at.Y), m, turn, outs).Reply()
		if err == nil && r.Status != randr.SetConfigSuccess {
			err = errors.New("the graphics card refuses this arrangement")
		}
		return err
	}
	// First turn off what is in the way.
	for _, c := range res.Crtcs {
		i, err := randr.GetCrtcInfo(x.Conn, c, res.ConfigTimestamp).Reply()
		if err != nil || i.Mode == 0 {
			continue
		}
		o := use[c]
		same := o != nil && o.Mode.id == i.Mode && o.At == image.Pt(int(i.X), int(i.Y)) && turns[o.Turn] == i.Rotation && slices.Equal(i.Outputs, []randr.Output{o.id})
		if !same || int(i.X)+int(i.Width) > size.X || int(i.Y)+int(i.Height) > size.Y {
			if err := set(c, image.Point{}, 0, randr.RotationRotate0, nil); err != nil {
				return err
			}
		}
	}
	if size != old {
		mm := func(px int) uint32 { return uint32(math.Round(float64(px) * 25.4 / 96)) }
		if err := randr.SetScreenSizeChecked(x.Conn, x.Root, uint16(size.X), uint16(size.Y), mm(size.X), mm(size.Y)).Check(); err != nil {
			return err
		}
	}
	for c, o := range use {
		if err := set(c, o.At, o.Mode.id, turns[o.Turn], []randr.Output{o.id}); err != nil {
			return fmt.Errorf("%s: %w", o.Name, err)
		}
		if o.Primary {
			randr.SetOutputPrimary(x.Conn, x.Root, o.id)
		}
	}
	return nil
}

// share gives every monitor that is on a part of the graphics card that can drive it.
func share(list []*Output) (map[randr.Crtc]*Output, error) {
	use := map[randr.Crtc]*Output{}
	var on []*Output
	for _, o := range list {
		if o.On {
			on = append(on, o)
		}
	}
	var place func(i int) bool
	place = func(i int) bool {
		if i == len(on) {
			return true
		}
		o := on[i]
		try := o.crtcs
		if o.crtc != 0 { // the one it has now needs no change
			try = append([]randr.Crtc{o.crtc}, try...)
		}
		for _, c := range try {
			if use[c] == nil {
				use[c] = o
				if place(i + 1) {
					return true
				}
				delete(use, c)
			}
		}
		return false
	}
	if !place(0) {
		return nil, errors.New("the graphics card cannot drive so many monitors at once")
	}
	return use, nil
}

// Extend puts the monitors into a row, each with its best mode.
func Extend(list []*Output) {
	at := 0
	for _, o := range list {
		o.On, o.Mode, o.Turn, o.At = true, o.Modes[0], 0, image.Pt(at, 0)
		at += o.Mode.W
	}
}

// --- saved arrangements, one for every set of monitors ---

// SetName names a set of monitors, whatever their order and arrangement.
func SetName(list []*Output) string {
	var keys []string
	for _, o := range list {
		keys = append(keys, o.key)
	}
	slices.Sort(keys)
	return fmt.Sprintf("set.%x", sha256.Sum256([]byte(strings.Join(keys, "\n"))))[:16]
}

// Encode writes an arrangement as text.
func Encode(list []*Output) string {
	var parts []string
	for _, o := range list {
		s := o.Name + " off"
		if o.On {
			s = fmt.Sprintf("%s %s %d,%d turn%d", o.Name, o.Mode, o.At.X, o.At.Y, o.Turn)
			if o.Primary {
				s += " primary"
			}
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, "; ")
}

// Decode changes the list to what was saved. It fails without a change if they do not fit.
func Decode(s string, list []*Output) error {
	done := map[*Output]Output{}
	for _, part := range strings.Split(s, ";") {
		f := strings.Fields(part)
		if len(f) < 2 {
			return fmt.Errorf("bad entry %q", part)
		}
		i := slices.IndexFunc(list, func(o *Output) bool { return o.Name == f[0] })
		if i < 0 {
			return fmt.Errorf("there is no %s", f[0])
		}
		o := *list[i]
		o.On, o.Primary = f[1] != "off", slices.Contains(f, "primary")
		if o.On {
			m := slices.IndexFunc(o.Modes, func(m Mode) bool { return m.String() == f[1] })
			if m < 0 || len(f) < 4 {
				return fmt.Errorf("%s has no mode %s", f[0], f[1])
			}
			o.Mode = o.Modes[m]
			if _, err := fmt.Sscanf(f[2]+" "+f[3], "%d,%d turn%d", &o.At.X, &o.At.Y, &o.Turn); err != nil || o.Turn < 0 || o.Turn > 3 ||
				o.At.X < 0 || o.At.Y < 0 || o.At.X > 30000 || o.At.Y > 30000 {
				return fmt.Errorf("bad entry %q", part)
			}
		}
		done[list[i]] = o
	}
	if len(done) != len(list) {
		return errors.New("a monitor is missing")
	}
	for p, o := range done {
		*p = o
	}
	return nil
}

func Save(list []*Output) error {
	f, err := conf.Open(conf.Path("monitors"))
	if err != nil {
		return err
	}
	f.Set(SetName(list), Encode(list))
	return f.Save()
}

// Restore arranges the monitors as they were saved. Without that, new monitors go
// to the right, and nothing else changes. It reports whether it has changed something.
func Restore(x *ui.X) (bool, error) {
	list, stale, err := Read(x)
	if err != nil {
		return false, err
	}
	before := Encode(list)
	f, err := conf.Open(conf.Path("monitors"))
	if err != nil {
		return false, err
	}
	saved := f.Get(SetName(list), "")
	if saved == "" || Decode(saved, list) != nil {
		right := 0
		for _, o := range list {
			if o.On {
				right = max(right, o.Area().Max.X)
			}
		}
		for _, o := range list {
			if !o.On {
				o.On, o.Mode, o.Turn, o.At = true, o.Modes[0], 0, image.Pt(right, 0)
				right += o.Mode.W
			}
		}
	}
	if Encode(list) == before && !stale {
		return false, nil
	}
	return true, Apply(x, list)
}
