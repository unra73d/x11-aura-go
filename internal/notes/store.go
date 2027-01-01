package notes

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/unra73d/x11-aura-go/internal/conf"
	"golang.org/x/text/encoding/charmap"
)

const (
	maxFile   = 20 << 20
	maxClosed = 30
)

// tab is one text. What is not in a file of the user is kept in the store.
type tab struct {
	ID       string
	Path     string `json:",omitempty"` // the file of the user, if it has one
	Changed  bool   // the text is not what the file has
	At, Mark pos
	Top      pos  // the first line and row in the window
	Left     int  `json:",omitempty"` // how far it is moved, in pixels, if lines do not break
	CRLF     bool `json:",omitempty"` // lines end like on Windows
	Old      bool `json:",omitempty"` // the file is in Windows-1251
	BOM      bool `json:",omitempty"`
	Time     time.Time
	Size     int64

	*text  `json:"-"`
	kept   int  // the change that the store has, or -1
	warned bool // that the file is another one now
}

// own reports whether only we have the text.
func (t *tab) own() bool { return t.Path == "" || t.Changed }

func (t *tab) empty() bool { return t.Path == "" && len(t.lines) == 1 && len(t.lines[0]) == 0 }

// name is for the tab: the file, or how the text begins.
func (t *tab) name() string {
	if t.Path != "" {
		return filepath.Base(t.Path)
	}
	for _, l := range t.lines[:min(len(t.lines), 50)] {
		if s := strings.TrimSpace(strings.TrimLeft(string(l[:min(len(l), 80)]), "#*- \t")); s != "" {
			return s
		}
	}
	return "New"
}

// store keeps all tabs in a folder: a list, and a file for each text that is not saved elsewhere.
type store struct {
	dir  string
	hold bool // something could not be read, so nothing may be removed

	Tabs   []*tab
	Active int
	Closed []*tab // the last one is the newest
	Zoom   int
	Folder string // where the last file was saved or opened
	NoWrap bool   // long lines go on outside of the window
}

func (s *store) file(t *tab) string { return filepath.Join(s.dir, t.ID+".txt") }

func (s *store) newID() string {
	for n := time.Now().UnixMilli(); ; n++ {
		id := strconv.FormatInt(n, 36)
		same := func(t *tab) bool { return t.ID == id }
		_, err := os.Stat(filepath.Join(s.dir, id+".txt"))
		if err != nil && !slices.ContainsFunc(s.Tabs, same) && !slices.ContainsFunc(s.Closed, same) {
			return id
		}
	}
}

func (s *store) add(t *tab) {
	t.ID = s.newID()
	s.Tabs = append(s.Tabs, t)
	s.Active = len(s.Tabs) - 1
}

func blank() *tab { return &tab{text: newText(""), kept: -1} }

// load brings everything back. Texts that the list does not know, because it was lost, come back too.
func (s *store) load() (problem string) {
	list := filepath.Join(s.dir, "tabs.json")
	b, err := os.ReadFile(list)
	if err == nil {
		if err = json.Unmarshal(b, s); err != nil {
			os.Rename(list, list+".broken")
			s.Tabs, s.Closed, s.Active, s.Zoom = nil, nil, 0, 0
			problem = "The list of tabs was damaged. The texts are all here"
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		problem, s.hold = err.Error(), true
	}
	known := map[string]bool{}
	var active *tab
	if s.Active >= 0 && s.Active < len(s.Tabs) {
		active = s.Tabs[s.Active]
	}
	get := func(t *tab) bool { // reports whether to drop it
		if t == nil || t.ID == "" || strings.ContainsAny(t.ID, "/.") {
			return true
		}
		known[t.ID] = true
		if t.own() {
			b, err := os.ReadFile(s.file(t))
			if err != nil {
				if !errors.Is(err, fs.ErrNotExist) {
					problem, s.hold = "A text cannot be read: "+err.Error(), true
				}
				return true
			}
			t.text = newText(string(b))
		} else if err := t.read(); err != nil {
			problem = err.Error()
			return true
		}
		t.at, t.mark, t.kept = t.inside(t.At), t.inside(t.Mark), t.changes
		return false
	}
	s.Tabs = slices.DeleteFunc(s.Tabs, get)
	s.Closed = slices.DeleteFunc(s.Closed, func(t *tab) bool {
		if t != nil {
			known[t.ID] = true
		}
		return t == nil || t.ID == ""
	})
	texts, _ := filepath.Glob(filepath.Join(s.dir, "*.txt"))
	for _, p := range texts {
		id := strings.TrimSuffix(filepath.Base(p), ".txt")
		if b, err := os.ReadFile(p); !known[id] && err == nil {
			t := &tab{ID: id, text: newText(string(b))}
			t.kept = t.changes
			s.Tabs = append(s.Tabs, t)
		}
	}
	s.Active = max(0, slices.Index(s.Tabs, active))
	if len(s.Tabs) == 0 {
		s.add(blank())
	}
	return problem
}

// keep writes what is new. The texts come first, so the list never names one that is missing.
func (s *store) keep() error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	for _, t := range s.Tabs {
		t.At, t.Mark = t.at, t.mark
		if t.own() && t.kept != t.changes {
			if err := conf.WriteFile(s.file(t), []byte(t.String())); err != nil {
				return err
			}
			t.kept = t.changes
		}
	}
	b, err := json.MarshalIndent(s, "", " ")
	if err != nil {
		return err
	}
	if err := conf.WriteFile(filepath.Join(s.dir, "tabs.json"), b); err != nil {
		return err
	}
	used := map[string]bool{} // and the old ones go last
	for _, t := range slices.Concat(s.Tabs, s.Closed) {
		used[t.ID] = t.own()
	}
	if s.hold {
		return nil
	}
	texts, _ := filepath.Glob(filepath.Join(s.dir, "*.txt"))
	for _, p := range texts {
		if !used[strings.TrimSuffix(filepath.Base(p), ".txt")] {
			os.Remove(p)
		}
	}
	return nil
}

// close takes a tab away. It can come back.
func (s *store) close(i int) error {
	t := s.Tabs[i]
	if !t.empty() {
		if err := s.keep(); err != nil { // now, as closed ones are not kept again
			return err
		}
		s.Closed = append(s.Closed, t)
		s.Closed = s.Closed[max(0, len(s.Closed)-maxClosed):]
	}
	s.Tabs = slices.Delete(s.Tabs, i, i+1)
	if s.Active > i || s.Active == len(s.Tabs) {
		s.Active--
	}
	if len(s.Tabs) == 0 {
		s.add(blank())
	}
	return nil
}

func (s *store) reopen() error {
	n := len(s.Closed)
	if n == 0 {
		return errors.New("no closed tabs")
	}
	t := s.Closed[n-1]
	s.Closed = s.Closed[:n-1]
	if t.text == nil {
		if t.own() {
			b, err := os.ReadFile(s.file(t))
			if err != nil {
				return err
			}
			t.text = newText(string(b))
		} else if err := t.read(); err != nil {
			return err
		}
		t.at, t.mark, t.kept = t.inside(t.At), t.inside(t.Mark), t.changes
	}
	s.Tabs = append(s.Tabs, t)
	s.Active = len(s.Tabs) - 1
	return nil
}

// open shows a file, in the tab that has it already if there is one. A name without a file makes a new one.
func (s *store) open(path string) error {
	if p, err := filepath.EvalSymlinks(path); err == nil {
		path = p
	}
	if i := slices.IndexFunc(s.Tabs, func(t *tab) bool { return t.Path == path }); i >= 0 {
		s.Active = i
		return nil
	}
	t := blank()
	t.Path = path
	if err := t.read(); errors.Is(err, fs.ErrNotExist) {
		if st, err := os.Stat(filepath.Dir(path)); err != nil || !st.IsDir() {
			return fmt.Errorf("there is no folder %s", filepath.Dir(path))
		}
		t.Changed = true
	} else if err != nil {
		return err
	}
	if s.Tabs[s.Active].empty() {
		s.Tabs = slices.Delete(s.Tabs, s.Active, s.Active+1)
	}
	s.add(t)
	return nil
}

// read takes the text from the file.
func (t *tab) read() error {
	st, err := os.Stat(t.Path)
	if err != nil {
		return err
	}
	name := filepath.Base(t.Path)
	if !st.Mode().IsRegular() {
		return fmt.Errorf("%s is not a file", name)
	}
	if st.Size() > maxFile {
		return fmt.Errorf("%s is too large", name)
	}
	b, err := os.ReadFile(t.Path)
	if err != nil {
		return err
	}
	if bytes.IndexByte(b, 0) >= 0 {
		return fmt.Errorf("%s is not a text", name)
	}
	b, bom := bytes.CutPrefix(b, []byte("\ufeff"))
	old := !utf8.Valid(b)
	if old {
		if damaged(b) {
			return fmt.Errorf("%s has broken UTF-8 letters, so saving would spoil it", name)
		}
		if b, err = charmap.Windows1251.NewDecoder().Bytes(b); err != nil {
			return err
		}
		if bytes.ContainsRune(b, utf8.RuneError) { // it could not be written back
			return fmt.Errorf("%s has a byte that Windows-1251 does not have, so saving would spoil it", name)
		}
	}
	s := string(b)
	// Only if all lines do, so that a mixed file stays as it is.
	t.CRLF = strings.Contains(s, "\r\n") && strings.Count(s, "\r\n") == strings.Count(s, "\n")
	if t.CRLF {
		s = strings.ReplaceAll(s, "\r\n", "\n")
	}
	changes := 0
	if t.text != nil {
		changes = t.changes + 1
	}
	t.text = newText(s)
	t.BOM, t.Old = bom, old
	t.changes, t.Changed, t.warned = changes, false, false
	t.Time, t.Size = st.ModTime(), st.Size()
	return nil
}

// damaged reports whether a text that is not valid UTF-8 is still meant to be it. Windows-1251
// can look like UTF-8 here and there by accident, so it depends on what there is more of.
func damaged(b []byte) bool {
	good, bad := 0, 0
	for len(b) > 0 {
		r, n := utf8.DecodeRune(b)
		if r == utf8.RuneError && n == 1 {
			bad++
		} else if n > 1 {
			good++
		}
		b = b[n:]
	}
	return good > bad
}

var errOther = errors.New("the file has changed on the disk. Save again to replace it, or press Ctrl+R to take it")

// other reports whether somebody else has written the file since we read it.
func (t *tab) other() bool {
	st, err := os.Stat(t.Path)
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	return t.Time.IsZero() || !st.ModTime().Equal(t.Time) || st.Size() != t.Size
}

// save writes the file of the user in one step, so its rights and links stay. The store must have the text:
// it is the copy if this goes wrong.
func (t *tab) save() error {
	if t.other() && !t.warned {
		t.warned = true
		return errOther
	}
	return t.write(t.Path)
}

// write puts the text into path, which becomes the file of the tab after it succeeds.
func (t *tab) write(path string) error {
	s := t.String()
	if t.CRLF {
		s = strings.ReplaceAll(s, "\n", "\r\n")
	}
	b := []byte(s)
	if t.Old {
		old, err := charmap.Windows1251.NewEncoder().Bytes(b)
		if err != nil { // a letter that it does not have
			t.Old = false
		} else {
			b = old
		}
	}
	if t.BOM {
		b = append([]byte("\ufeff"), b...)
	}
	if err := conf.WriteFile(path, b); err != nil {
		return err
	}
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	t.Time, t.Size, t.Changed, t.warned = st.ModTime(), st.Size(), false, false
	return nil
}

// look takes what others have written into the open files. It never takes away what is typed here.
func (s *store) look() (note string, changed bool) {
	for _, t := range s.Tabs {
		if t.Path == "" || t.warned {
			continue
		}
		if _, err := os.Stat(t.Path); errors.Is(err, fs.ErrNotExist) {
			if !t.Changed {
				t.Changed, t.kept, changed = true, -1, true // now only we have it
				note = t.name() + " was deleted. The text is still here"
			}
		} else if t.other() && !t.Time.IsZero() {
			if t.Changed {
				t.warned = true
				note = t.name() + " has changed on the disk too. Saving replaces it, Ctrl+R takes it"
				continue
			}
			at, top := t.at, t.Top
			if err := t.read(); err != nil {
				note = err.Error()
				t.Changed, t.kept = true, -1
			} else {
				t.at = t.inside(at)
				t.mark, t.Top = t.at, top
			}
			changed = true
		}
	}
	return note, changed
}
