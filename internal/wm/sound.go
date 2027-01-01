package wm

import (
	"bytes"
	"log"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/sound"
)

const (
	soundRefresh = time.Second
	maxParents   = 64
)

// programID names the program that windows with the same value belong to.
type programID struct {
	app      string // the installed program, when there is one
	instance string // WM_CLASS otherwise
	class    string
	win      xproto.Window // a window without WM_CLASS is its own program
}

type streamList []sound.Stream

// programStreams are the active streams of one program, by sound.Kind.
type programStreams [2][]sound.Stream

type kindButton struct {
	active, muted bool
}

type soundState [2]kindButton

var audioKinds = [...]struct {
	kind   sound.Kind
	button button
}{
	{sound.Output, soundButton},
	{sound.Input, microphoneButton},
}

func (p programStreams) active(kind sound.Kind) bool { return len(p[kind]) > 0 }

func (p programStreams) muted(kind sound.Kind) bool {
	if len(p[kind]) == 0 {
		return false
	}
	for _, s := range p[kind] {
		if !s.Muted {
			return false
		}
	}
	return true
}

func (p programStreams) shown() (s soundState) {
	for _, k := range audioKinds {
		if p.active(k.kind) {
			s[k.kind] = kindButton{active: true, muted: p.muted(k.kind)}
		}
	}
	return s
}

// audioButtons are the sound and microphone buttons that a window's program needs.
func (w *wm) audioButtons(c *client) (list []button) {
	ps := w.programs[c.program]
	for _, k := range audioKinds {
		if ps.active(k.kind) {
			list = append(list, k.button)
		}
	}
	return list
}

func buttonKind(b button) (sound.Kind, bool) {
	for _, k := range audioKinds {
		if k.button == b {
			return k.kind, true
		}
	}
	return 0, false
}

func (w *wm) buttonMuted(c *client, b button) bool {
	kind, ok := buttonKind(b)
	return ok && w.programs[c.program].muted(kind)
}

// toggleMute mutes or unmutes the active streams of a window's program and kind.
func (w *wm) toggleMute(c *client, b button) {
	kind, ok := buttonKind(b)
	if !ok {
		return
	}
	ps := w.programs[c.program]
	if !ps.active(kind) {
		return
	}
	w.mutes = append(w.mutes, muteRequest{streams: slices.Clone(ps[kind]), on: !ps.muted(kind)})
}

type muteRequest struct {
	streams []sound.Stream
	on      bool
}

// audioWorker lists the active streams and changes mutes in the background, so that a slow sound tool never stops the loop.
type audioWorker struct {
	done      chan struct{}
	snapshots chan streamList
	mutes     chan muteRequest
}

func startAudio() *audioWorker {
	a := &audioWorker{done: make(chan struct{}), snapshots: make(chan streamList), mutes: make(chan muteRequest)}
	go a.run()
	return a
}

func (a *audioWorker) stop() { close(a.done) }

func (a *audioWorker) run() {
	tick := time.NewTicker(soundRefresh)
	defer tick.Stop()
	if !a.push(sound.Streams()) {
		return
	}
	for {
		select {
		case <-a.done:
			return
		case req := <-a.mutes:
			for _, s := range req.streams {
				select {
				case <-a.done:
					return
				default:
				}
				if err := s.Mute(req.on); err != nil {
					log.Printf("sound: %v", err)
				}
			}
			if !a.push(sound.Streams()) {
				return
			}
		case <-tick.C:
			if !a.push(sound.Streams()) {
				return
			}
		}
	}
}

func (a *audioWorker) push(streams []sound.Stream) bool {
	select {
	case a.snapshots <- streamList(streams):
		return true
	case <-a.done:
		return false
	}
}

// readProgram sets a provisional program identity of a window and asks the background lookup for its installed program.
func (w *wm) readProgram(c *client) {
	instance, class := w.x.Class(c.win)
	w.programSeq++
	c.programSeq = w.programSeq
	if instance == "" && class == "" {
		c.program = programID{win: c.win}
		return
	}
	c.program = programID{instance: instance, class: class}
	w.lookups = append(w.lookups, programRequest{win: c.win, seq: c.programSeq, instance: instance, class: class})
}

// applyProgram takes the result of a background lookup, unless the window has gone or its class has changed.
func (w *wm) applyProgram(res programResult) {
	c := w.wins[res.win]
	if c == nil || c.programSeq != res.seq || res.app == "" {
		return
	}
	if instance, class := w.x.Class(c.win); instance != res.instance || class != res.class {
		return
	}
	next := programID{app: res.app}
	if c.program == next {
		return
	}
	c.program = next
	w.mapStreams()
	if c.shown {
		w.draw(c)
	}
}

type programRequest struct {
	win      xproto.Window
	seq      int
	instance string
	class    string
}

type programResult struct {
	win             xproto.Window
	seq             int
	instance, class string
	app             string
}

// programWorker looks programs up in the desktop files in the background, so that the loop never reads a file.
type programWorker struct {
	done    chan struct{}
	asks    chan programRequest
	results chan programResult
}

func startPrograms() *programWorker {
	p := &programWorker{done: make(chan struct{}), asks: make(chan programRequest), results: make(chan programResult)}
	go p.run()
	return p
}

func (p *programWorker) stop() { close(p.done) }

func (p *programWorker) run() {
	for {
		select {
		case <-p.done:
			return
		case req := <-p.asks:
			select {
			case <-p.done:
				return
			default:
			}
			app := ""
			if a := apps.ForWindow(req.instance, req.class); a != nil {
				app = a.ID
			}
			select {
			case p.results <- programResult{win: req.win, seq: req.seq, instance: req.instance, class: req.class, app: app}:
			case <-p.done:
				return
			}
		}
	}
}

// mapStreams maps the active streams to the programs of the windows. A stream belongs to the program of the
// first windows on its parent chain.
func (w *wm) mapStreams() {
	byPID := map[int][]*client{}
	for _, c := range w.clients {
		if c.pid > 0 {
			byPID[c.pid] = append(byPID[c.pid], c)
		}
	}
	next := map[programID]programStreams{}
	for _, s := range w.streams {
		p, ok := ownerProgram(s.PID, byPID)
		if !ok {
			continue
		}
		ps := next[p]
		ps[s.Kind] = append(ps[s.Kind], s)
		next[p] = ps
	}
	changed := map[programID]bool{}
	for p, ps := range next {
		if ps.shown() != w.programs[p].shown() {
			changed[p] = true
		}
	}
	for p, ps := range w.programs {
		if _, ok := next[p]; !ok && ps.shown() != (soundState{}) {
			changed[p] = true
		}
	}
	w.programs = next
	for _, c := range w.clients {
		if c.shown && changed[c.program] {
			w.draw(c)
		}
	}
}

func ownerProgram(pid int, byPID map[int][]*client) (programID, bool) {
	seen := map[int]bool{}
	for steps := 0; pid > 1 && steps < maxParents && !seen[pid]; steps++ {
		seen[pid] = true
		if wins := byPID[pid]; len(wins) > 0 {
			owner := wins[0].program
			for _, c := range wins[1:] {
				if c.program != owner {
					return programID{}, false
				}
			}
			return owner, true
		}
		parent, ok := parentPID(pid)
		if !ok {
			break
		}
		pid = parent
	}
	return programID{}, false
}

// parentPID reads the parent of a process from /proc.
func parentPID(pid int) (int, bool) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return 0, false
	}
	i := bytes.LastIndexByte(b, ')')
	if i < 0 {
		return 0, false
	}
	f := strings.Fields(string(b[i+1:]))
	if len(f) < 2 {
		return 0, false
	}
	ppid, err := strconv.Atoi(f[1])
	if err != nil {
		return 0, false
	}
	return ppid, true
}
