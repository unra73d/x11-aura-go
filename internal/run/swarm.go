package run

import (
	"image"
	"image/color"
	"math"
	rand "math/rand/v2"
	"time"

	"github.com/jezek/xgb/render"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/light"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

type swarmName struct {
	key   string
	name  string
	group group
}

type flightTarget struct {
	key   string
	name  string
	group group
	at    image.Point // local to the screen of the swarm
}

type wordState int

const (
	wordSwim wordState = iota
	wordWait
	wordFly
	wordRow
	wordBack
)

type word struct {
	key   string
	name  string
	group group
	extra bool
	state wordState

	// in the band
	x, y, vx, vy float64
	px, py       float64 // before the last step, for drawing between steps
	home, lane   float64
	phase        float64
	size         int
	alpha        float64
	label        sprite
	n            int

	// flying to a row, or in it
	to    flightTarget
	start int
	until int
	big   sprite

	dirX, dirY float64
	speed      float64
	flame      float64
	dropped    bool
}

type slot struct {
	home, lane float64
}

type puff struct {
	x, y, vx, vy float64
	px, py       float64 // before the last step, for drawing between steps
	life, r      float64
	kind         int
}

type swarm struct {
	x       *ui.X
	bar     *Bar
	s       image.Rectangle // the screen in root coordinates
	w, h    int
	srv     *server
	band    *layer
	stage   *layer
	ray     bool
	colors  [4]color.NRGBA
	bold    *ui.Fonts
	thin    *ui.Fonts
	slots   []slot
	next    int
	wordN   int
	kept    []swarmName
	words   []*word
	byKey   map[string]*word
	flames  [4][16]sprite
	flameCh chan flameImg
	flameN  int
	clouds  [5]sprite
	puffs   []puff
	t       float64
	stepN   int
	last    time.Time
	acc     time.Duration
	closed  bool
}

var paletteAt = [4]int{1, 0, 2, 4} // one colour of the palette for each group

func newSwarm(x *ui.X, bar *Bar, screen image.Rectangle, theme conf.Theme, names []swarmName) *swarm {
	srv := newServer(x)
	if srv == nil {
		return nil
	}
	s := &swarm{
		x: x, bar: bar, s: screen, w: screen.Dx(), h: screen.Dy(),
		srv: srv, byKey: map[string]*word{},
		ray: light.Rays(theme), bold: bar.paint.Bold, thin: bar.paint.Thin,
	}
	s.last = time.Now()
	pal := light.Of(theme)
	for g := range s.colors {
		c := pal[paletteAt[g]]
		s.colors[g] = color.NRGBA{
			R: uint8(math.Round(max(0, min(1, c[0])) * 255)),
			G: uint8(math.Round(max(0, min(1, c[1])) * 255)),
			B: uint8(math.Round(max(0, min(1, c[2])) * 255)),
			A: 255,
		}
	}
	ok := false
	defer func() {
		if !ok {
			s.close()
		}
	}()
	barBottom := bar.rect.Max.Y - screen.Min.Y
	bandTop := max(screen.Dy()-150, barBottom+24)
	bandBottom := screen.Dy()
	if s.ray {
		ch := make(chan flameImg, 64)
		s.flameCh = ch
		colors := s.colors
		go paintFlames(colors, ch)
	} else {
		for g := range 4 {
			s.clouds[g] = s.srv.sprite(paintPuff(s.colors[g]))
		}
		s.clouds[4] = s.srv.sprite(paintPuff(color.NRGBA{R: 0x88, G: 0x92, B: 0xa8, A: 255}))
	}
	s.band = srv.layer(screen, image.Rect(0, bandTop, screen.Dx(), bandBottom), true)
	stageTop := bar.rect.Min.Y - screen.Min.Y
	s.stage = srv.layer(screen, image.Rect(0, stageTop, screen.Dx(), screen.Dy()), false)
	s.makeSlots()
	s.addInitial(names)
	ok = true
	s.frame(time.Now())
	return s
}

func (s *swarm) makeSlots() {
	const n, lanes = 60, 6
	per := n / lanes
	s.slots = make([]slot, n)
	for k := range n {
		lane := k / per
		lf := float64(lane) / float64(lanes-1)
		home := .04 + .92*((float64(k%per)+float64(lane%2)*.5)/float64(per))
		home = max(.04, min(.96, home))
		s.slots[k] = slot{home: home, lane: lf}
	}
	rand.Shuffle(len(s.slots), func(i, j int) {
		s.slots[i], s.slots[j] = s.slots[j], s.slots[i]
	})
}

func (s *swarm) close() {
	if s == nil || s.closed {
		return
	}
	s.closed = true
	s.flameCh = nil
	s.band.close()
	s.stage.close()
	s.srv.close()
	s.words, s.byKey, s.kept, s.puffs = nil, nil, nil, nil
}

func (s *swarm) addInitial(names []swarmName) {
	for _, n := range names {
		if n.key == "" || n.name == "" || s.byKey[n.key] != nil {
			continue
		}
		if len(s.words) < 45 {
			s.addWord(n, wordSwim, false)
		} else {
			s.kept = append(s.kept, n)
		}
	}
}

func (s *swarm) addNames(names []swarmName) {
	if s.closed {
		return
	}
	picks := append([]swarmName(nil), names...)
	rand.Shuffle(len(picks), func(i, j int) { picks[i], picks[j] = picks[j], picks[i] })
	added := 0
	for _, n := range picks {
		if added >= 15 || len(s.words) >= 60 {
			break
		}
		if s.addWord(n, wordSwim, false) != nil {
			added++
		}
	}
	for _, n := range s.kept {
		if len(s.words) >= 60 {
			break
		}
		s.addWord(n, wordSwim, false)
	}
	s.kept = nil
}

func (s *swarm) addWord(n swarmName, state wordState, extra bool) *word {
	if n.key == "" || n.name == "" || s.byKey[n.key] != nil || len(s.words) >= 60 && !extra {
		return nil
	}
	var home, lane float64
	if s.next < len(s.slots) {
		sl := s.slots[s.next]
		home, lane = sl.home, sl.lane
		s.next++
	} else {
		home = .04 + .92*rand.Float64()
		lane = rand.Float64()
	}
	s.wordN++
	w := &word{
		key: n.key, name: n.name, group: n.group, extra: extra, state: state, n: s.wordN,
		home: home, lane: lane, size: 11 + rand.IntN(5), phase: rand.Float64() * 7,
		vx: rand.Float64() - .5, vy: rand.Float64()*.6 - .3,
		alpha: 0, dirX: 0, dirY: -1,
	}
	w.x = w.home * float64(s.w)
	w.y = float64(s.bandTop()) + 12 + w.lane*math.Max(1, float64(s.bandBottom()-s.bandTop()-30))
	w.px, w.py = w.x, w.y
	w.label = s.makeLabel(w.name, w.group, w.size)
	s.words = append(s.words, w)
	s.byKey[w.key] = w
	return w
}

func (s *swarm) bandTop() int    { return s.band.place.Min.Y }
func (s *swarm) bandBottom() int { return s.band.place.Max.Y }

func (s *swarm) makeLabel(name string, g group, px int) sprite {
	name = cutName(name, 32)
	px = max(10, px)
	col := s.colors[g]
	col.A = 255
	tw := s.thin.Width(name, px)
	pad := 4
	iw, ih := max(24, tw+2*pad), max(24, px+2*pad)
	img := image.NewRGBA(image.Rect(0, 0, iw, ih))
	s.thin.Left(img, name, pad, ih/2, px, col)
	return s.srv.sprite(img)
}

func (w *word) snap() { w.px, w.py = w.x, w.y }

func cutName(name string, max int) string {
	r := []rune(name)
	if len(r) <= max {
		return name
	}
	return string(r[:max-1]) + "…"
}

func blurAlpha(src []float32, w, h int, sigma float64) []float32 {
	rad := int(math.Ceil(sigma * 2.5))
	kernel := make([]float32, 2*rad+1)
	var sum float32
	for i := -rad; i <= rad; i++ {
		v := float32(math.Exp(-float64(i*i) / (2 * sigma * sigma)))
		kernel[i+rad] = v
		sum += v
	}
	for i := range kernel {
		kernel[i] /= sum
	}
	tmp := make([]float32, w*h)
	for y := range h {
		for x := range w {
			var v float32
			for k := -rad; k <= rad; k++ {
				xx := min(w-1, max(0, x+k))
				v += src[y*w+xx] * kernel[k+rad]
			}
			tmp[y*w+x] = v
		}
	}
	out := make([]float32, w*h)
	for y := range h {
		for x := range w {
			var v float32
			for k := -rad; k <= rad; k++ {
				yy := min(h-1, max(0, y+k))
				v += tmp[yy*w+x] * kernel[k+rad]
			}
			out[y*w+x] = v
		}
	}
	return out
}

func (s *swarm) ensureBig(w *word) {
	if w.big.pic == 0 {
		w.big = s.srv.sprite(bigName(w.name, s.colors[w.group], s.bold))
	}
}

func (s *swarm) setIdentity(w *word, t flightTarget) {
	if w.name == t.name && w.group == t.group {
		return
	}
	w.name, w.group = t.name, t.group
	if w.big.pic != 0 {
		s.srv.drop(w.big)
		w.big = sprite{}
	}
	if w.label.pic != 0 {
		s.srv.drop(w.label)
		w.label = s.makeLabel(w.name, w.group, w.size)
	}
}

func (s *swarm) addExtra(t flightTarget) *word {
	w := s.addWord(swarmName{key: t.key, name: t.name, group: t.group}, wordSwim, true)
	if w == nil {
		return nil
	}
	top, bottom := float64(s.bandTop()), float64(s.bandBottom())
	w.x = rand.Float64() * float64(s.w)
	w.y = top + rand.Float64()*(bottom-top)
	w.snap()
	return w
}

func (s *swarm) setWinners(targets []flightTarget) {
	if s.closed {
		return
	}
	want := map[string]bool{}
	for _, t := range targets {
		want[t.key] = true
	}
	seen := map[string]bool{}
	at := float64(s.stepN)
	for _, t := range targets {
		if seen[t.key] {
			continue
		}
		seen[t.key] = true
		w := s.byKey[t.key]
		if w == nil {
			w = s.addExtra(t)
			if w == nil {
				continue
			}
			w.state = wordSwim
		}
		s.setIdentity(w, t)
		switch w.state {
		case wordSwim:
			w.to = t
			w.state = wordWait
			w.start = int(math.Round(at))
			at += 1.5
			w.until = s.stepN + 66
			s.ensureBig(w)
			w.snap()
		case wordWait, wordFly:
			if w.to.at != t.at {
				w.to = t
				w.until = s.stepN + 66
			} else {
				w.to = t
			}
			s.ensureBig(w)
		case wordBack:
			w.to = t
			w.state = wordFly
			w.until = s.stepN + 66
			s.ensureBig(w)
			w.snap()
		case wordRow:
			w.to = t
			w.x, w.y = float64(t.at.X), float64(t.at.Y)
			w.snap()
		}
	}
	for _, w := range s.words {
		if want[w.key] {
			continue
		}
		switch w.state {
		case wordWait:
			w.state = wordSwim
			w.to = flightTarget{}
			w.snap()
		case wordFly:
			w.state = wordBack
			w.until = s.stepN + 60
			w.alpha = 1
			w.to = flightTarget{}
			w.snap()
		case wordRow:
			w.x, w.y = float64(w.to.at.X), float64(w.to.at.Y)
			if !s.ray {
				s.burst(w.x, w.y, 4, 10)
			}
			w.vx = rand.Float64()*14 - 7
			w.vy = 3 + rand.Float64()*5
			w.state = wordBack
			w.until = s.stepN + 60
			w.alpha = 1
			w.to = flightTarget{}
			w.snap()
		}
	}
}

func (s *swarm) coming(key string) bool {
	if s == nil || key == "" {
		return false
	}
	w := s.byKey[key]
	return w != nil && (w.state == wordWait || w.state == wordFly)
}

func (s *swarm) landAll() {
	for _, w := range s.words {
		if w.state == wordWait || w.state == wordFly {
			w.state = wordRow
			w.x, w.y = float64(w.to.at.X), float64(w.to.at.Y)
			w.snap()
		}
	}
}

func (s *swarm) frame(now time.Time) {
	if s.closed {
		return
	}
	dt := now.Sub(s.last)
	if dt < 0 {
		dt = 0
	}
	s.last = now
	const step = time.Second / 60
	s.acc += dt
	n := int(s.acc / step)
	if n > 30 {
		n = 30
		s.acc = 0
	} else {
		s.acc -= time.Duration(n) * step
	}
	for range n {
		s.step()
	}
	s.uploadFlames()
	s.draw()
	s.x.Sync()
}

func (s *swarm) step() {
	s.stepN++
	s.t += 1000.0 / 60
	hasText := s.bar != nil && s.bar.field.String() != ""
	for _, w := range s.words {
		w.px, w.py = w.x, w.y
		oldState := w.state
		goal := .2 + float64(w.size-12)/12
		if goal < .15 {
			goal = .15
		}
		if hasText {
			goal = .18
		}
		if w.state == wordSwim || w.state == wordWait || w.state == wordBack {
			if w.alpha < goal {
				w.alpha = min(goal, w.alpha+.05)
			} else if w.alpha > goal {
				w.alpha = max(goal, w.alpha-.05)
			}
		}
		if w.state == wordWait && s.stepN >= w.start {
			w.state = wordFly
			w.vx = rand.Float64()*4 - 2
			w.vy = 2 + rand.Float64()*3
		}
		switch w.state {
		case wordSwim, wordWait:
			s.swimStep(w)
		case wordFly:
			s.flyStep(w)
		case wordRow:
			w.x, w.y = float64(w.to.at.X), float64(w.to.at.Y)
		case wordBack:
			s.backStep(w)
		}
		if w.state != oldState {
			w.snap()
		}
		if w.state != wordFly {
			w.flame = max(0, w.flame-.09)
		}
	}
	kept := s.words[:0]
	for _, w := range s.words {
		if !w.dropped {
			kept = append(kept, w)
		}
	}
	s.words = kept
	keptPuffs := s.puffs[:0]
	for i := range s.puffs {
		p := &s.puffs[i]
		p.px, p.py = p.x, p.y
		p.x += p.vx
		p.y += p.vy
		p.vx *= .94
		p.vy = p.vy*.94 - .02
		p.life -= .036
		if p.life > 0 {
			keptPuffs = append(keptPuffs, *p)
		}
	}
	s.puffs = keptPuffs
}

func (s *swarm) burst(x, y float64, kind, n int) {
	if s.ray {
		return
	}
	for range (n + 2) / 3 {
		a, v := rand.Float64()*7, .3+rand.Float64()*2.3
		px, py := x+rand.Float64()*88-44, y+rand.Float64()*20-10
		s.puffs = append(s.puffs, puff{
			x: px, y: py, px: px, py: py,
			vx: math.Cos(a) * v, vy: math.Sin(a) * v * .6,
			life: 1, r: 22 + rand.Float64()*24, kind: kind,
		})
	}
}

func (s *swarm) flyStep(w *word) {
	tx, ty := float64(w.to.at.X), float64(w.to.at.Y)
	w.vx = (w.vx + (tx-w.x)*.009) * .875
	w.vy = (w.vy + (ty-w.y)*.009) * .875
	w.x += w.vx
	w.y += w.vy
	if w.until-s.stepN <= 12 {
		w.x += (tx - w.x) * .35
		w.y += (ty - w.y) * .35
	}
	if v := math.Hypot(w.vx, w.vy); v > 0 {
		w.dirX, w.dirY = w.vx/v, w.vy/v
		w.speed = v
	} else {
		w.speed = 0
	}
	if !s.ray && rand.Float64() < .35 {
		s.puffs = append(s.puffs, puff{x: w.x, y: w.y, px: w.x, py: w.y, life: .45, r: 18, kind: int(w.group)})
	}
	w.flame = min(1, w.flame+.12)
	if math.Hypot(tx-w.x, ty-w.y) < 8 || s.stepN >= w.until {
		w.x, w.y = tx, ty
		w.state = wordRow
		w.snap()
		if !s.ray {
			s.burst(w.x, w.y, int(w.group), 22)
		}
		if s.bar != nil {
			s.bar.rowLanded()
		}
	}
}

func (s *swarm) backStep(w *word) {
	top, bottom := float64(s.bandTop()), float64(s.bandBottom())
	gx := w.home * float64(s.w)
	gy := top + 12 + w.lane*(bottom-top-30)
	w.vx = (w.vx + (gx-w.x)*.009) * .875
	w.vy = (w.vy + (gy-w.y)*.009) * .875
	w.x += w.vx
	w.y += w.vy
	if w.until-s.stepN <= 12 {
		w.x += (gx - w.x) * .35
		w.y += (gy - w.y) * .35
	}
	if w.y >= float64(s.bandTop())+12 || s.stepN >= w.until {
		s.finishBack(w)
	}
}

func (s *swarm) finishBack(w *word) {
	w.state = wordSwim
	w.vx *= .4
	w.vy *= .4
	w.to = flightTarget{}
	w.snap()
	if w.extra {
		others := 0
		for _, o := range s.words {
			if o != w && !o.dropped {
				others++
			}
		}
		if others >= 60 {
			w.dropped = true
			s.srv.drop(w.label)
			s.srv.drop(w.big)
			delete(s.byKey, w.key)
			return
		}
		w.extra = false
	}
}

func (s *swarm) swimStep(w *word) {
	top, bottom := float64(s.bandTop()), float64(s.h)
	w.vx += math.Sin(s.t/900+w.phase) * .035
	edge := 0.0
	if w.y < top {
		edge = .12
	} else if w.y > bottom-14 {
		edge = -.12
	} else {
		edge = (top + 12 + w.lane*(bottom-top-30) - w.y) * .0012
	}
	w.vy += math.Cos(s.t/700+w.phase*2)*.025 + edge
	w.vx = w.vx*.99 + (w.home*float64(s.w)-w.x)*.0006
	if w.x < 40 {
		w.vx += .08
	}
	if w.x > float64(s.w)-40 {
		w.vx -= .08
	}
	if math.Hypot(w.vx, w.vy) > 1.1 {
		w.vx *= .95
		w.vy *= .95
	}
	w.x += w.vx
	w.y += w.vy
}

func (s *swarm) uploadFlames() {
	if s.flameCh == nil {
		return
	}
	for range 4 {
		select {
		case f := <-s.flameCh:
			s.flames[f.g][f.moment] = s.srv.sprite(f.img)
			s.flameN++
		default:
			return
		}
	}
}

func (s *swarm) flameReady() int {
	return min(16, s.flameN/4)
}

func fixed(v float64) render.Fixed { return render.Fixed(math.Round(v * 65536)) }

func (s *swarm) rest() float64 {
	const step = time.Second / 60
	return max(0, min(1, float64(s.acc)/float64(step)))
}

func mix(a, b, k float64) float64 { return a + (b-a)*k }

func (s *swarm) drawRays() {
	ready := s.flameReady()
	k := s.rest()
	if ready == 0 {
		return
	}
	const fw, fh = 300, 90
	for _, w := range s.words {
		if w.flame <= .02 {
			continue
		}
		sp := s.flames[w.group][(s.stepN/2+w.n)%ready]
		if sp.pic == 0 {
			continue
		}
		dx, dy := w.dirX, w.dirY
		if n := math.Hypot(dx, dy); n > 0 {
			dx, dy = dx/n, dy/n
		} else {
			dx, dy = 0, -1
		}
		scale := max(.08, w.flame*math.Min(1, .35+w.speed/9))
		px, py := -dy, dx
		nx, ny := mix(w.px, w.x, k), mix(w.py, w.y, k)
		m := render.Transform{
			Matrix11: fixed(dx / scale),
			Matrix12: fixed(dy / scale),
			Matrix13: fixed(fw - (dx*nx+dy*ny)/scale),
			Matrix21: fixed(-dy),
			Matrix22: fixed(dx),
			Matrix23: fixed(fh/2 - (-dy*nx + dx*ny)),
			Matrix33: fixed(1),
		}
		loX, loY := math.Inf(1), math.Inf(1)
		hiX, hiY := math.Inf(-1), math.Inf(-1)
		for _, q := range [][2]float64{{0, 0}, {fw, 0}, {0, fh}, {fw, fh}} {
			cx := nx + (q[0]-fw)*scale*dx + (q[1]-fh/2)*px
			cy := ny + (q[0]-fw)*scale*dy + (q[1]-fh/2)*py
			loX, hiX = min(loX, cx), max(hiX, cx)
			loY, hiY = min(loY, cy), max(hiY, cy)
		}
		box := image.Rect(int(math.Floor(loX)), int(math.Floor(loY)),
			int(math.Ceil(hiX))+1, int(math.Ceil(hiY))+1)
		s.stage.light(sp, m, box, w.flame)
	}
}

func (s *swarm) draw() {
	k := s.rest()
	s.band.begin()
	top, bottom := float64(s.bandTop()), float64(s.bandBottom())
	for _, w := range s.words {
		if w.state != wordSwim && w.state != wordWait || w.label.pic == 0 {
			continue
		}
		hw, hh := float64(w.label.w)/2, float64(w.label.h)/2
		x := max(hw, min(float64(s.w)-hw, mix(w.px, w.x, k)))
		y := max(top+hh, min(bottom-hh, mix(w.py, w.y, k)))
		s.band.put(w.label, x, y, w.alpha)
	}
	s.band.end()

	s.stage.begin()
	if s.ray {
		s.drawRays()
	}
	for _, w := range s.words {
		x, y := mix(w.px, w.x, k), mix(w.py, w.y, k)
		switch w.state {
		case wordFly:
			if w.big.pic != 0 {
				s.stage.put(w.big, x, y, 1)
			}
		case wordBack:
			if w.label.pic != 0 {
				s.stage.put(w.label, x, y, w.alpha)
			}
		}
	}
	if !s.ray {
		s.drawPuffs()
	}
	s.stage.end()
}

func (s *swarm) drawPuffs() {
	k := s.rest()
	for _, p := range s.puffs {
		if p.life <= 0 {
			continue
		}
		sp := s.clouds[p.kind]
		r := p.r * (1.5 - p.life*.8)
		if sp.pic == 0 || r < .5 {
			continue
		}
		x, y := mix(p.px, p.x, k), mix(p.py, p.y, k)
		a := 48 / r
		f := 60 / r
		m := render.Transform{
			Matrix11: fixed(a),
			Matrix13: fixed(48 - a*x),
			Matrix22: fixed(f),
			Matrix23: fixed(48 - f*y),
			Matrix33: fixed(1),
		}
		box := image.Rect(
			int(math.Floor(x-r)), int(math.Floor(y-.8*r)),
			int(math.Ceil(x+r))+1, int(math.Ceil(y+.8*r))+1,
		)
		s.stage.light(sp, m, box, p.life*.38)
	}
}
