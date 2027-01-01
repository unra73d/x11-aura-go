package mcp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
	"github.com/unra73d/x11-aura-go/internal/pix"
	"github.com/unra73d/x11-aura-go/internal/screens"
	"github.com/unra73d/x11-aura-go/internal/session"
	"github.com/unra73d/x11-aura-go/internal/shot"
	"github.com/unra73d/x11-aura-go/internal/typist"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

// withX connects for one call: nothing is kept that could go stale or fill up with events.
func withX(run func(x *ui.X) (any, error)) (any, error) {
	x, err := ui.Open()
	if err != nil {
		return nil, fmt.Errorf("no screen to work with: %w", err)
	}
	defer x.Conn.Close()
	v, err := run(x)
	x.Sync()
	return v, err
}

// unlocked keeps an agent from the screen when the user is away: typing would try passwords.
func unlocked() error {
	if session.Locked() {
		return errors.New("the screen is locked")
	}
	return nil
}

type window struct {
	ID      uint32 `json:"id"`
	Title   string `json:"title"`
	Program string `json:"program"`
	Desktop int    `json:"desktop"` // 1 is the first, 0 is all of them
	Active  bool   `json:"active,omitempty"`
	X       int    `json:"x"`
	Y       int    `json:"y"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
}

func clients(x *ui.X) (list []xproto.Window) {
	for _, v := range x.Prop32(x.Root, "_NET_CLIENT_LIST") {
		if w := xproto.Window(v); !x.Skip(w) {
			list = append(list, w)
		}
	}
	return list
}

func first(x *ui.X, w xproto.Window, name string) uint32 {
	if v := x.Prop32(w, name); len(v) > 0 {
		return v[0]
	}
	return 0
}

func describe(x *ui.X, w xproto.Window) window {
	_, class := x.Class(w)
	r := shot.WindowArea(x, w)
	desktop := 0
	if v := x.Prop32(w, "_NET_WM_DESKTOP"); len(v) > 0 && v[0] != 0xffffffff {
		desktop = int(v[0]) + 1
	}
	return window{uint32(w), x.Title(w), class, desktop, uint32(w) == first(x, x.Root, "_NET_ACTIVE_WINDOW"),
		r.Min.X, r.Min.Y, r.Dx(), r.Dy()}
}

// known gives the window of a number, if it is one that the user can see in the dock.
func known(x *ui.X, id int) (xproto.Window, error) {
	if w := xproto.Window(id); slices.Contains(clients(x), w) {
		return w, nil
	}
	return 0, errors.New("there is no such window; see windows_list")
}

const (
	remove = 0
	add    = 1
	pager  = 2 // the message comes from a tool of the user, so the window manager obeys
)

func state(x *ui.X, w xproto.Window, action uint32, names ...string) {
	var second uint32
	if len(names) > 1 {
		second = uint32(x.Atom(names[1]))
	}
	x.Ask(w, "_NET_WM_STATE", action, uint32(x.Atom(names[0])), second, pager)
}

func windowAct(_ context.Context, a args) (any, error) {
	return withX(func(x *ui.X) (any, error) {
		w, err := known(x, a.num("id"))
		if err != nil {
			return nil, err
		}
		switch a.text("action") {
		case "focus":
			x.Ask(w, "_NET_ACTIVE_WINDOW", pager)
		case "minimize":
			x.Ask(w, "WM_CHANGE_STATE", 3)
		case "maximize":
			state(x, w, add, "_NET_WM_STATE_MAXIMIZED_VERT", "_NET_WM_STATE_MAXIMIZED_HORZ")
		case "fullscreen":
			state(x, w, add, "_NET_WM_STATE_FULLSCREEN")
		case "restore":
			state(x, w, remove, "_NET_WM_STATE_FULLSCREEN")
			state(x, w, remove, "_NET_WM_STATE_MAXIMIZED_VERT", "_NET_WM_STATE_MAXIMIZED_HORZ")
		case "move":
			flags, values := uint32(pager<<12), [4]uint32{}
			for i, name := range []string{"x", "y", "width", "height"} {
				if a.has(name) {
					flags |= 1 << (8 + i)
					values[i] = uint32(int32(a.num(name)))
				}
			}
			x.Ask(w, "_NET_MOVERESIZE_WINDOW", flags, values[0], values[1], values[2], values[3])
		case "to_desktop":
			if !a.has("desktop") {
				return nil, errors.New("desktop is needed")
			}
			x.Ask(w, "_NET_WM_DESKTOP", uint32(a.num("desktop")-1), pager)
		}
		return nil, nil
	})
}

const maxPicture = 1920

func screenshot(_ context.Context, a args) (any, error) {
	if err := unlocked(); err != nil {
		return nil, err
	}
	return withX(func(x *ui.X) (any, error) {
		var w xproto.Window
		if a.has("window") {
			var err error
			if w, err = known(x, a.num("window")); err != nil {
				return nil, err
			}
			x.Ask(w, "_NET_ACTIVE_WINDOW", pager) // a covered window would give the pixels of another
			x.Sync()
			time.Sleep(300 * time.Millisecond)
		}
		img, err := shot.Picture(x, w)
		if err != nil {
			return nil, err
		}
		r, scale := img.Rect, 1.0
		if r.Dx() > maxPicture {
			scale = float64(r.Dx()) / maxPicture
			small := image.NewRGBA(image.Rect(0, 0, maxPicture, int(float64(r.Dy())/scale)))
			pix.Scale(small, small.Rect, img, r, false)
			img = small
		}
		var b bytes.Buffer
		if err := (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&b, img); err != nil {
			return nil, err
		}
		note := fmt.Sprintf("Screen coordinates are picture coordinates times %.4f, plus %d, %d.", scale, r.Min.X, r.Min.Y)
		return picture{b.Bytes(), note}, nil
	})
}

var buttons = map[string]byte{"left": 1, "middle": 2, "right": 3}
var wheel = map[string]byte{"up": 4, "down": 5, "left": 6, "right": 7}

func mouse(_ context.Context, a args) (any, error) {
	if err := unlocked(); err != nil {
		return nil, err
	}
	return withX(func(x *ui.X) (any, error) {
		if err := ui.Extension(x.Conn, "XTEST"); err != nil {
			return nil, err
		}
		fake := func(typ, detail byte, px, py int) {
			xtest.FakeInput(x.Conn, typ, detail, 0, x.Root, int16(px), int16(py), 0)
		}
		if a.has("x") != a.has("y") {
			return nil, errors.New("give both x and y")
		}
		if a.has("x") {
			fake(xproto.MotionNotify, 0, a.num("x"), a.num("y"))
		}
		button := buttons["left"]
		if a.has("button") {
			button = buttons[a.text("button")]
		}
		press := func(b byte) { fake(xproto.ButtonPress, b, 0, 0); fake(xproto.ButtonRelease, b, 0, 0) }
		switch a.text("action") {
		case "click":
			press(button)
		case "double_click":
			press(button)
			press(button)
		case "drag":
			if !a.has("x") || !a.has("to_x") || !a.has("to_y") {
				return nil, errors.New("a drag goes from x, y to to_x, to_y")
			}
			fake(xproto.ButtonPress, button, 0, 0)
			defer fake(xproto.ButtonRelease, button, 0, 0)
			for i := 1; i <= 10; i++ { // programs see a drag only when the pointer travels
				fake(xproto.MotionNotify, 0, a.num("x")+(a.num("to_x")-a.num("x"))*i/10, a.num("y")+(a.num("to_y")-a.num("y"))*i/10)
				x.Sync()
				time.Sleep(10 * time.Millisecond)
			}
		case "scroll":
			b, ok := wheel[a.text("direction")]
			if !ok {
				return nil, errors.New("direction is needed")
			}
			steps := 3
			if a.has("steps") {
				steps = a.num("steps")
			}
			for range steps {
				press(b)
			}
		}
		return nil, nil
	})
}

// keyboard runs with a keyboard that types through XTEST.
func keyboard(run func(x *ui.X, k *typist.Keys) error) (any, error) {
	if err := unlocked(); err != nil {
		return nil, err
	}
	return withX(func(x *ui.X) (any, error) {
		k, err := typist.New(x.Conn)
		if err != nil {
			return nil, err
		}
		const coreKeyboard = 3
		if err := k.ShareLayouts(coreKeyboard); err != nil {
			return nil, err
		}
		return nil, run(x, k)
	})
}

var modifierSyms = map[string]uint32{"ctrl": 0xffe3, "shift": 0xffe1, "alt": 0xffe9, "super": 0xffeb}

// combination reads keys such as ctrl+shift+t, a single letter or enter.
func combination(s string) (mods []uint32, key uint32, err error) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(s)), "+")
	for _, p := range parts[:len(parts)-1] {
		m, ok := modifierSyms[p]
		if !ok {
			return nil, 0, fmt.Errorf("unknown modifier %q: use ctrl, shift, alt or super", p)
		}
		mods = append(mods, m)
	}
	last := parts[len(parts)-1]
	if m, ok := modifierSyms[last]; ok {
		return mods, m, nil
	}
	_, key, err = ui.ParseHotkey("ctrl+" + last) // with a modifier it takes any key that has a name
	return mods, key, err
}

func pressKeys(_ context.Context, a args) (any, error) {
	mods, key, err := combination(a.text("keys"))
	if err != nil {
		return nil, err
	}
	return keyboard(func(x *ui.X, k *typist.Keys) error {
		var codes []xproto.Keycode
		for _, sym := range append(mods, key) {
			c := x.Code(sym)
			if c == 0 {
				return fmt.Errorf("the keyboard has no key for %s", a.text("keys"))
			}
			codes = append(codes, c)
		}
		for _, c := range codes {
			k.Fake(xproto.KeyPress, c)
			defer k.Fake(xproto.KeyRelease, c)
		}
		return nil
	})
}

func windowArgs() []arg {
	return []arg{{name: "id", kind: "integer", help: "as windows_list gives it", required: true}}
}

func screenTools() []tool {
	return []tool{
		{name: "windows_list", basic: true, reads: true, help: "The open windows",
			run: func(context.Context, args) (any, error) {
				return withX(func(x *ui.X) (any, error) {
					list := []window{}
					for _, w := range clients(x) {
						list = append(list, describe(x, w))
					}
					return list, nil
				})
			}},
		{name: "window", basic: true, group: groupScreen, help: "Do something with a window",
			args: append(windowArgs(), arg{name: "action", kind: "string", required: true,
				enum: []string{"focus", "minimize", "maximize", "fullscreen", "restore", "move", "to_desktop"}},
				arg{name: "x", kind: "integer"}, arg{name: "y", kind: "integer"}, arg{name: "width", kind: "integer", low: 1, high: 32000},
				arg{name: "height", kind: "integer", low: 1, high: 32000}, arg{name: "desktop", kind: "integer", low: 1, high: 16}),
			run: windowAct},
		{name: "window_close", group: groupScreen, help: "Close a window. The program can ask about unsaved work", args: windowArgs(),
			run: func(_ context.Context, a args) (any, error) {
				return withX(func(x *ui.X) (any, error) {
					w, err := known(x, a.num("id"))
					if err == nil {
						x.Ask(w, "_NET_CLOSE_WINDOW", 0, pager)
					}
					return nil, err
				})
			}},
		{name: "desktop_switch", basic: true, group: groupScreen, help: "Go to another desktop",
			args: []arg{{name: "desktop", kind: "integer", low: 1, high: 16, required: true}},
			run: func(_ context.Context, a args) (any, error) {
				return withX(func(x *ui.X) (any, error) {
					if n := a.num("desktop"); uint32(n) <= first(x, x.Root, "_NET_NUMBER_OF_DESKTOPS") {
						x.Ask(x.Root, "_NET_CURRENT_DESKTOP", uint32(n-1))
						return nil, nil
					}
					return nil, errors.New("there are not so many desktops")
				})
			}},
		{name: "keyboard_layout", basic: true, group: groupScreen, help: "Switch to one of the keyboard layouts",
			args: []arg{{name: "layout", kind: "string", help: "such as us or ua, as status gives it", required: true}},
			run: func(_ context.Context, a args) (any, error) {
				return withX(func(x *ui.X) (any, error) {
					i := slices.Index(x.Layouts(), a.text("layout"))
					if i < 0 {
						return nil, errors.New("the layouts are " + strings.Join(x.Layouts(), ", "))
					}
					k, err := ui.NewXkb(x.Conn)
					if err == nil {
						k.Lock(i)
					}
					return nil, err
				})
			}},
		{name: "screenshot", reads: true, group: groupScreen, help: "Take a picture of the screen or of one window",
			args: []arg{{name: "window", kind: "integer", help: "a window to take, as windows_list gives it"}},
			run:  screenshot},
		{name: "mouse", group: groupScreen, help: "Move the pointer, click, drag or scroll, in screen coordinates",
			args: []arg{{name: "action", kind: "string", enum: []string{"move", "click", "double_click", "drag", "scroll"}, required: true},
				{name: "x", kind: "integer"}, {name: "y", kind: "integer"}, {name: "to_x", kind: "integer"}, {name: "to_y", kind: "integer"},
				{name: "button", kind: "string", enum: []string{"left", "middle", "right"}},
				{name: "direction", kind: "string", enum: []string{"up", "down", "left", "right"}},
				{name: "steps", kind: "integer", low: 1, high: 50}},
			run: mouse},
		{name: "type_text", group: groupScreen, help: "Type a text into the focused window",
			args: []arg{{name: "text", kind: "string", required: true}},
			run: func(_ context.Context, a args) (any, error) {
				text := a.text("text")
				if len(text) > 4000 {
					return nil, errors.New("the text is too long: " + strconv.Itoa(len(text)))
				}
				return keyboard(func(_ *ui.X, k *typist.Keys) error { return k.Type(0, text) })
			}},
		{name: "press_keys", group: groupScreen, help: "Press a key or a combination, such as enter or ctrl+shift+t",
			args: []arg{{name: "keys", kind: "string", required: true}},
			run:  pressKeys},
	}
}

// screenStatus adds what only the X server knows.
func screenStatus(out map[string]any) {
	withX(func(x *ui.X) (any, error) {
		out["layouts"] = x.Layouts()
		if k, err := ui.NewXkb(x.Conn); err == nil && len(x.Layouts()) > 0 {
			out["layout"] = x.Layouts()[min(k.Group(), len(x.Layouts())-1)]
		}
		out["desktop"] = first(x, x.Root, "_NET_CURRENT_DESKTOP") + 1
		out["desktops"] = first(x, x.Root, "_NET_NUMBER_OF_DESKTOPS")
		if list, _, err := screens.Read(x); err == nil {
			var monitors []map[string]any
			for _, o := range list {
				if o.On {
					r := o.Area()
					monitors = append(monitors, map[string]any{"name": o.Name, "x": r.Min.X, "y": r.Min.Y,
						"width": r.Dx(), "height": r.Dy(), "primary": o.Primary})
				}
			}
			out["monitors"] = monitors
		}
		return nil, nil
	})
}
