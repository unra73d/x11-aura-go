package settings

import (
	"errors"
	"os"
	"slices"
	"strconv"
	"testing"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"github.com/unra73d/x11-aura-go/internal/ui"
)

func pointerDevicesForTest() []pointerDevice {
	return []pointerDevice{
		{touchpad: false, speed: 0.25, hasSpeed: true, speedDefault: 0, hasSpeedDefault: true, props: map[string]pointerBool{
			ui.PropNaturalScrolling: {value: true, has: true, def: false, hasDefault: true},
			ui.PropLeftHanded:       {value: false, has: true, def: false, hasDefault: true},
		}},
		{touchpad: true, speed: -0.25, hasSpeed: true, speedDefault: 0, hasSpeedDefault: true, props: map[string]pointerBool{
			ui.PropTapping:            {value: true, has: true, def: true, hasDefault: true},
			ui.PropNaturalScrolling:   {value: false, has: true, def: true, hasDefault: true},
			ui.PropDisableWhileTyping: {value: false, has: true, def: false, hasDefault: true},
		}},
	}
}

func TestMain(m *testing.M) {
	// Tests here see these pointers, never the devices of this computer.
	detectPointers = func(*ui.X) ([]pointerDevice, error) { return pointerDevicesForTest(), nil }
	os.Exit(m.Run())
}

func stubPointers(t *testing.T, devices []pointerDevice, err error) {
	t.Helper()
	old := detectPointers
	detectPointers = func(*ui.X) ([]pointerDevice, error) { return devices, err }
	t.Cleanup(func() { detectPointers = old })
}

func findOption(t *testing.T, options []option, key string) *option {
	t.Helper()
	for i := range options {
		if options[i].key == key {
			return &options[i]
		}
	}
	t.Fatalf("no option with key %s in %+v", key, options)
	return nil
}

func rowsOf(options []option) (rows []string) {
	for _, o := range options {
		if o.kind == heading {
			rows = append(rows, "heading:"+o.label)
		} else {
			rows = append(rows, o.key)
		}
	}
	return rows
}

func TestPointerOptions(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	stubPointers(t, pointerDevicesForTest(), nil)
	options := pointerOptions(&trial{})
	wantRows := []string{"heading:Mouse", "mouse_speed", "mouse_natural_scroll", "mouse_left_handed",
		"heading:Touchpad", "touchpad_speed", "touchpad_tap", "touchpad_natural_scroll", "touchpad_typing_off"}
	if got := rowsOf(options); !slices.Equal(got, wantRows) {
		t.Fatalf("rows are %v, want %v", got, wantRows)
	}
	if options[0].help != "" || options[4].help != "" {
		t.Errorf("headings say %q and %q", options[0].help, options[4].help)
	}
	for key, want := range map[string]string{
		"mouse_speed": "25", "mouse_natural_scroll": "true", "mouse_left_handed": "false",
		"touchpad_speed": "-25", "touchpad_tap": "true", "touchpad_natural_scroll": "false", "touchpad_typing_off": "false",
	} {
		o := findOption(t, options, key)
		if got := o.get(); got != want {
			t.Errorf("%s shows %q, want the device state %q", key, got, want)
		}
	}
	for key, want := range map[string]string{
		"mouse_speed": "0", "mouse_natural_scroll": "false", "mouse_left_handed": "false",
		"touchpad_speed": "0", "touchpad_tap": "true", "touchpad_natural_scroll": "true", "touchpad_typing_off": "false",
	} {
		if got := findOption(t, options, key).value; got != want {
			t.Errorf("%s resets to %q, want %q", key, got, want)
		}
	}
	if findOption(t, options, "mouse_natural_scroll").changed() != true ||
		findOption(t, options, "mouse_left_handed").changed() != false ||
		findOption(t, options, "touchpad_natural_scroll").changed() != true ||
		findOption(t, options, "touchpad_tap").changed() != false {
		t.Error("changed does not follow the default of the device")
	}
}

func TestPointerOptionsFileAndReset(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	stubPointers(t, pointerDevicesForTest(), nil)
	write(t, "session", "mouse_speed = 40\nmouse_natural_scroll = false\ntouchpad_tap = bogus\n")
	options := pointerOptions(&trial{})
	if got := findOption(t, options, "mouse_speed").get(); got != "40" {
		t.Errorf("mouse speed shows %q", got)
	}
	if got := findOption(t, options, "mouse_natural_scroll").get(); got != "false" {
		t.Errorf("natural scrolling shows %q", got)
	}
	if got := findOption(t, options, "touchpad_tap").get(); got != "true" { // bad line is ignored, as the session does
		t.Errorf("bad value shows %q", got)
	}
	o := findOption(t, options, "mouse_speed")
	if !o.changed() || o.value != "0" {
		t.Fatalf("speed reset is %q, changed %v", o.value, o.changed())
	}
	if err := o.set(o.value); err != nil {
		t.Fatal(err)
	}
	f, err := conf.Open(conf.Path("session"))
	if err != nil || f.Get("mouse_speed", "") != "0" || f.Get("mouse_natural_scroll", "") != "false" {
		t.Fatalf("reset wrote %q and kept %q (%v)", f.Get("mouse_speed", ""), f.Get("mouse_natural_scroll", ""), err)
	}
}

func TestPointerOptionsMissing(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	mouse := []pointerDevice{{props: map[string]pointerBool{
		ui.PropLeftHanded: {value: true, has: true},
	}}}
	stubPointers(t, mouse, nil)
	options := pointerOptions(&trial{})
	if got := rowsOf(options); !slices.Equal(got, []string{"heading:Mouse", "mouse_left_handed", "heading:Touchpad"}) {
		t.Fatalf("rows are %v", got)
	}
	if options[0].help != "" || options[2].help != "Not found" {
		t.Errorf("headings say %q and %q", options[0].help, options[2].help)
	}
	o := findOption(t, options, "mouse_left_handed")
	if o.get() != "true" || o.value != "false" || !o.changed() {
		t.Errorf("without Default: current %q, reset %q, changed %v", o.get(), o.value, o.changed())
	}

	stubPointers(t, []pointerDevice{{touchpad: true}}, nil)
	options = pointerOptions(&trial{})
	if got := rowsOf(options); !slices.Equal(got, []string{"heading:Mouse", "heading:Touchpad"}) {
		t.Fatalf("touchpad without properties: rows are %v", got)
	}
	if options[0].help != "Not found" || options[1].help != "" {
		t.Errorf("headings say %q and %q", options[0].help, options[1].help)
	}

	stubPointers(t, nil, nil)
	assertNoPointers(t, pointerOptions(&trial{}))

	stubPointers(t, nil, errors.New("no X"))
	assertNoPointers(t, pointerOptions(&trial{}))
}

func assertNoPointers(t *testing.T, options []option) {
	t.Helper()
	if got := rowsOf(options); !slices.Equal(got, []string{"heading:Mouse", "heading:Touchpad"}) {
		t.Fatalf("rows are %v", got)
	}
	if options[0].help != "Not found" || options[1].help != "Not found" {
		t.Errorf("headings say %q and %q", options[0].help, options[1].help)
	}
}

type fakePointerAPI struct {
	list     []ui.Pointer
	listErr  error
	speed    map[byte]float32
	defSpeed map[byte]float32
	bools    map[string]bool
	defBools map[string]bool
}

func (f *fakePointerAPI) Pointers() ([]ui.Pointer, error) { return f.list, f.listErr }
func (f *fakePointerAPI) Speed(dev byte) (float32, bool, error) {
	v, ok := f.speed[dev]
	return v, ok, nil
}
func (f *fakePointerAPI) SpeedDefault(dev byte) (float32, bool, error) {
	v, ok := f.defSpeed[dev]
	return v, ok, nil
}
func (f *fakePointerAPI) Bool(dev byte, property string) (bool, bool, error) {
	v, ok := f.bools[strconv.Itoa(int(dev))+" "+property]
	return v, ok, nil
}

func TestReadPointers(t *testing.T) {
	api := &fakePointerAPI{
		list:     []ui.Pointer{{ID: 4}, {ID: 5, Touchpad: true}},
		speed:    map[byte]float32{4: 0.5, 5: -0.5},
		defSpeed: map[byte]float32{4: 0},
		bools: map[string]bool{
			"4 " + ui.PropNaturalScrolling: true,
			"5 " + ui.PropTapping:          true,
		},
	}
	devices, err := readPointers(api)
	if err != nil || len(devices) != 2 {
		t.Fatal(devices, err)
	}
	if devices[0].touchpad || !devices[0].hasSpeed || devices[0].speed != 0.5 || !devices[0].hasSpeedDefault || devices[0].speedDefault != 0 {
		t.Errorf("mouse is %+v", devices[0])
	}
	if b := devices[0].props[ui.PropNaturalScrolling]; !b.has || !b.value || b.hasDefault {
		t.Errorf("mouse natural scrolling is %+v", b)
	}
	if _, ok := devices[0].props[ui.PropLeftHanded]; ok {
		t.Error("a property that is not there was kept")
	}
	if !devices[1].touchpad || !devices[1].props[ui.PropTapping].has || devices[1].hasSpeedDefault {
		t.Errorf("touchpad is %+v", devices[1])
	}
	api.listErr = errors.New("gone")
	if _, err := readPointers(api); err == nil {
		t.Error("the error of Pointers was lost")
	}
}

func TestEntriesRemoteAndEachWithPointers(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	stubPointers(t, pointerDevicesForTest(), nil)
	entries := Entries()
	words := map[string][]string{}
	for _, e := range entries {
		if e.Page == "Mouse and touchpad" {
			words[e.Label] = e.Words
		}
	}
	for _, label := range []string{"Mouse speed", "Touchpad speed", "Natural scrolling", "Left-handed", "Tap to click", "Disable while typing"} {
		if _, ok := words[label]; !ok {
			t.Errorf("launcher has no entry %q", label)
		}
	}
	for _, w := range [][]string{
		words["Natural scrolling"], words["Left-handed"], words["Tap to click"], words["Disable while typing"],
	} {
		if len(w) < 2 {
			t.Errorf("missing search words: %v", w)
		}
	}

	remote := map[string]Setting{}
	for _, s := range Remote(false) {
		remote[s.ID] = s
	}
	for id, typ := range map[string]string{
		"session.mouse_natural_scroll":    "bool",
		"session.mouse_left_handed":       "bool",
		"session.touchpad_tap":            "bool",
		"session.touchpad_natural_scroll": "bool",
		"session.touchpad_typing_off":     "bool",
		"session.mouse_speed":             "number",
		"session.touchpad_speed":          "number",
	} {
		s, ok := remote[id]
		if !ok || s.Type != typ || !s.Full || s.Value != nil {
			t.Errorf("%s for a basic program is %+v (found %v)", id, s, ok)
		}
	}
	if err := SetRemote("session.touchpad_tap", []string{"false"}, true); err != nil {
		t.Fatal(err)
	}
	if err := SetRemote("session.touchpad_tap", []string{"maybe"}, true); err == nil {
		t.Error("a toggle took maybe")
	}
	f, err := conf.Open(conf.Path("session"))
	if err != nil || f.Get("touchpad_tap", "") != "false" {
		t.Fatalf("touchpad_tap is %q (%v)", f.Get("touchpad_tap", ""), err)
	}

	seen := map[string]string{}
	Each("session", func(k, v string, low, high int) {
		seen[k] = v
		if low == -100 && high == 100 && k != "mouse_speed" && k != "touchpad_speed" {
			t.Errorf("%s has the range of a speed", k)
		}
	})
	for k, v := range map[string]string{
		"mouse_natural_scroll": "false", "mouse_left_handed": "false", "touchpad_tap": "true",
		"touchpad_natural_scroll": "true", "touchpad_typing_off": "false", "mouse_speed": "0", "touchpad_speed": "0",
	} {
		if seen[k] != v {
			t.Errorf("Each gives %s = %q, want %q", k, seen[k], v)
		}
	}
}
