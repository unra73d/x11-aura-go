package screens

import (
	"image"
	"testing"

	"github.com/jezek/xgb/randr"
)

func two() []*Output {
	big, small := Mode{1, 2560, 1440, 59.95}, Mode{2, 1920, 1080, 60}
	return []*Output{
		{Name: "eDP-1", key: "eDP-1:aa", Modes: []Mode{small}, Mode: small, On: true, Primary: true, crtcs: []randr.Crtc{1, 2}},
		{Name: "HDMI-1", key: "HDMI-1:bb", Modes: []Mode{big, small}, Mode: big, crtcs: []randr.Crtc{1}},
	}
}

func TestSaved(t *testing.T) {
	a := two()
	a[1].On, a[1].At, a[1].Turn, a[1].Primary, a[0].Primary = true, image.Pt(1920, 0), 1, true, false
	s := Encode(a)
	b := two()
	if err := Decode(s, b); err != nil || Encode(b) != s || b[1].Size() != image.Pt(1440, 2560) {
		t.Errorf("%v: %q became %q", err, s, Encode(b))
	}
	if SetName(a) != SetName([]*Output{b[1], b[0]}) {
		t.Error("the order of the monitors matters")
	}
	for _, bad := range []string{"", "eDP-1 off", "eDP-1 off; DP-9 off", "eDP-1 1x1@1.00 0,0 turn0; HDMI-1 off", "eDP-1 1920x1080@60.00 0,0 turn7; HDMI-1 off", "eDP-1 1920x1080@60.00; HDMI-1 off"} {
		b := two()
		if Decode(bad, b) == nil || Encode(b) != Encode(two()) {
			t.Errorf("%q was accepted, or changed something", bad)
		}
	}
}

func TestNormal(t *testing.T) {
	l := two()
	l[1].On, l[1].At = true, image.Pt(-2560, -100)
	if err := Normal(l); err != nil || l[0].At != image.Pt(2560, 100) || l[1].At != (image.Point{}) || !l[0].Primary || l[1].Primary {
		t.Error(err, Encode(l))
	}
	l[0].On = false
	if Normal(l); !l[1].Primary || l[0].Primary {
		t.Error("no main monitor", Encode(l))
	}
	l[1].On = false
	if Normal(l) == nil {
		t.Error("everything may not be off")
	}
}

func TestShare(t *testing.T) {
	l := two()
	l[1].On = true
	use, err := share(l) // the first one must give way to the second
	if err != nil || use[1] != l[1] || use[2] != l[0] {
		t.Error(err, use)
	}
	l[0].crtcs = []randr.Crtc{1}
	if _, err := share(l); err == nil {
		t.Error("two monitors on one part")
	}
}
