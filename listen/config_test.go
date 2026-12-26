package main

import (
	"image"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

func TestConfig(t *testing.T) {
	p := filepath.Join(t.TempDir(), "aura", "listen")
	c, err := readConfig(p) // makes the file
	if err != nil || c.Key != "Control_R" || c.Model != "live" || c.Tag != "" || c.Level != "" {
		t.Fatalf("%+v %v", c, err)
	}
	os.WriteFile(p, []byte("tag =\nlevel =\nmodel = ~/m\nidle = 10\n"), 0o600)
	if c, err := readConfig(p); err != nil || c.Tag != "" || c.Level != "" || c.Idle.Minutes() != 10 {
		t.Errorf("%+v %v", c, err)
	}
	for _, bad := range []string{"key = F1", "tag = <b>", "level = loud", "idle = 0", "model =", "x = 1"} {
		os.WriteFile(p, []byte(bad), 0o600)
		if _, err := readConfig(p); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestModelDir(t *testing.T) {
	t.Setenv("HOME", "/h")
	for name, want := range map[string]string{"live": "/own/model-live", "after": "/own/model-after", "~/m": "/h/m",
		"/a/b": "/a/b", "mine": "/h/.local/share/aura/models/mine"} {
		if got := modelDir("/own", name); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
}

func TestStreams(t *testing.T) {
	p := filepath.Join(t.TempDir(), "encoder.onnx")
	os.WriteFile(p, append(make([]byte, 1<<19), "cache_last_channel_dim1"...), 0o600)
	if ok, err := streams(p); !ok || err != nil {
		t.Error("a live model is not known:", err)
	}
	os.WriteFile(p, []byte("small"), 0o600)
	if ok, err := streams(p); ok || err != nil {
		t.Error("a model for phrases is taken for a live one:", err)
	}
	if f, err := modelFile(filepath.Dir(p), "encoder"); f != p || err != nil {
		t.Error(f, err)
	}
	if _, err := modelFile(filepath.Dir(p), "joiner"); err == nil {
		t.Error("a missing part is not noticed")
	}
}

func TestAura(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, auraSize, auraSize))
	at := func(r int) int { // the mean of all directions
		sum := 0
		for i := range 360 {
			sin, cos := math.Sincos(float64(i) * math.Pi / 180)
			sum += int(img.RGBAAt(auraSize/2+int(float64(r)*cos), auraSize/2+int(float64(r)*sin)).A)
		}
		return sum / 360
	}
	var quiet, loud aura
	for range 60 {
		quiet.step(listening, 0)
		loud.step(listening, 1)
	}
	quiet.draw(img, listening, conf.DefaultTheme())
	near, far := at(core+4), at(core+40)
	loud.draw(img, listening, conf.DefaultTheme())
	if near == 0 || at(core+40) <= far+20 || at(auraSize/2-1) > 3 {
		t.Error("the light does not follow the voice:", near, far, at(core+40), at(auraSize/2-1))
	}
	for i := 3; i < len(img.Pix); i += 4 {
		if p := img.Pix[i-3 : i+1]; max(p[0], p[1], p[2]) > p[3] {
			t.Fatal("a colour is brighter than its opacity", p)
		}
	}
}
