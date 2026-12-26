package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

// modelDir finds the folder of a model. own is where setup.sh puts the usual two.
func modelDir(own, name string) string {
	switch {
	case name == "live" || name == "after":
		return filepath.Join(own, "model-"+name)
	case strings.ContainsAny(name, "/~"):
		return conf.Expand(name)
	}
	return filepath.Join(conf.DataDir(), "aura", "models", name)
}

// streams reports whether the model hears while you speak. The other kind takes whole phrases.
// The names of its states are near the end of the encoder.
func streams(encoder string) (bool, error) {
	tail, err := tailOf(encoder)
	return bytes.Contains(tail, []byte("cache_last_channel")) || bytes.Contains(tail, []byte("decode_chunk_len")), err
}

// fromNemo reports whether a model was made with NeMo, whose models work in another way.
func fromNemo(encoder string) bool {
	tail, _ := tailOf(encoder)
	return bytes.Contains(tail, []byte("EncDec"))
}

func tailOf(name string) ([]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	tail := make([]byte, min(st.Size(), 1<<18))
	_, err = f.ReadAt(tail, st.Size()-int64(len(tail)))
	return tail, err
}

// modelFile finds a part of a model, the small variant first.
func modelFile(dir, part string) (string, error) {
	for _, pattern := range []string{part + ".int8.onnx", part + ".onnx", part + "*.int8.onnx", part + "*.onnx"} {
		if found, _ := filepath.Glob(filepath.Join(dir, pattern)); len(found) > 0 {
			return found[0], nil
		}
	}
	return "", fmt.Errorf("%s has no %s.onnx: this is not a transducer model of sherpa-onnx", dir, part)
}
