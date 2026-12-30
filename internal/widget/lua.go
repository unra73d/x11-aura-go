package widget

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/unra73d/x11-aura-go/internal/ui"
	lua "github.com/yuin/gopher-lua"
)

type luaFunc = lua.LFunction

// MenuEntry is one line that a widget's menu returns.
type MenuEntry struct {
	Label  string
	Hint   string
	Marked bool
	Tone   string // "faint" or "alert"
	Run    func()
}

// Popup is a larger picture that a widget shows beside the bar.
type Popup struct {
	W, H     int
	script   *Script
	copy     *Copy
	gen      uint64
	drawFn   *luaFunc
	clickFn  *luaFunc
	scrollFn *luaFunc
}

// Copy returns the copy that owns the popup.
func (p *Popup) Copy() *Copy { return p.copy }

// Ask is a question for the user from a widget.
type Ask struct {
	Title  string
	Action string
	Secret bool
	Max    int
	script *Script
	copy   *Copy
	gen    uint64
	check  *luaFunc
	done   *luaFunc
}

type workspace struct {
	s       *Script
	host    *Host
	src     string
	gen     uint64
	ctx     context.Context
	cancel  context.CancelFunc
	L       *lua.LState
	mod     *lua.LTable
	loadErr error

	copies   map[*Copy]*lua.LTable
	copyRev  map[*lua.LTable]*Copy
	fontPath string
	thin     *ui.Fonts
	bold     *ui.Fonts

	layoutCancels []func()
	closed        bool
}

func newWorkspace(s *Script, source string) *workspace {
	ctx, cancel := context.WithCancel(context.Background())
	return &workspace{s: s, host: s.host, src: source, gen: s.genNext.Add(1), ctx: ctx, cancel: cancel,
		copies: map[*Copy]*lua.LTable{}, copyRev: map[*lua.LTable]*Copy{}}
}

func (ws *workspace) close() {
	if ws.closed {
		return
	}
	ws.closed = true
	ws.cancel()
	for _, cancel := range ws.layoutCancels {
		cancel()
	}
	ws.layoutCancels = nil
	if ws.L != nil {
		ws.L.Close()
		ws.L = nil
	}
}

func (ws *workspace) ensureFonts() {
	path := ws.host.fontPath()
	if ws.thin == nil || ws.bold == nil || ws.fontPath != path {
		ws.fontPath = path
		ws.thin = ui.OpenFonts(path, false)
		ws.bold = ui.OpenFonts(path, true)
	}
}

func (ws *workspace) load() error {
	L := lua.NewState()
	ws.L = L
	ws.register()
	fn, err := L.Load(strings.NewReader(ws.src), ws.s.name+".lua")
	if err != nil {
		return err
	}
	base := L.GetTop()
	L.Push(fn)
	if err := ws.pcall(L, 0, 1); err != nil {
		L.SetTop(base)
		return err
	}
	val := L.Get(base + 1)
	L.SetTop(base)
	mod, ok := val.(*lua.LTable)
	if !ok {
		return errors.New("the widget file must return a table")
	}
	ws.mod = mod
	if getFunc(mod, "draw") == nil {
		return errors.New("draw is missing")
	}
	return nil
}

func (ws *workspace) pcall(L *lua.LState, nargs, nret int) error {
	ctx, cancel := context.WithTimeout(ws.ctx, 5*time.Second)
	defer cancel()
	L.SetContext(ctx)
	err := L.PCall(nargs, nret, nil)
	L.RemoveContext()
	if err != nil && ctx.Err() == context.DeadlineExceeded {
		// It would hang again at the next call, so it rests until its file is loaded again.
		err = errors.New("the widget did not finish in 5 seconds")
		ws.loadErr = err
		ws.cancel()
		ws.host.failScript(ws.s, err)
	}
	return err
}

func tableFunc(t *lua.LTable, name string) *lua.LFunction {
	fn, _ := t.RawGetString(name).(*lua.LFunction)
	return fn
}

func getFunc(t *lua.LTable, name string) *lua.LFunction {
	if t == nil {
		return nil
	}
	return tableFunc(t, name)
}

func (ws *workspace) call(fn *lua.LFunction, args ...lua.LValue) ([]lua.LValue, error) {
	if fn == nil {
		return nil, nil
	}
	if err := ws.ctx.Err(); err != nil {
		return nil, errors.New("the widget was stopped")
	}
	L := ws.L
	base := L.GetTop()
	L.Push(fn)
	for _, a := range args {
		L.Push(a)
	}
	if err := ws.pcall(L, len(args), lua.MultRet); err != nil {
		L.SetTop(base)
		return nil, err
	}
	n := L.GetTop() - base
	res := make([]lua.LValue, n)
	for i := 0; i < n; i++ {
		res[i] = L.Get(base + 1 + i)
	}
	L.SetTop(base)
	return res, nil
}

func (ws *workspace) updateCopy(c *Copy, st State) *lua.LTable {
	L := ws.L
	tab := ws.copies[c]
	if tab == nil {
		tab = L.NewTable()
		ws.copies[c] = tab
		ws.copyRev[tab] = c
	}
	tab.RawSetString("w", lua.LNumber(st.W))
	tab.RawSetString("h", lua.LNumber(st.H))
	tab.RawSetString("part", ws.partValue(st.Part))
	theme := L.NewTable()
	theme.RawSetString("text", lua.LString(st.Theme.Text))
	theme.RawSetString("accent", lua.LString(st.Theme.Accent))
	theme.RawSetString("highlight", lua.LString(st.Theme.Highlight))
	theme.RawSetString("background", lua.LString(st.Theme.Background))
	tab.RawSetString("theme", theme)
	return tab
}

func (ws *workspace) partValue(part string) lua.LValue {
	if part == "" {
		return lua.LNil
	}
	return lua.LString(part)
}

func (ws *workspace) invoke(name string, c *Copy, st State, args ...lua.LValue) ([]lua.LValue, error) {
	if ws.loadErr != nil {
		return nil, ws.loadErr
	}
	tab := ws.updateCopy(c, st)
	return ws.call(getFunc(ws.mod, name), append([]lua.LValue{tab}, args...)...)
}

func push(L *lua.LState, v lua.LValue) int {
	L.Push(v)
	return 1
}

func firstString(ret []lua.LValue, missing, wrong string) (string, error) {
	if len(ret) == 0 || (missing == "" && ret[0] == lua.LNil) {
		if missing != "" {
			return "", errors.New(missing)
		}
		return "", nil
	}
	s, ok := ret[0].(lua.LString)
	if !ok {
		return "", errors.New(wrong)
	}
	return string(s), nil
}

func (ws *workspace) picture(svg string, w, h int) (Picture, error) {
	ws.ensureFonts()
	img, boxes, err := ui.DrawSVGWidget(strings.NewReader(svg), w, h, ws.thin, ws.bold)
	if err != nil {
		return Picture{}, err
	}
	return Picture{Img: img, Boxes: boxes, SVG: svg}, nil
}

func (ws *workspace) draw(c *Copy, st State) (Picture, error) {
	if ws.loadErr != nil {
		return Picture{}, ws.loadErr
	}
	fn := getFunc(ws.mod, "draw")
	if fn == nil {
		return Picture{}, errors.New("draw is missing")
	}
	ret, err := ws.call(fn, ws.updateCopy(c, st))
	if err != nil {
		return Picture{}, err
	}
	s, err := firstString(ret, "draw returned nothing", "draw must return an SVG text")
	if err != nil {
		return Picture{}, err
	}
	return ws.picture(s, st.W, st.H)
}

func (ws *workspace) width(c *Copy, st State) (int, error) {
	ret, err := ws.invoke("width", c, st, lua.LNumber(st.H), lua.LNumber(st.Most))
	if err != nil {
		return st.H, err
	}
	if len(ret) == 0 || ret[0] == lua.LNil {
		return st.H, nil
	}
	n, ok := ret[0].(lua.LNumber)
	v := float64(n)
	if !ok || math.IsNaN(v) || math.IsInf(v, 0) {
		return st.H, errors.New("width must return a number")
	}
	return int(math.Round(v)), nil
}

func (ws *workspace) invokeErr(name string, c *Copy, st State, args ...lua.LValue) error {
	_, err := ws.invoke(name, c, st, args...)
	return err
}

func (ws *workspace) click(c *Copy, st State, part, button string) error {
	return ws.invokeErr("click", c, st, ws.partValue(part), lua.LString(button))
}

func (ws *workspace) scroll(c *Copy, st State, part string, up bool) error {
	return ws.invokeErr("scroll", c, st, ws.partValue(part), lua.LBool(up))
}

func (ws *workspace) tip(c *Copy, st State, part string) (string, error) {
	ret, err := ws.invoke("tip", c, st, ws.partValue(part))
	if err != nil {
		return "", err
	}
	return firstString(ret, "", "tip must return a text")
}

func truthy(v lua.LValue) bool { return v != lua.LNil && v != lua.LFalse }

func luaString(t *lua.LTable, key string) string {
	s, _ := t.RawGetString(key).(lua.LString)
	return string(s)
}

func luaNumber(t *lua.LTable, key string) (float64, bool) {
	n, ok := t.RawGetString(key).(lua.LNumber)
	return float64(n), ok
}

func (ws *workspace) openMenu(c *Copy, st State) ([]MenuEntry, error) {
	if err := ws.menuOpen(c, st, true); err != nil {
		return nil, err
	}
	return ws.menuEntriesFor(c, st)
}

func (ws *workspace) menuEntriesFor(c *Copy, st State) ([]MenuEntry, error) {
	ret, err := ws.invoke("menu", c, st)
	if err != nil {
		return nil, err
	}
	if len(ret) == 0 || ret[0] == lua.LNil {
		return nil, nil
	}
	tbl, ok := ret[0].(*lua.LTable)
	if !ok {
		return nil, errors.New("menu must return a table")
	}
	var list []MenuEntry
	gen := ws.gen
	script := ws.s
	for i := 1; i <= tbl.Len(); i++ {
		t, ok := tbl.RawGetInt(i).(*lua.LTable)
		if !ok {
			continue
		}
		e := MenuEntry{Label: luaString(t, "label"), Hint: luaString(t, "hint"),
			Marked: truthy(t.RawGetString("marked")), Tone: luaString(t, "tone")}
		if fn := tableFunc(t, "run"); fn != nil {
			e.Run = func() {
				script.enqueue(func(s *Script) {
					cur := s.ws
					if cur == nil || cur.gen != gen {
						return
					}
					if _, err := cur.call(fn); err != nil {
						s.host.failCopy(c, err)
					}
				})
			}
		}
		list = append(list, e)
	}
	return list, nil
}

func (ws *workspace) menuOpen(c *Copy, st State, open bool) error {
	return ws.invokeErr("menu_open", c, st, lua.LBool(open))
}

func (ws *workspace) popupDraw(p *Popup, st State) (Picture, error) {
	if ws.loadErr != nil {
		return Picture{}, ws.loadErr
	}
	if p.copy != nil {
		ws.updateCopy(p.copy, st)
	}
	if p.drawFn == nil {
		return Picture{}, errors.New("the popup has no draw")
	}
	ret, err := ws.call(p.drawFn)
	if err != nil {
		return Picture{}, err
	}
	s, err := firstString(ret, "the popup draw returned nothing", "the popup draw must return an SVG text")
	if err != nil {
		return Picture{}, err
	}
	return ws.picture(s, p.W, p.H)
}

func (ws *workspace) popupCall(p *Popup, st State, fn *luaFunc, args ...lua.LValue) error {
	if p.copy != nil {
		ws.updateCopy(p.copy, st)
	}
	_, err := ws.call(fn, args...)
	return err
}

func (ws *workspace) popupClick(p *Popup, st State, part, button string) error {
	return ws.popupCall(p, st, p.clickFn, ws.partValue(part), lua.LString(button))
}

func (ws *workspace) popupScroll(p *Popup, st State, part string, up bool) error {
	return ws.popupCall(p, st, p.scrollFn, ws.partValue(part), lua.LBool(up))
}

func (ws *workspace) askCheck(a *Ask, text string) (string, error) {
	if ws.loadErr != nil {
		return "", ws.loadErr
	}
	ret, err := ws.call(a.check, lua.LString(text))
	if err != nil {
		return "", err
	}
	if len(ret) == 0 || ret[0] == lua.LNil || ret[0] == lua.LFalse {
		return "", nil
	}
	s, _ := ret[0].(lua.LString)
	return string(s), nil
}

func (ws *workspace) askDone(a *Ask, text string) error {
	if ws.loadErr != nil {
		return ws.loadErr
	}
	_, err := ws.call(a.done, lua.LString(text))
	return err
}

func (ws *workspace) enqueueCallback(fn *luaFunc, args ...lua.LValue) {
	if fn == nil {
		return
	}
	ws.s.enqueue(func(s *Script) {
		if s.ws != ws || ws.ctx.Err() != nil {
			return
		}
		if _, err := ws.call(fn, args...); err != nil {
			s.host.failScript(s, err)
		}
	})
}

// --- the aura table ---

func (ws *workspace) register() {
	L := ws.L
	aura := L.NewTable()
	aura.RawSetString("redraw", L.NewFunction(func(L *lua.LState) int {
		ws.s.RequestRedraw()
		return 0
	}))
	aura.RawSetString("every", L.NewFunction(ws.luaEvery))
	aura.RawSetString("after", L.NewFunction(ws.luaAfter))
	aura.RawSetString("run", L.NewFunction(ws.luaRun))
	aura.RawSetString("start", L.NewFunction(ws.luaStart))
	aura.RawSetString("now", L.NewFunction(func(L *lua.LState) int {
		return push(L, lua.LNumber(float64(time.Now().UnixNano())/1e9))
	}))
	aura.RawSetString("open_menu", L.NewFunction(ws.luaOpenMenu))
	aura.RawSetString("popup", L.NewFunction(ws.luaPopup))
	aura.RawSetString("ask", L.NewFunction(ws.luaAsk))
	aura.RawSetString("text_width", L.NewFunction(ws.luaTextWidth))
	aura.RawSetString("escape", L.NewFunction(func(L *lua.LState) int {
		s := L.CheckString(1)
		r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "'", "&apos;")
		return push(L, lua.LString(r.Replace(s)))
	}))
	aura.RawSetString("quote", L.NewFunction(func(L *lua.LState) int {
		s := L.CheckString(1)
		return push(L, lua.LString("'"+strings.ReplaceAll(s, "'", `'\''`)+"'"))
	}))
	aura.RawSetString("layouts", L.NewFunction(func(L *lua.LState) int {
		names := ws.host.layout().layouts()
		t := L.NewTable()
		for i, n := range names {
			t.RawSetInt(i+1, lua.LString(n))
		}
		return push(L, t)
	}))
	aura.RawSetString("layout", L.NewFunction(func(L *lua.LState) int {
		return push(L, lua.LNumber(ws.host.layout().layout()))
	}))
	aura.RawSetString("set_layout", L.NewFunction(func(L *lua.LState) int {
		n := L.CheckInt(1)
		if err := ws.host.layout().setLayout(n); err != nil {
			L.RaiseError("%v", err)
		}
		return 0
	}))
	aura.RawSetString("on_layout", L.NewFunction(func(L *lua.LState) int {
		fn := L.CheckFunction(1)
		cancel := ws.host.layout().onLayout(func(n int) {
			ws.enqueueCallback(fn, lua.LNumber(n))
		})
		ws.layoutCancels = append(ws.layoutCancels, cancel)
		return push(L, L.NewFunction(func(L *lua.LState) int {
			cancel()
			return 0
		}))
	}))
	L.SetGlobal("aura", aura)
	// io.popen must stop the program at the time limit of a call.
	if ioTable, ok := L.GetGlobal("io").(*lua.LTable); ok {
		ioTable.RawSetString("popen", L.NewFunction(ws.luaPopen))
	}
	// os.date of gopher-lua gives "mon" on every day for %a.
	if osTable, ok := L.GetGlobal("os").(*lua.LTable); ok {
		// Without these two, a widget could wait for ever, or end the whole desktop.
		osTable.RawSetString("execute", L.NewFunction(func(L *lua.LState) int {
			if _, err := ws.shell(L, L.CheckString(1)); err != nil {
				return push(L, lua.LNumber(1))
			}
			return push(L, lua.LNumber(0))
		}))
		osTable.RawSetString("exit", L.NewFunction(func(L *lua.LState) int {
			L.RaiseError("a widget cannot end Aura")
			return 0
		}))
		date := osTable.RawGetString("date")
		osTable.RawSetString("date", L.NewFunction(func(L *lua.LState) int {
			call := func(format string) lua.LValue {
				n := 1
				at := L.Get(2) // the time, if there is one
				L.Push(date)
				L.Push(lua.LString(format))
				if at != lua.LNil {
					L.Push(at)
					n = 2
				}
				L.Call(n, 1)
				v := L.Get(-1)
				L.Pop(1)
				return v
			}
			format := L.OptString(1, "%c")
			if strings.Contains(format, "%a") {
				utc := ""
				if strings.HasPrefix(format, "!") {
					utc = "!"
				}
				day := call(utc + "%A").String()[:3]
				format = strings.NewReplacer("%%", "%%", "%a", day).Replace(format)
			}
			L.Push(call(format))
			return 1
		}))
	}
}

func (ws *workspace) luaEvery(L *lua.LState) int {
	sec := float64(L.CheckNumber(1))
	fn := L.CheckFunction(2)
	interval := max(time.Duration(sec*float64(time.Second)), 20*time.Millisecond)
	go func() {
		hidden := false
		for {
			if ws.s.visible() && hidden {
				hidden = false
				ws.enqueueCallback(fn) // what it shows may be old
			}
			if !ws.s.visible() {
				hidden = true
				select {
				case <-ws.ctx.Done():
					return
				case <-ws.s.visWait():
					continue
				}
			}
			timer := time.NewTimer(interval)
			select {
			case <-ws.ctx.Done():
				timer.Stop()
				return
			case <-ws.s.visWait():
				timer.Stop()
				continue
			case <-timer.C:
				if ws.s.visible() {
					ws.enqueueCallback(fn)
				}
			}
		}
	}()
	return 0
}

func (ws *workspace) luaAfter(L *lua.LState) int {
	sec := max(float64(L.CheckNumber(1)), 0)
	fn := L.CheckFunction(2)
	timer := time.AfterFunc(time.Duration(sec*float64(time.Second)), func() {
		if ws.ctx.Err() == nil {
			ws.enqueueCallback(fn)
		}
	})
	return push(L, L.NewFunction(func(*lua.LState) int {
		timer.Stop()
		return 0
	}))
}

func shellCommand(ctx context.Context, command string) *exec.Cmd {
	c := exec.CommandContext(ctx, "/bin/sh", "-c", command)
	// Debian has wpa_cli and others in folders that are not in the PATH of a user.
	c.Env = append(os.Environ(), "PATH="+os.Getenv("PATH")+":/usr/local/sbin:/usr/sbin:/sbin")
	c.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	c.Cancel = func() error {
		if c.Process != nil {
			return syscall.Kill(-c.Process.Pid, syscall.SIGTERM)
		}
		return nil
	}
	c.WaitDelay = time.Second
	return c
}

func (ws *workspace) luaRun(L *lua.LState) int {
	command := L.CheckString(1)
	fn := L.CheckFunction(2)
	input := L.OptString(3, "")
	go func() {
		ctx, cancel := context.WithTimeout(ws.ctx, 30*time.Second)
		defer cancel()
		c := shellCommand(ctx, command)
		if input != "" {
			c.Stdin = strings.NewReader(input)
		}
		out, err := c.CombinedOutput()
		if ctx.Err() == context.DeadlineExceeded {
			err = errors.New("the command did not finish in 30 seconds")
		}
		text := string(out)
		if err != nil && strings.TrimSpace(text) == "" {
			text = err.Error()
		}
		if ws.ctx.Err() != nil {
			return
		}
		ws.enqueueCallback(fn, lua.LString(text), lua.LBool(err == nil))
	}()
	return 0
}

type started struct {
	mu     sync.Mutex
	stdin  io.WriteCloser
	cancel context.CancelFunc
}

func (s *started) write(text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stdin == nil {
		return errors.New("the program has ended")
	}
	_, err := io.WriteString(s.stdin, text)
	return err
}

func (s *started) stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil {
		s.cancel()
	}
}

func (ws *workspace) luaStart(L *lua.LState) int {
	command := L.CheckString(1)
	fn := L.CheckFunction(2)
	procCtx, procCancel := context.WithCancel(ws.ctx)
	c := shellCommand(procCtx, command)
	stdin, err := c.StdinPipe()
	pr, pw := io.Pipe()
	c.Stdout, c.Stderr = pw, pw
	if err == nil {
		err = c.Start()
	}
	if err != nil {
		pw.Close()
		pr.Close()
		procCancel()
		ws.enqueueCallback(fn, lua.LNil)
		return push(L, ws.startObject(nil, procCancel))
	}
	h := &started{stdin: stdin, cancel: procCancel}
	go func() {
		scanner := bufio.NewScanner(pr)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		done := make(chan struct{})
		go func() {
			_ = c.Wait()
			pw.Close()
			close(done)
		}()
		for scanner.Scan() {
			if ws.ctx.Err() != nil {
				break
			}
			ws.enqueueCallback(fn, lua.LString(strings.TrimRight(scanner.Text(), "\r")))
		}
		<-done
		pr.Close()
		h.mu.Lock()
		h.stdin = nil
		h.mu.Unlock()
		if ws.ctx.Err() == nil {
			ws.enqueueCallback(fn, lua.LNil)
		}
	}()
	return push(L, ws.startObject(h, procCancel))
}

func (ws *workspace) startObject(h *started, cancel context.CancelFunc) *lua.LTable {
	L := ws.L
	t := L.NewTable()
	t.RawSetString("write", L.NewFunction(func(L *lua.LState) int {
		if h == nil {
			return push(L, lua.LFalse)
		}
		if err := h.write(L.CheckString(2)); err != nil {
			L.Push(lua.LNil)
			L.Push(lua.LString(err.Error()))
			return 2
		}
		return push(L, lua.LTrue)
	}))
	t.RawSetString("stop", L.NewFunction(func(*lua.LState) int {
		if h != nil {
			h.stop()
		} else {
			cancel()
		}
		return 0
	}))
	return t
}

func (ws *workspace) luaOpenMenu(L *lua.LState) int {
	if c := ws.copyRev[L.CheckTable(1)]; c != nil {
		c.bar.Post(func() { c.bar.OpenWidgetMenu(c) })
	}
	return 0
}

func (ws *workspace) luaPopup(L *lua.LState) int {
	ct := L.CheckTable(1)
	pt := L.CheckTable(2)
	c := ws.copyRev[ct]
	if c == nil {
		return 0
	}
	w, okW := luaNumber(pt, "w")
	h, okH := luaNumber(pt, "h")
	if !okW || !okH || w < 1 || h < 1 {
		L.RaiseError("popup needs w and h")
	}
	if w > 4096 || h > 4096 {
		L.RaiseError("the popup is too large")
	}
	p := &Popup{W: int(math.Round(w)), H: int(math.Round(h)), script: ws.s, copy: c, gen: ws.gen,
		drawFn: tableFunc(pt, "draw"), clickFn: tableFunc(pt, "click"), scrollFn: tableFunc(pt, "scroll")}
	if p.drawFn == nil {
		L.RaiseError("popup needs draw")
	}
	c.bar.Post(func() { c.bar.OpenPopup(c, p) })
	return 0
}

func (ws *workspace) luaAsk(L *lua.LState) int {
	ct := L.CheckTable(1)
	qt := L.CheckTable(2)
	c := ws.copyRev[ct]
	if c == nil {
		return 0
	}
	a := &Ask{Title: luaString(qt, "title"), Action: luaString(qt, "action"),
		Secret: truthy(qt.RawGetString("secret")), script: ws.s, copy: c, gen: ws.gen,
		check: tableFunc(qt, "check"), done: tableFunc(qt, "done")}
	if n, ok := luaNumber(qt, "max"); ok && n > 0 {
		a.Max = int(n)
	}
	c.bar.Post(func() { c.bar.OpenAsk(c, a) })
	return 0
}

func (ws *workspace) luaTextWidth(L *lua.LState) int {
	text, size := L.CheckString(1), L.CheckInt(2)
	ws.ensureFonts()
	f := ws.thin
	if L.GetTop() >= 3 && truthy(L.Get(3)) {
		f = ws.bold
	}
	return push(L, lua.LNumber(f.Width(text, size)))
}

func readLine(br *bufio.Reader) (string, bool) {
	line, err := br.ReadString('\n')
	if err != nil && line == "" {
		return "", false
	}
	return strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r"), true
}

// luaPopen is io.popen with a limit: a program that does not end is stopped.
// shell runs a command while the widget waits, and stops it at the time limit of a call.
func (ws *workspace) shell(L *lua.LState, command string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ws.ctx, 5*time.Second)
	defer cancel()
	out, err := shellCommand(ctx, command).CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		L.RaiseError("the command did not finish in 5 seconds")
	}
	return out, err
}

func (ws *workspace) luaPopen(L *lua.LState) int {
	out, err := ws.shell(L, L.CheckString(1))
	if err != nil && len(out) == 0 {
		out = []byte(err.Error())
	}
	br := bufio.NewReader(bytes.NewReader(out))
	t := L.NewTable()
	t.RawSetString("read", L.NewFunction(func(L *lua.LState) int {
		// read format from arg 1 if the method is called with self
		arg := 1
		if L.GetTop() >= 1 && L.Get(1).Type() == lua.LTTable {
			arg = 2
		}
		format := "*l"
		if L.GetTop() >= arg {
			format = L.ToString(arg)
		}
		switch format {
		case "*a", "*all":
			b, _ := io.ReadAll(br)
			return push(L, lua.LString(string(b)))
		case "*n", "*number":
			rest, _ := io.ReadAll(br)
			f := strings.Fields(string(rest))
			if len(f) > 0 {
				if n, err := strconv.ParseFloat(f[0], 64); err == nil {
					return push(L, lua.LNumber(n))
				}
			}
			return push(L, lua.LNil)
		default:
			if n, err := strconv.Atoi(format); err == nil {
				buf := make([]byte, max(0, n))
				k, _ := br.Read(buf)
				if k == 0 && n > 0 {
					return push(L, lua.LNil)
				}
				return push(L, lua.LString(string(buf[:k])))
			}
			line, ok := readLine(br)
			if !ok {
				return push(L, lua.LNil)
			}
			return push(L, lua.LString(line))
		}
	}))
	t.RawSetString("close", L.NewFunction(func(L *lua.LState) int {
		return push(L, lua.LTrue)
	}))
	t.RawSetString("lines", L.NewFunction(func(L *lua.LState) int {
		return push(L, L.NewFunction(func(L *lua.LState) int {
			line, ok := readLine(br)
			if !ok {
				return push(L, lua.LNil)
			}
			return push(L, lua.LString(line))
		}))
	}))
	return push(L, t)
}
