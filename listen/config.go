package main

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

//go:embed config.default
var defaultConfig []byte

type Config struct {
	Key      string
	Model    string // live, after, or a folder
	Language string
	Tag      string
	Level    string // of the microphone, or empty to leave it alone
	Idle     time.Duration
}

func newConfig() *Config {
	return &Config{Key: "Control_R", Model: "live", Language: "auto", Idle: 3 * time.Minute}
}

// readConfig reads the file, which it makes at the first start.
func readConfig(path string) (*Config, error) {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, err
		}
		if err := conf.WriteFile(path, defaultConfig); err != nil {
			return nil, err
		}
	}
	c := newConfig()
	return c, conf.Load(path, c.set)
}

func (c *Config) set(k, v string) error {
	switch k {
	case "key":
		if _, ok := keyNames[v]; !ok {
			return fmt.Errorf("unknown key %q", v)
		}
		c.Key = v
	case "model":
		if v == "" {
			return errors.New("model must be live, after or a folder")
		}
		c.Model = v
	case "language":
		c.Language = v
	case "tag":
		if strings.ContainsAny(v, "<>/ ") {
			return fmt.Errorf("the tag is a word without brackets, not %q", v)
		}
		c.Tag = v
	case "level":
		if v != "" {
			if n, err := strconv.ParseFloat(v, 64); err != nil || n < 0 || n > 10 {
				return fmt.Errorf("level must be 0..10, not %q", v)
			}
		}
		c.Level = v
	case "idle":
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 1440 {
			return fmt.Errorf("idle must be 1..1440 minutes, not %q", v)
		}
		c.Idle = time.Duration(n) * time.Minute
	default:
		return fmt.Errorf("unknown key %q", k)
	}
	return nil
}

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
