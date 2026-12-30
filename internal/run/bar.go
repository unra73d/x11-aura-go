package run

import (
	"cmp"
	"fmt"
	"image"
	"log"
	"runtime/debug"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/picker"
	"github.com/unra73d/x11-aura-go/internal/pix"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

const (
	barW      = 580
	barFieldH = 56
	barHeadH  = 26
	barRowH   = 34
	barPad    = 8
	barIcon   = 22
	barHeadPx = 11
	barNamePx = 15
	barHintPx = 12
	barQuery  = 19
)

// Row is one line that can be chosen.
type Row struct {
	*picker.Choice
	Key   string
	Group group
	Score int
}

// Found is what the search gave, sorted into groups.
type Found struct {
	Groups [4][]*Row
	Sum    *Row
}

type lineKind int

const (
	lineHeading lineKind = iota
	lineRow
)

type line struct {
	kind     lineKind
	title    string
	group    group
	more     int // how many are below the fold
	moreRow  int // the first of them
	row      *Row
	rowIdx   int
	fly      bool
	contentY int
}

type answer struct {
	asked int
	found Found
}

type assetKey struct {
	key  string
	size int
}

// assets are the icons and pictures that are read beside the main loop.
type assets struct {
	mu       sync.Mutex
	icons    map[assetKey]*image.RGBA
	iconDone map[assetKey]bool
	iconBusy map[assetKey]bool
	pics     map[string]*image.RGBA
	picDone  map[string]bool
	picBusy  map[string]bool
	sem      chan struct{}
	dirty    atomic.Bool
}

func newAssets() *assets {
	return &assets{
		icons:    map[assetKey]*image.RGBA{},
		iconDone: map[assetKey]bool{},
		iconBusy: map[assetKey]bool{},
		pics:     map[string]*image.RGBA{},
		picDone:  map[string]bool{},
		picBusy:  map[string]bool{},
		sem:      make(chan struct{}, 2),
	}
}

// Bar is the window with the field and the list of the search.
type Bar struct {
	Theme  conf.Theme
	Key    string                         // the hotkey, or none
	Search func(text, other string) Found // may run in the background
	Opened func()
	Closed func()
	// SwarmWords gives the names that drift below before anything is typed.
	SwarmWords func() []swarmName

	x          *ui.X
	win        xproto.Window
	gc         xproto.Gcontext
	bold, thin *ui.Fonts

	held     ui.Hotkey
	open     bool
	screen   image.Rectangle
	rect     image.Rectangle
	P        int // rows of a group that are seen at once
	field    ui.Field
	other    ui.Field // the same keys in the other layout
	found    Found
	lines    []line
	rows     []*Row
	rowY     []int
	at       int // the chosen row of all of them
	scroll   int // pixels below the field
	question *Row
	failure  string

	tick    *time.Ticker
	answers chan answer
	asked   int
	sent    int
	late    bool
	typed   time.Time

	assets       *assets
	fileCh       chan []*choice
	pointer      image.Point
	pointerMoved bool

	swarm  *swarm
	compAt time.Time
	base   *image.RGBA // empty bar with its border
	img    *image.RGBA // drawn into, reused
	putBuf []byte      // reused for PutImage requests
	dirty  bool        // the bar has something new to draw
}

func NewBar(x *ui.X) *Bar {
	b := &Bar{x: x, Key: "none"}
	b.win, b.gc = x.Window("aura-run", true, xproto.EventMaskExposure|xproto.EventMaskPropertyChange)
	x.SetType(b.win, "DIALOG")
	return b
}

func (b *Bar) Window() xproto.Window { return b.win }

// Apply uses the changed settings.
func (b *Bar) Apply() {
	b.Close()
	b.bold, b.thin = ui.OpenFonts(b.Theme.Font, true), ui.OpenFonts(b.Theme.Font, false)
	b.grab()
}

func (b *Bar) grab() { b.held.Hold(b.x, b.Key, false) }

const pause = 120 * time.Millisecond

// Show opens the bar. t is the time of the key press, or 0.
func (b *Bar) Show(t xproto.Timestamp) {
	if b.open {
		return
	}
	k, err := xproto.GrabKeyboard(b.x.Conn, true, b.x.Root, t, xproto.GrabModeAsync, xproto.GrabModeAsync).Reply()
	if err != nil || k.Status != xproto.GrabStatusSuccess {
		return
	}
	if b.swarm != nil {
		b.swarm.close()
		b.swarm = nil
	}
	s := b.x.PointerScreen()
	b.P = 2
	if s.Dy() >= 800 {
		b.P = 3
	}
	h := barFieldH + 4*(barHeadH+barRowH*b.P) + barPad
	at := image.Pt(s.Min.X+(s.Dx()-barW)/2, s.Min.Y+40)
	b.screen, b.rect = s, image.Rectangle{Min: at, Max: at.Add(image.Pt(barW, h))}
	b.x.Move(b.win, b.rect)
	b.base = image.NewRGBA(image.Rect(0, 0, barW, h))
	bg := b.Theme.Background
	bg.A = max(bg.A, 0xec)
	ui.Bordered(b.base, b.base.Rect, 14, bg, b.Theme.Text)
	b.img = image.NewRGBA(b.base.Rect)
	b.putBuf = make([]byte, 24+max(1, 200000/(barW*4))*barW*4)
	b.field, b.other = ui.Field{}, ui.Field{}
	b.question, b.failure = nil, ""
	b.found, b.lines, b.rows, b.rowY = Found{}, nil, nil, nil
	b.at, b.scroll = 0, 0
	b.late, b.asked, b.sent = false, 0, 0
	b.answers = make(chan answer, 16)
	b.assets = newAssets()
	b.fileCh = nil
	b.dirty = false
	b.compAt = time.Now()
	if b.Opened != nil {
		b.Opened()
	}
	b.open = true
	b.x.Raise(b.win)
	b.drawBar()
	// The window exists now, so clicks can go to it.
	xproto.GrabPointer(b.x.Conn, false, b.win, xproto.EventMaskButtonPress|xproto.EventMaskPointerMotion,
		xproto.GrabModeAsync, xproto.GrabModeAsync, 0, 0, t).Reply()
	if b.tick != nil {
		b.tick.Stop()
	}
	b.tick = time.NewTicker(time.Second / 60)
	if b.x.Composited() && s.Max.Y-(b.rect.Max.Y+24) >= 110 && b.SwarmWords != nil {
		sw := newSwarm(b.x, b, s, b.Theme, b.SwarmWords())
		if sw != nil {
			b.swarm = sw
			b.swarm.setWinners(b.targets())
		}
	}
}

func (b *Bar) Close() {
	if !b.open {
		return
	}
	b.open = false
	if b.tick != nil {
		b.tick.Stop()
		b.tick = nil
	}
	if b.swarm != nil {
		b.swarm.close()
		b.swarm = nil
	}
	b.question, b.failure = nil, ""
	b.found, b.lines, b.rows, b.rowY = Found{}, nil, nil, nil
	b.assets, b.answers = nil, nil
	b.base, b.img, b.putBuf = nil, nil, nil
	xproto.UngrabKeyboard(b.x.Conn, 0)
	xproto.UngrabPointer(b.x.Conn, 0)
	xproto.UnmapWindow(b.x.Conn, b.win)
	b.x.Sync()
	if b.Closed != nil {
		b.Closed()
	}
	debug.FreeOSMemory()
}

// Ticks says when the next moment is.
func (b *Bar) Ticks() <-chan time.Time {
	if b.tick == nil {
		return nil
	}
	return b.tick.C
}

// Frame moves the swarm, looks for answers and reads what arrived.
func (b *Bar) Frame() {
	if !b.open {
		return
	}
	redraw := false
	if b.fileCh != nil {
		select {
		case list := <-b.fileCh:
			b.fileCh = nil
			if b.swarm != nil {
				var names []swarmName
				for _, c := range list {
					names = append(names, swarmName{key: c.ident(), name: c.name, group: c.group})
				}
				b.swarm.addNames(names)
			}
		default:
		}
	}
	for {
		select {
		case a := <-b.answers:
			if a.asked == b.asked && b.late {
				b.late = false
				b.applyFound(a.found)
				redraw = true
			}
		default:
			goto drained
		}
	}
drained:
	if b.late && b.sent != b.asked && time.Since(b.typed) >= pause && b.Search != nil {
		asked, answers := b.asked, b.answers
		text, other, search := b.field.String(), b.other.String(), b.Search
		b.sent = asked
		go func() {
			a := answer{asked: asked}
			guard("search", func() { a.found = search(text, other) })
			select {
			case answers <- a:
			default:
			}
		}()
	}
	if a := b.assets; a != nil && a.dirty.Swap(false) {
		redraw = true
	}
	now := time.Now()
	if now.Sub(b.compAt) >= time.Second {
		b.compAt = now
		if b.swarm != nil && !b.x.Composited() {
			b.swarm.close()
			b.swarm = nil
			redraw = true
		}
	}
	if b.swarm != nil {
		b.swarm.frame(now)
	}
	if b.dirty {
		b.dirty = false
		redraw = true
	}
	if redraw {
		b.drawBar()
	}
}

func (b *Bar) rowLanded() {
	if b.open {
		b.dirty = true
	}
}

func (b *Bar) typedNow() {
	b.pointerMoved = false
	b.late = true
	b.asked++
	b.typed = time.Now()
	b.at, b.scroll = 0, 0
	b.question, b.failure = nil, ""
}

func (b *Bar) doSearch() {
	b.sent = b.asked
	var found Found
	if b.Search != nil {
		text, other := b.field.String(), b.other.String()
		guard("search", func() { found = b.Search(text, other) })
	}
	b.late = false
	b.applyFound(found)
}

// catchUp searches before a key acts, when the text is newer than the list.
func (b *Bar) catchUp() {
	if b.late {
		b.doSearch()
	}
}

func (b *Bar) applyFound(f Found) {
	b.found = f
	b.at, b.scroll = 0, 0
	b.build()
	if b.pointerMoved {
		if i := b.rowAt(int16(b.pointer.X), int16(b.pointer.Y)); i >= 0 {
			b.at = i
		}
	}
	if b.swarm != nil {
		b.swarm.setWinners(b.targets())
	}
}

func (b *Bar) build() {
	b.lines, b.rows, b.rowY = nil, nil, nil
	index := map[*Row]int{}
	next := 0
	add := func(r *Row, fly bool) {
		b.lines = append(b.lines, line{kind: lineRow, row: r, rowIdx: next, fly: fly})
		b.rows = append(b.rows, r)
		index[r] = next
		next++
	}
	if b.found.Sum != nil {
		add(b.found.Sum, true)
	}
	order := []int{0, 1, 2, 3}
	best := func(g int) int {
		if len(b.found.Groups[g]) > 0 {
			return b.found.Groups[g][0].Score
		}
		return 0
	}
	slices.SortStableFunc(order, func(a, c int) int { return cmp.Compare(best(c), best(a)) })
	for _, g := range order {
		list := b.found.Groups[g]
		if len(list) == 0 {
			continue
		}
		b.lines = append(b.lines, line{kind: lineHeading, title: groupNames[g], group: group(g), more: max(0, len(list)-b.P)})
		for _, r := range list[:min(b.P, len(list))] {
			add(r, true)
		}
	}
	for _, g := range order {
		list := b.found.Groups[g]
		if len(list) <= b.P {
			continue
		}
		b.lines = append(b.lines, line{kind: lineHeading, title: moreNames[g], group: group(g)})
		for _, r := range list[b.P:] {
			add(r, false)
		}
	}
	// Lay the lines out and tell where each row stands.
	y := 0
	b.rowY = make([]int, 0, len(b.rows))
	for i := range b.lines {
		l := &b.lines[i]
		l.contentY = y
		if l.kind == lineHeading {
			if l.more > 0 {
				if list := b.found.Groups[l.group]; len(list) > b.P {
					l.moreRow = index[list[b.P]]
				}
			}
			y += barHeadH
		} else {
			b.rowY = append(b.rowY, y)
			y += barRowH
		}
	}
}

// targets are the rows that names fly into.
func (b *Bar) targets() []flightTarget {
	var out []flightTarget
	offset := b.rect.Min.Sub(b.screen.Min)
	for i := range b.lines {
		l := &b.lines[i]
		if l.kind != lineRow || !l.fly || l.row.Key == "" {
			continue
		}
		r := l.row
		rowRect := image.Rect(barPad, barFieldH+l.contentY-b.scroll, barW-barPad, barFieldH+l.contentY-b.scroll+barRowH)
		mid := (rowRect.Min.Y + rowRect.Max.Y) / 2
		nameX := rowRect.Min.X + 44
		hint := ""
		if r.Hint != "" {
			hint = b.thin.Clip(r.Hint, barHintPx, barW/3)
		}
		hw := 0
		if hint != "" {
			hw = b.thin.Width(hint, barHintPx) + 24
		}
		avail := rowRect.Max.X - nameX - hw - 12
		nw := min(b.thin.Width(r.Name, barNamePx), avail)
		at := image.Pt(nameX+nw/2, mid).Add(offset)
		out = append(out, flightTarget{key: r.Key, group: r.Group, name: r.Name, at: at})
	}
	return out
}

func (b *Bar) ensureVisible() {
	if b.at < 0 || b.at >= len(b.rows) {
		return
	}
	before := b.scroll
	viewH := 4 * (barHeadH + barRowH*b.P)
	y := b.rowY[b.at]
	if y < b.scroll {
		b.scroll = y
	}
	if y+barRowH > b.scroll+viewH {
		b.scroll = y + barRowH - viewH
	}
	if b.scroll < 0 {
		b.scroll = 0
	}
	if b.scroll != before && b.swarm != nil {
		b.swarm.landAll()
	}
}

func (b *Bar) moveSelection(by int, wrap bool) {
	b.catchUp()
	n := len(b.rows)
	if n == 0 {
		return
	}
	b.question = nil
	if wrap {
		b.at = (b.at + by + n) % n
	} else {
		b.at = max(0, min(n-1, b.at+by))
	}
	b.ensureVisible()
	b.drawBar()
}

func (b *Bar) wheelMove(by int) {
	b.catchUp()
	if len(b.rows) == 0 {
		return
	}
	if by < 0 && b.at == 0 || by > 0 && b.at == len(b.rows)-1 {
		return
	}
	b.question = nil
	b.at = max(0, min(len(b.rows)-1, b.at+by))
	b.ensureVisible()
	b.drawBar()
}

func (b *Bar) choose() {
	b.catchUp()
	if b.at < 0 || b.at >= len(b.rows) {
		return
	}
	r := b.rows[b.at]
	if r.Text != "" {
		b.field, b.other = ui.NewField(r.Text), ui.NewField(r.Text)
		b.question, b.failure = nil, ""
		b.doSearch()
		b.drawBar()
		return
	}
	if r.Confirm != "" && b.question != r {
		b.question = r
		b.drawBar()
		return
	}
	if r.Run != nil {
		if err := r.Run(); err != nil {
			b.failure = err.Error()
			b.drawBar()
			return
		}
	}
	b.Close()
}

// shoot takes a screenshot with the bar in it. The bar closes when the picture is taken, so the
// editor can be used.
func (b *Bar) shoot() {
	if err := apps.Start("", "aura-shot", "-screen", "-notify", fmt.Sprint(b.win)); err != nil {
		b.failure = err.Error()
		b.drawBar()
	}
}

func (b *Bar) rowAt(x, y int16) int {
	if int(x) < 0 || int(x) >= barW || int(y) < barFieldH || int(y) >= b.rect.Dy()-barPad {
		return -1
	}
	for i := range b.lines {
		l := &b.lines[i]
		if l.kind != lineRow {
			continue
		}
		top := barFieldH + l.contentY - b.scroll
		if int(y) >= top && int(y) < top+barRowH {
			return l.rowIdx
		}
	}
	return -1
}

func (b *Bar) moreAt(x, y int16) int {
	if int(x) < 0 || int(x) >= barW || int(y) < barFieldH || int(y) >= b.rect.Dy()-barPad {
		return -1
	}
	for i := range b.lines {
		l := &b.lines[i]
		if l.kind != lineHeading || l.more == 0 {
			continue
		}
		top := barFieldH + l.contentY - b.scroll
		if int(y) < top || int(y) >= top+barHeadH {
			continue
		}
		txt := fmt.Sprintf("%d more", l.more)
		tw := b.thin.Width(txt, barHeadPx)
		if int(x) >= barW-18-tw-12 {
			return l.moreRow
		}
	}
	return -1
}

func (b *Bar) key(e xproto.KeyPressEvent) {
	k := b.x.Key(e)
	switch {
	case k.Sym == ui.KeyEscape && (b.question != nil || b.failure != ""):
		b.question, b.failure = nil, ""
		b.drawBar()
	case k.Sym == ui.KeyEscape:
		b.Close()
	case k.Sym == ui.KeyPrint:
		b.shoot()
	case k.Sym == ui.KeyReturn:
		b.choose()
	case k.Sym == ui.KeyDown, k.Sym == ui.KeyTab && !k.Shift:
		b.moveSelection(1, true)
	case k.Sym == ui.KeyUp, k.Sym == ui.KeyTab:
		b.moveSelection(-1, true)
	case k.Sym == ui.KeyPageDown, k.Sym == ui.KeyPageUp:
		// nothing
	default:
		before := b.field.String()
		if !b.field.Press(b.x, b.win, k, e.Time) {
			return
		}
		if k.Code != 55 || !k.Ctrl {
			k.Text = k.Other
			b.other.Press(b.x, b.win, k, e.Time)
		}
		if b.field.String() != before {
			b.typedNow()
			b.drawBar()
		} else {
			b.drawBar()
		}
	}
}

// Handle takes the events of the X server.
func (b *Bar) Handle(ev xgb.Event) {
	switch e := ev.(type) {
	case xproto.KeyPressEvent:
		if b.open {
			if e.Detail == b.held.Code && e.State&(xproto.ModMaskShift|xproto.ModMaskControl|xproto.ModMask1|xproto.ModMask4) == b.held.Mods {
				b.Close()
				return
			}
			b.key(e)
		} else if e.Event == b.x.Root {
			b.Show(e.Time)
		}
	case xproto.SelectionNotifyEvent:
		if b.open && e.Property != 0 {
			at := len(b.field.Text)
			b.field.Paste(b.x, b.win)
			if n := len(b.field.Text) - at; n > 0 {
				b.other.Insert(string(b.field.Text[b.field.At-n : b.field.At]))
				b.typedNow()
			}
			b.drawBar()
		}
	case xproto.MotionNotifyEvent:
		if b.open {
			b.pointer, b.pointerMoved = image.Pt(int(e.EventX), int(e.EventY)), true
			if i := b.rowAt(e.EventX, e.EventY); i >= 0 && i != b.at {
				b.at, b.question = i, nil
				b.drawBar()
			}
		}
	case xproto.ButtonPressEvent:
		if !b.open {
			return
		}
		inside := (image.Point{X: int(e.EventX), Y: int(e.EventY)}).In(image.Rect(0, 0, barW, b.rect.Dy()))
		switch {
		case !inside:
			b.Close()
		case e.Detail == 4:
			b.wheelMove(-1)
		case e.Detail == 5:
			b.wheelMove(1)
		case e.Detail == 1:
			if b.late {
				b.catchUp()
				b.drawBar()
			}
			if i := b.rowAt(e.EventX, e.EventY); i >= 0 {
				b.at = i
				b.choose()
			} else if i := b.moreAt(e.EventX, e.EventY); i >= 0 {
				b.at = i
				b.ensureVisible()
				b.drawBar()
			}
		}
	case xproto.ExposeEvent:
		if b.open && e.Count == 0 {
			b.drawBar()
		}
	case xproto.PropertyNotifyEvent:
		if e.Window == b.win && e.Atom == b.x.Atom("_AURA_SHOT") && e.State == xproto.PropertyNewValue {
			xproto.DeleteProperty(b.x.Conn, b.win, e.Atom)
			if b.open {
				b.Close()
			}
		}
	case xproto.MappingNotifyEvent:
		if e.Request != xproto.MappingPointer {
			b.grab()
		}
	}
}

func (b *Bar) drawBar() {
	if !b.open {
		return
	}
	h := b.rect.Dy()
	img := b.img
	copy(img.Pix, b.base.Pix)
	dim := b.Theme.Text
	dim.A = 0x90
	faint := dim
	faint.A = 0x60
	lineRect := image.Rect(20, 0, barW-20, barFieldH)
	switch {
	case b.failure != "":
		b.thin.Left(img, b.thin.Clip(b.failure, barNamePx, lineRect.Dx()), lineRect.Min.X, barFieldH/2, barNamePx, b.Theme.Accent)
	case b.question != nil:
		b.thin.Left(img, b.question.Confirm+". Enter: yes, Esc: no", lineRect.Min.X, barFieldH/2, barNamePx, b.Theme.Accent)
	default:
		if len(b.field.Text) == 0 {
			b.thin.Left(img, "Type, and they come flying", lineRect.Min.X+6, barFieldH/2, barQuery-2, dim)
		}
		b.field.Draw(img, b.thin, lineRect, barQuery, b.Theme.Text, b.Theme.Accent)
	}
	view := image.Rect(0, barFieldH, barW, h-barPad)
	dst := img.SubImage(view).(*image.RGBA)
	switch {
	case len(b.field.Text) == 0:
	case len(b.rows) == 0:
		if !b.late {
			b.thin.Left(dst, "Nothing found", 18, barFieldH+barHeadH/2, barNamePx, dim)
		}
	default:
		for i := range b.lines {
			l := &b.lines[i]
			top := barFieldH + l.contentY - b.scroll
			if l.kind == lineHeading {
				if top+barHeadH <= view.Min.Y || top >= view.Max.Y {
					continue
				}
				mid := top + barHeadH/2
				b.thin.Left(dst, l.title, 18, mid, barHeadPx, faint)
				if l.more > 0 {
					txt := fmt.Sprintf("%d more", l.more)
					tw := b.thin.Width(txt, barHeadPx)
					b.thin.Left(dst, txt, barW-18-tw, mid, barHeadPx, dim)
				}
				continue
			}
			if top+barRowH <= view.Min.Y || top >= view.Max.Y {
				continue
			}
			r := l.row
			rect := image.Rect(barPad, top, barW-barPad, top+barRowH)
			if l.rowIdx == b.at {
				ui.RoundRect(dst, rect, 8, b.Theme.Highlight)
			}
			if b.swarm != nil && b.swarm.coming(r.Key) {
				b.needAssets(r)
				continue
			}
			mid := (rect.Min.Y + rect.Max.Y) / 2
			iconAt := image.Rect(rect.Min.X+10, mid-barIcon/2, rect.Min.X+10+barIcon, mid+barIcon/2)
			b.needAssets(r)
			ui.DrawIcon(dst, b.rowIcon(r), b.fitIcon(b.rowIcon(r), iconAt))
			nameX := rect.Min.X + 44
			hint := ""
			if r.Hint != "" {
				hint = b.thin.Clip(r.Hint, barHintPx, barW/3)
			}
			hw := 0
			if hint != "" {
				hw = b.thin.Width(hint, barHintPx) + 24
			}
			avail := rect.Max.X - nameX - hw - 12
			b.thin.Left(dst, b.thin.Clip(r.Name, barNamePx, avail), nameX, mid, barNamePx, b.Theme.Text)
			if hint != "" {
				b.thin.Left(dst, hint, rect.Max.X-hw+12, mid, barHintPx, dim)
			}
		}
	}
	b.put(img)
}

func (b *Bar) put(img *image.RGBA) {
	rows := max(1, 200000/(barW*4))
	for y := 0; y < img.Rect.Dy(); y += rows {
		n := min(rows, img.Rect.Dy()-y)
		size := 24 + n*barW*4
		buf := b.putBuf[:size]
		buf[0] = 72 // PutImage
		buf[1] = xproto.ImageFormatZPixmap
		xgb.Put16(buf[2:], uint16(size/4))
		xgb.Put32(buf[4:], uint32(b.win))
		xgb.Put32(buf[8:], uint32(b.gc))
		xgb.Put16(buf[12:], uint16(barW))
		xgb.Put16(buf[14:], uint16(n))
		xgb.Put16(buf[16:], 0)
		xgb.Put16(buf[18:], uint16(y))
		buf[20] = 0
		buf[21] = 32
		buf[22], buf[23] = 0, 0
		src := img.Pix[y*img.Stride : y*img.Stride+n*barW*4]
		pix.Swap(buf[24:size], src)
		b.x.Conn.NewRequest(buf, b.x.Conn.NewCookie(false, false))
	}
}

func (b *Bar) fitIcon(p *image.RGBA, at image.Rectangle) image.Rectangle {
	if p == nil {
		return at
	}
	long := max(p.Rect.Dx(), p.Rect.Dy())
	if long <= 0 {
		return at
	}
	w := max(1, p.Rect.Dx()*at.Dx()/long)
	h := max(1, p.Rect.Dy()*at.Dy()/long)
	x := at.Min.X + (at.Dx()-w)/2
	y := at.Min.Y + (at.Dy()-h)/2
	return image.Rect(x, y, x+w, y+h)
}

func (b *Bar) rowIcon(r *Row) *image.RGBA {
	a := b.assets
	if a != nil {
		a.mu.Lock()
		if r.Picture != nil {
			if p := a.pics[r.Key]; p != nil {
				a.mu.Unlock()
				return p
			}
		}
		if img := a.icons[assetKey{r.Key, barIcon}]; img != nil {
			a.mu.Unlock()
			return img
		}
		a.mu.Unlock()
	}
	return ui.LetterIcon(b.bold, r.Name, barIcon)
}

func (b *Bar) needAssets(r *Row) {
	a := b.assets
	if a == nil || r.Choice == nil {
		return
	}
	key := assetKey{r.Key, barIcon}
	a.mu.Lock()
	needIcon := r.Icon != nil && !a.iconDone[key] && !a.iconBusy[key]
	if needIcon {
		a.iconBusy[key] = true
	}
	needPic := r.Picture != nil && !a.picDone[r.Key] && !a.picBusy[r.Key]
	if needPic {
		a.picBusy[r.Key] = true
	}
	a.mu.Unlock()
	if needIcon {
		go func() {
			var img *image.RGBA
			guard(r.Name, func() { img = r.Icon(barIcon) })
			a.mu.Lock()
			delete(a.iconBusy, key)
			a.iconDone[key] = true
			if img != nil {
				a.icons[key] = img
			}
			a.mu.Unlock()
			a.dirty.Store(true)
		}()
	}
	if needPic {
		picture := r.Picture
		name, rk := r.Name, r.Key
		go func() {
			a.sem <- struct{}{}
			defer func() { <-a.sem }()
			var img *image.RGBA
			guard(name, func() { img = picture(2 * barIcon) })
			a.mu.Lock()
			delete(a.picBusy, rk)
			a.picDone[rk] = true
			if img != nil {
				a.pics[rk] = img
			}
			a.mu.Unlock()
			a.dirty.Store(true)
		}()
	}
}

// guard logs a panic in f: these run beside the main loop, where it would end the whole desktop.
func guard(what string, f func()) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("%s: %v\n%s", what, r, debug.Stack())
		}
	}()
	f()
}
