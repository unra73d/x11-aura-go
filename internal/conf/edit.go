package conf

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// File is a config file being edited. Comments, order and unknown keys are kept.
type File struct {
	path  string
	lines []string
}

func Open(path string) (*File, error) {
	b, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	f := &File{path: path}
	if s := strings.TrimRight(string(b), "\n"); s != "" {
		f.lines = strings.Split(s, "\n")
	}
	return f, nil
}

// All returns every value of a key, for keys that repeat.
func (f *File) All(key string) (vals []string) {
	for _, l := range f.lines {
		if k, v, ok := split(l); ok && k == key {
			vals = append(vals, v)
		}
	}
	return vals
}

// Keys lists the different keys that begin with prefix, in the order of the file.
func (f *File) Keys(prefix string) (list []string) {
	for _, l := range f.lines {
		if k, _, ok := split(l); ok && strings.HasPrefix(k, prefix) && !slices.Contains(list, k) {
			list = append(list, k)
		}
	}
	return list
}

// Get returns the last value, the one that counts.
func (f *File) Get(key, fallback string) string {
	if v := f.All(key); len(v) > 0 {
		return v[len(v)-1]
	}
	return fallback
}

// Set replaces all lines of a key, at the place of the first one.
func (f *File) Set(key string, vals ...string) {
	var out, added []string
	for _, v := range vals {
		added = append(added, key+" = "+strings.ReplaceAll(v, "\n", " "))
	}
	placed := false
	for _, l := range f.lines {
		if k, _, ok := split(l); !ok || k != key {
			out = append(out, l)
		} else if !placed {
			out, placed = append(out, added...), true
		}
	}
	if !placed {
		out = append(out, added...)
	}
	f.lines = out
}

// Save writes a new file and moves it into place, so a crash cannot leave half of it.
func (f *File) Save() error {
	path := f.path
	if p, err := filepath.EvalSymlinks(path); err == nil {
		path = p // keep links to a dotfiles folder
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return WriteFile(path, []byte(strings.Join(f.lines, "\n")+"\n"))
}

// WriteFile replaces a file in one step.
func WriteFile(path string, data []byte) error {
	mode := fs.FileMode(0o600)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	t, err := os.CreateTemp(filepath.Dir(path), ".aura-*")
	if err != nil {
		return err
	}
	defer os.Remove(t.Name())
	_, err = t.Write(data)
	if err = errors.Join(err, t.Chmod(mode), t.Sync(), t.Close()); err != nil {
		return err
	}
	return os.Rename(t.Name(), path)
}
