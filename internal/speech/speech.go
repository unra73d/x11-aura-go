// Package speech knows where the models of the dictation and of the voice are.
package speech

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

const (
	Listen  = "listen"
	Frieren = "frieren"
)

// Dir is the folder with what was downloaded for a part.
func Dir(part string) string { return filepath.Join(conf.DataDir(), "aura", part) }

// needed are the files that come last.
var needed = map[string][]string{
	Listen: {"lib/libonnxruntime.so", "lib/libsherpa-onnx-c-api.so", "model-live/tokens.txt"},
	Frieren: {"sherpa-onnx/lib/libsherpa-onnx-c-api.so", "supertonic/voice.bin", "liltts/lib/libonnxruntime.so.1", "liltts/model.onnx",
		"liltts/stress.bin", "liltts/english/decoder.onnx", "liltts/english/voice/laughing.wav"},
}

// Ready reports whether everything for a part is here.
func Ready(part string) bool {
	for _, f := range needed[part] {
		if _, err := os.Stat(filepath.Join(Dir(part), f)); err != nil {
			return false
		}
	}
	return true
}

// Program finds a program of the dictation or of the voice: in the package, or in the source tree next to bin.
func Program(part, name string) string {
	self, err := os.Executable()
	if err != nil {
		return name
	}
	if p, err := filepath.EvalSymlinks(self); err == nil {
		self = p
	}
	for _, d := range []string{"../lib/aura", ".."} {
		if p := filepath.Join(filepath.Dir(self), d, part, name); exists(p) {
			return p
		}
	}
	return name
}

// OldStart is a line of older versions among the programs that start at login: the dictation, running all the time.
func OldStart(line string) bool {
	return strings.HasSuffix(line, "/listen/start.sh") || strings.HasSuffix(line, "/dictate/start.sh")
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }
