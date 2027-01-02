// Package widget runs the Lua files that draw the widgets of the dock, the panel and the desktop.
package widget

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"image"
	"image/color"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
	"github.com/yuin/gopher-lua/ast"
	"github.com/yuin/gopher-lua/parse"
)

//go:embed widgets/*.lua
var builtinFS embed.FS

// Theme is what a widget gets to know about the colours of the desktop.
type Theme struct {
	Text, Accent, Highlight, Background string // as #rrggbb
}

// State is what a copy is at one moment.
type State struct {
	W, H  int
	Most  int
	Part  string // the id of the element under the pointer, "" for none
	Theme Theme
}

// Place is where a widget lives: in a bar or on the desktop.
type Place string

const (
	PlaceBar     Place = "bar"
	PlaceDesktop Place = "desktop"
)

// ThemeOf gives the colours of a theme as the widget sees them.
func ThemeOf(t conf.Theme) Theme {
	hex := func(c color.NRGBA) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }
	return Theme{
		Text:       hex(t.Text),
		Accent:     hex(t.Accent),
		Highlight:  hex(t.Highlight),
		Background: hex(t.Background),
	}
}

// Information is what the settings window can say about a widget without running it.
type Information struct {
	ID    string
	Name  string
	User  bool
	Place Place
}

// Bar is the dock, the panel or the desktop, as far as the host knows it.
type Bar interface {
	Post(func())
	RedrawWidget(*Copy)
	OpenWidgetMenu(*Copy)
	OpenPopup(*Copy, *Popup)
	OpenAsk(*Copy, *Ask)
	WidgetFailed(*Copy, string)
}

// Copy is one place where a widget stands: in a bar or on the desktop.
type Copy struct {
	ID     uint64
	Name   string
	script *Script
	bar    Bar
}

type source struct {
	name  string
	data  []byte
	user  bool
	place Place
}

// placeOf reads a top-level place assignment from the source without running it.
func placeOf(data []byte) Place {
	chunk, err := parse.Parse(bytes.NewReader(data), "widget")
	if err != nil {
		return PlaceBar
	}
	place := PlaceBar
	for _, stmt := range chunk {
		a, ok := stmt.(*ast.AssignStmt)
		if !ok || len(a.Lhs) != 1 || len(a.Rhs) != 1 {
			continue
		}
		id, ok := a.Lhs[0].(*ast.IdentExpr)
		if !ok || id.Value != "place" {
			continue
		}
		s, ok := a.Rhs[0].(*ast.StringExpr)
		if ok && s.Value == string(PlaceDesktop) {
			place = PlaceDesktop
		} else {
			place = PlaceBar
		}
	}
	return place
}

func userDir() string { return filepath.Join(conf.Dir(), "widgets") }

func builtinNames() []string {
	entries, _ := builtinFS.ReadDir("widgets")
	var names []string
	shown := map[string]string{}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".lua") {
			name := strings.TrimSuffix(e.Name(), ".lua")
			b, _ := builtinFS.ReadFile("widgets/" + e.Name())
			names = append(names, name)
			shown[name] = firstName(b, name)
		}
	}
	sort.SliceStable(names, func(i, j int) bool { return shown[names[i]] < shown[names[j]] })
	return names
}

// sources reads the built-in files and the files of the user, the user's first for a name.
func sources() (list []source, info map[string]Information) {
	info = map[string]Information{}
	seen := map[string]bool{}
	read := func(name string, data []byte, user bool) {
		if seen[name] {
			return
		}
		seen[name] = true
		place := placeOf(data)
		list = append(list, source{name, data, user, place})
		info[name] = Information{ID: name, Name: firstName(data, name), User: user, Place: place}
	}
	// The built-in widgets come in the order of their shown names, unless the user has one of the same name.
	userFiles := map[string]string{}
	if entries, err := os.ReadDir(userDir()); err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".lua") {
				continue
			}
			userFiles[strings.TrimSuffix(e.Name(), ".lua")] = filepath.Join(userDir(), e.Name())
		}
	}
	for _, name := range builtinNames() {
		if p, ok := userFiles[name]; ok {
			if b, err := os.ReadFile(p); err == nil {
				read(name, b, true)
				delete(userFiles, name)
				continue
			}
		}
		if b, err := builtinFS.ReadFile("widgets/" + name + ".lua"); err == nil {
			read(name, b, false)
		}
	}
	var extra []string
	for name := range userFiles {
		extra = append(extra, name)
	}
	sort.Strings(extra)
	for _, name := range extra {
		if b, err := os.ReadFile(userFiles[name]); err == nil {
			read(name, b, true)
		}
	}
	return list, info
}

func firstName(data []byte, fallback string) string {
	line := string(data)
	if i := strings.IndexByte(line, '\n'); i >= 0 {
		line = line[:i]
	}
	line = strings.TrimSpace(strings.TrimPrefix(line, "\ufeff"))
	if strings.HasPrefix(line, "--") {
		if s := strings.TrimSpace(strings.TrimPrefix(line, "--")); s != "" {
			return s
		}
	}
	return fallback
}

// List gives every widget that exists now in this place, and its readable name.
func List(place Place) []Information {
	ss, info := sources()
	var list []Information
	for _, s := range ss {
		if i, ok := info[s.name]; ok && i.Place == place {
			list = append(list, i)
		}
	}
	return list
}

// Exists reports whether a widget with this name exists in this place now.
func Exists(name string, place Place) bool {
	_, info := sources()
	i, ok := info[name]
	return ok && i.Place == place
}

// Info returns what is known about a widget.
func Info(name string) (Information, bool) {
	_, info := sources()
	i, ok := info[name]
	return i, ok
}

// Host runs all widget files of this process. The dock, the panel and the desktop share it.
type Host struct {
	mu      sync.Mutex
	scripts map[string]*Script
	copies  map[string]map[*Copy]bool
	visible map[*Copy]bool
	font    string
	nextID  atomic.Uint64

	layoutOnce sync.Once
	layoutSvc  *layoutService
}

var shared = &Host{scripts: map[string]*Script{}, copies: map[string]map[*Copy]bool{}, visible: map[*Copy]bool{}}

// Shared is the host of this process.
func Shared() *Host { return shared }

// SetFont tells the host which font to use for text in the pictures of widgets.
func (h *Host) SetFont(path string) {
	h.mu.Lock()
	h.font = path
	h.mu.Unlock()
}

func (h *Host) fontPath() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.font
}

// Has reports whether a widget file exists in the host now for this place.
func (h *Host) Has(name string, place Place) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.scripts[name]
	return s != nil && s.place == place
}

// Reload reads the widget folder again. Files that changed get a new Lua state; the others keep theirs.
func (h *Host) Reload() {
	list, _ := sources()
	byName := map[string]source{}
	for _, s := range list {
		byName[s.name] = s
	}
	h.mu.Lock()
	for name, s := range h.scripts {
		if _, ok := byName[name]; !ok {
			s.stop()
			delete(h.scripts, name)
			delete(h.copies, name)
		}
	}
	type startItem struct {
		s    *Script
		data []byte
	}
	var start []startItem
	type change struct {
		s *Script
		b []byte
	}
	var changed []change
	for _, src := range list {
		if old := h.scripts[src.name]; old != nil {
			if old.source == string(src.data) {
				continue
			}
			old.source, old.place = string(src.data), src.place
			changed = append(changed, change{old, src.data})
			continue
		}
		s := &Script{host: h, name: src.name, source: string(src.data), place: src.place, qsig: make(chan struct{}, 1), stopCh: make(chan struct{}), visCh: make(chan struct{})}
		h.scripts[src.name] = s
		start = append(start, startItem{s, src.data})
	}
	h.mu.Unlock()
	for _, it := range start {
		go it.s.run(it.data)
	}
	for _, it := range changed {
		it.s.stopGeneration()
		it.s.enqueue(func(s *Script) { s.load(string(it.b)) })
	}
}

func (h *Host) layout() *layoutService {
	h.layoutOnce.Do(func() { h.layoutSvc = newLayoutService() })
	return h.layoutSvc
}

// NewCopy registers a copy of a widget in a bar or on the desktop.
func (h *Host) NewCopy(name string, place Place, bar Bar) *Copy {
	h.mu.Lock()
	s := h.scripts[name]
	if s == nil || s.place != place {
		h.mu.Unlock()
		return nil
	}
	c := &Copy{ID: h.nextID.Add(1), Name: name, script: s, bar: bar}
	if h.copies[name] == nil {
		h.copies[name] = map[*Copy]bool{}
	}
	h.copies[name][c] = true
	h.mu.Unlock()
	return c
}

// RemoveCopy forgets one copy when its bar rebuilt its list or the copy went away.
func (h *Host) RemoveCopy(c *Copy) {
	if c == nil {
		return
	}
	h.mu.Lock()
	delete(h.copies[c.Name], c)
	delete(h.visible, c)
	h.mu.Unlock()
	if c.script != nil {
		c.script.enqueue(func(s *Script) {
			if s.ws != nil {
				delete(s.ws.copyRev, s.ws.copies[c])
				delete(s.ws.copies, c)
			}
		})
	}
	h.updateVisible(c.Name)
}

// SetVisible tells the host whether a copy is on the screen. Timers repeat only while one is.
func (h *Host) SetVisible(c *Copy, on bool) {
	if c == nil {
		return
	}
	h.mu.Lock()
	old := h.visible[c]
	if on {
		h.visible[c] = true
	} else {
		delete(h.visible, c)
	}
	changed := old != on
	h.mu.Unlock()
	if changed {
		h.updateVisible(c.Name)
	}
}

func (h *Host) updateVisible(name string) {
	h.mu.Lock()
	s := h.scripts[name]
	n := 0
	for c := range h.copies[name] {
		if h.visible[c] {
			n++
		}
	}
	h.mu.Unlock()
	if s != nil {
		s.setVisible(n)
	}
}

func (h *Host) failScript(s *Script, err error) {
	h.mu.Lock()
	var list []*Copy
	for c := range h.copies[s.name] {
		list = append(list, c)
	}
	h.mu.Unlock()
	for _, c := range list {
		h.failCopy(c, err)
	}
}

func (h *Host) failCopy(c *Copy, err error) {
	if c == nil {
		return
	}
	msg := err.Error()
	c.bar.Post(func() { c.bar.WidgetFailed(c, msg) })
}

// --- one file ---

// Picture is one drawing of a widget.
type Picture struct {
	Img   *image.RGBA
	Boxes []ui.Part
	SVG   string
}

type Script struct {
	host    *Host
	name    string
	source  string
	place   Place
	genNext atomic.Uint64

	qmu    sync.Mutex
	queue  []func(*Script)
	qsig   chan struct{}
	stopCh chan struct{}
	closed atomic.Bool

	genMu     sync.Mutex
	genCancel func()

	visMu sync.Mutex
	visN  int
	visCh chan struct{}

	redMu      sync.Mutex
	redPending bool
	lastRed    time.Time

	// only the goroutine of the file uses this
	ws *workspace
}

func (s *Script) enqueue(fn func(*Script)) {
	if s.closed.Load() {
		return
	}
	s.qmu.Lock()
	s.queue = append(s.queue, fn)
	s.qmu.Unlock()
	select {
	case s.qsig <- struct{}{}:
	default:
	}
}

func (s *Script) stop() {
	if s.closed.Swap(true) {
		return
	}
	s.stopGeneration()
	close(s.stopCh)
}

func (s *Script) stopGeneration() {
	s.genMu.Lock()
	if s.genCancel != nil {
		s.genCancel()
		s.genCancel = nil
	}
	s.genMu.Unlock()
}

func (s *Script) setCancel(cancel func()) {
	s.genMu.Lock()
	s.genCancel = cancel
	s.genMu.Unlock()
}

func (s *Script) setVisible(n int) {
	s.visMu.Lock()
	if n != s.visN {
		s.visN = n
		if s.visCh != nil {
			close(s.visCh)
		}
		s.visCh = make(chan struct{})
	}
	s.visMu.Unlock()
}

func (s *Script) visible() bool {
	s.visMu.Lock()
	defer s.visMu.Unlock()
	return s.visN > 0
}

func (s *Script) visWait() <-chan struct{} {
	s.visMu.Lock()
	defer s.visMu.Unlock()
	return s.visCh
}

func (s *Script) RequestRedraw() {
	s.redMu.Lock()
	if s.redPending {
		s.redMu.Unlock()
		return
	}
	now := time.Now()
	wait := 33*time.Millisecond - now.Sub(s.lastRed)
	if wait < 0 {
		wait = 0
	}
	s.redPending = true
	s.redMu.Unlock()
	time.AfterFunc(wait, func() {
		if s.closed.Load() {
			return
		}
		s.redMu.Lock()
		s.redPending = false
		s.lastRed = time.Now()
		s.redMu.Unlock()
		h := s.host
		h.mu.Lock()
		var list []*Copy
		for c := range h.copies[s.name] {
			list = append(list, c)
		}
		h.mu.Unlock()
		for _, c := range list {
			c.bar.Post(func() { c.bar.RedrawWidget(c) })
		}
	})
}

func (s *Script) run(first []byte) {
	if first != nil {
		s.load(string(first))
	}
	for {
		select {
		case <-s.stopCh:
			s.cleanup()
			return
		case <-s.qsig:
			for {
				s.qmu.Lock()
				if len(s.queue) == 0 {
					s.qmu.Unlock()
					break
				}
				fn := s.queue[0]
				s.queue = s.queue[1:]
				s.qmu.Unlock()
				s.safe(fn)
				select {
				case <-s.stopCh:
					s.cleanup()
					return
				default:
				}
			}
		}
	}
}

func (s *Script) cleanup() {
	if s.ws != nil {
		s.ws.close()
		s.ws = nil
	}
}

func (s *Script) safe(fn func(*Script)) {
	defer func() {
		if r := recover(); r != nil {
			s.cleanup()
			s.host.failScript(s, errString(r))
		}
	}()
	fn(s)
}

// errString is the error that a panic of a widget stands for.
func errString(v any) error {
	switch v := v.(type) {
	case error:
		return v
	case rune:
		return errors.New(strings.TrimSpace(string(v)))
	case []byte:
		return errors.New(strings.TrimSpace(string(v)))
	case string:
		return errors.New(strings.TrimSpace(v))
	}
	return errors.New("error")
}

func (s *Script) load(source string) {
	if s.ws != nil {
		s.ws.close()
		s.ws = nil
	}
	ws := newWorkspace(s, source)
	s.ws = ws
	s.setCancel(ws.cancel)
	if err := ws.load(); err != nil {
		ws.loadErr = err
	}
}

// --- what a bar asks a copy ---

var errNoWidget = errors.New("no such widget")

type callOpts struct {
	gen      uint64 // check the workspace generation when not zero
	failLoad bool
	failCall bool
}

func postResult[T any](c *Copy, cb func(T, error), v T, err error) {
	if cb == nil {
		return
	}
	show := func() { cb(v, err) }
	if c != nil {
		c.bar.Post(show)
	} else {
		show()
	}
}

func runOn[T any](s *Script, opts callOpts, def T, c *Copy, cb func(T, error), fn func(*workspace) (T, error)) {
	s.enqueue(func(s *Script) {
		ws := s.ws
		if opts.gen != 0 && (ws == nil || ws.gen != opts.gen) {
			postResult(c, cb, def, errors.New("the widget has changed"))
			return
		}
		if ws == nil || ws.loadErr != nil {
			err := wsLoadErr(ws)
			if opts.failLoad {
				s.host.failCopy(c, err)
			}
			postResult(c, cb, def, err)
			return
		}
		v, err := fn(ws)
		if err != nil && opts.failCall {
			s.host.failCopy(c, err)
		}
		postResult(c, cb, v, err)
	})
}

func runErr(s *Script, opts callOpts, c *Copy, cb func(error), fn func(*workspace) error) {
	var report func(struct{}, error)
	if cb != nil {
		report = func(_ struct{}, err error) { cb(err) }
	}
	runOn(s, opts, struct{}{}, c, report, func(ws *workspace) (struct{}, error) {
		return struct{}{}, fn(ws)
	})
}

func onCopy[T any](c *Copy, opts callOpts, def T, nilErr error, cb func(T, error), fn func(*workspace) (T, error)) {
	if c == nil || c.script == nil {
		cb(def, nilErr)
		return
	}
	runOn(c.script, opts, def, c, cb, fn)
}

func onErr(c *Copy, opts callOpts, nilErr error, cb func(error), fn func(*workspace) error) {
	if c == nil || c.script == nil {
		if cb != nil {
			cb(nilErr)
		}
		return
	}
	runErr(c.script, opts, c, cb, fn)
}

func wsLoadErr(ws *workspace) error {
	if ws == nil {
		return errors.New("the widget was stopped")
	}
	return ws.loadErr
}

func (h *Host) Draw(c *Copy, st State, cb func(Picture, error)) {
	onCopy(c, callOpts{failLoad: true, failCall: true}, Picture{}, errNoWidget, cb, func(ws *workspace) (Picture, error) { return ws.draw(c, st) })
}

func (h *Host) Width(c *Copy, st State, cb func(int, error)) {
	onCopy(c, callOpts{}, st.H, nil, cb, func(ws *workspace) (int, error) { return ws.width(c, st) })
}

func (h *Host) Click(c *Copy, st State, part, button string, cb func(error)) {
	onErr(c, callOpts{failLoad: true, failCall: true}, errNoWidget, cb, func(ws *workspace) error { return ws.click(c, st, part, button) })
}

func (h *Host) Scroll(c *Copy, st State, part string, up bool, cb func(error)) {
	onErr(c, callOpts{failLoad: true, failCall: true}, errNoWidget, cb, func(ws *workspace) error { return ws.scroll(c, st, part, up) })
}

func (h *Host) Tip(c *Copy, st State, part string, cb func(string, error)) {
	onCopy(c, callOpts{}, "", nil, cb, func(ws *workspace) (string, error) { return ws.tip(c, st, part) })
}

func (h *Host) OpenMenu(c *Copy, st State, cb func([]MenuEntry, error)) {
	onCopy(c, callOpts{failLoad: true, failCall: true}, nil, errNoWidget, cb, func(ws *workspace) ([]MenuEntry, error) { return ws.openMenu(c, st) })
}

func (h *Host) Menu(c *Copy, st State, cb func([]MenuEntry, error)) {
	onCopy(c, callOpts{failLoad: true, failCall: true}, nil, errNoWidget, cb, func(ws *workspace) ([]MenuEntry, error) { return ws.menuEntriesFor(c, st) })
}

func (h *Host) MenuOpen(c *Copy, st State, open bool, cb func(error)) {
	onErr(c, callOpts{failCall: true}, nil, cb, func(ws *workspace) error { return ws.menuOpen(c, st, open) })
}

func (h *Host) AskCheck(a *Ask, text string, cb func(string, error)) {
	if a == nil || a.script == nil {
		cb("", nil)
		return
	}
	runOn(a.script, callOpts{gen: a.gen, failLoad: true, failCall: true}, "", a.copy, cb, func(ws *workspace) (string, error) { return ws.askCheck(a, text) })
}

func (h *Host) AskDone(a *Ask, text string) {
	if a == nil || a.script == nil {
		return
	}
	runErr(a.script, callOpts{gen: a.gen, failLoad: true, failCall: true}, a.copy, nil, func(ws *workspace) error { return ws.askDone(a, text) })
}

func (h *Host) PopupDraw(p *Popup, st State, cb func(Picture, error)) {
	if p == nil || p.script == nil {
		cb(Picture{}, errors.New("the popup is gone"))
		return
	}
	runOn(p.script, callOpts{gen: p.gen}, Picture{}, p.copy, cb, func(ws *workspace) (Picture, error) { return ws.popupDraw(p, st) })
}

func (h *Host) PopupClick(p *Popup, st State, part, button string) {
	if p == nil || p.script == nil {
		return
	}
	runErr(p.script, callOpts{gen: p.gen, failLoad: true, failCall: true}, p.copy, nil, func(ws *workspace) error { return ws.popupClick(p, st, part, button) })
}

func (h *Host) PopupScroll(p *Popup, st State, part string, up bool) {
	if p == nil || p.script == nil {
		return
	}
	runErr(p.script, callOpts{gen: p.gen, failLoad: true, failCall: true}, p.copy, nil, func(ws *workspace) error { return ws.popupScroll(p, st, part, up) })
}
