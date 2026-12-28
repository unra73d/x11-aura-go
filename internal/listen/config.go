package listen

import (
	_ "embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/jezek/xgb/xproto"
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

func NewConfig() *Config {
	return &Config{Key: "Control_R", Model: "live", Language: "auto", Idle: 3 * time.Minute}
}

// ReadConfig reads the file, which it makes at the first start. The settings can be used also with an error.
func ReadConfig(path string) (*Config, error) {
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return NewConfig(), err
		}
		if err := conf.WriteFile(path, defaultConfig); err != nil {
			return NewConfig(), err
		}
	}
	c := NewConfig()
	return c, conf.Load(path, c.set)
}

func (c *Config) set(k, v string) error {
	switch k {
	case "key":
		if _, ok := KeyNames[v]; !ok {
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

// KeyNames are the keys that can be held.
var KeyNames = map[string]xproto.Keysym{
	"Super_L": 0xffeb, "Super_R": 0xffec, "Control_L": 0xffe3, "Control_R": 0xffe4,
	"Alt_L": 0xffe9, "Alt_R": 0xffea, "Shift_L": 0xffe1, "Shift_R": 0xffe2,
	"ISO_Level3_Shift": 0xfe03,
}
