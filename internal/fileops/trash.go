package fileops

import (
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

// The trash follows the freedesktop.org specification, so other programs see the same one.

// Trashed is something in the trash.
type Trashed struct {
	Path     string // where it is now
	Original string
	When     time.Time
	info     string
}

// ErrNoTrash means that a disk has no place for a trash.
var ErrNoTrash = errors.New("this disk has no trash")

func homeTrash() string { return filepath.Join(conf.DataDir(), "Trash") }

// top is the folder where the disk of a path is mounted.
func top(path string) (string, error) {
	i, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	for {
		parent := filepath.Dir(path)
		p, err := os.Lstat(parent)
		if err != nil {
			return "", err
		}
		if parent == path || device(p) != device(i) {
			return path, nil
		}
		path = parent
	}
}

// trashFor finds the trash for a path, and the folder that its entries are relative to ("" for the one at home).
func trashFor(path string) (dir, base string, err error) {
	home := homeTrash()
	if err := os.MkdirAll(home, 0o700); err != nil {
		return "", "", err
	}
	real, err := filepath.EvalSymlinks(filepath.Dir(path))
	if err != nil {
		return "", "", err
	}
	parent, err := os.Stat(real)
	if err != nil {
		return "", "", err
	}
	if h, err := os.Stat(home); err == nil && device(h) == device(parent) {
		return home, "", nil
	}
	base, err = top(real)
	if err != nil {
		return "", "", err
	}
	uid := strconv.Itoa(os.Getuid())
	if i, err := os.Lstat(filepath.Join(base, ".Trash")); err == nil && i.IsDir() && i.Mode()&fs.ModeSticky != 0 {
		dir = filepath.Join(base, ".Trash", uid)
		if os.MkdirAll(dir, 0o700) == nil {
			return dir, base, nil
		}
	}
	dir = filepath.Join(base, ".Trash-"+uid)
	if err := os.Mkdir(dir, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", "", ErrNoTrash
	}
	if i, err := os.Lstat(dir); err != nil || !i.IsDir() { // a link could lead anywhere
		return "", "", ErrNoTrash
	}
	return dir, base, nil
}

// Trash moves something to the trash.
func Trash(path string) (*Trashed, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	i, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if within(homeTrash(), path) {
		return nil, errors.New("the trash itself cannot go there")
	}
	if i.IsDir() && mountInside(path) {
		return nil, fmt.Errorf("another disk is mounted in %s", path)
	}
	dir, base, err := trashFor(path)
	if err != nil {
		return nil, err
	}
	for _, d := range []string{"files", "info"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, ErrNoTrash
		}
	}
	original := path
	if base != "" {
		if real, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
			if rel, err := filepath.Rel(base, filepath.Join(real, filepath.Base(path))); err == nil {
				original = rel
			}
		}
	}
	now := time.Now()
	text := fmt.Sprintf("[Trash Info]\nPath=%s\nDeletionDate=%s\n", (&url.URL{Path: original}).EscapedPath(), now.Format("2006-01-02T15:04:05"))
	name := filepath.Base(path)
	if len(name) > 200 {
		name = strings.ToValidUTF8(name[:200], "")
	}
	for n := 1; n < 10000; n++ {
		as := name
		if n > 1 {
			as = fmt.Sprintf("%s.%d", name, n)
		}
		info := filepath.Join(dir, "info", as+".trashinfo")
		// Whoever makes the info file first owns the name.
		f, err := os.OpenFile(info, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		_, err = f.WriteString(text)
		if err = errors.Join(err, f.Close()); err != nil {
			os.Remove(info)
			return nil, err
		}
		to := filepath.Join(dir, "files", as)
		if err := RenameNew(path, to); err != nil {
			os.Remove(info)
			if errors.Is(err, fs.ErrExist) {
				continue
			}
			return nil, err
		}
		return &Trashed{Path: to, Original: path, When: now, info: info}, nil
	}
	return nil, errors.New("the trash is full of things with this name")
}

// Restore puts something back where it was. It never replaces what is there now.
func (t *Trashed) Restore() error {
	if err := os.MkdirAll(filepath.Dir(t.Original), 0o755); err != nil {
		return err
	}
	if err := RenameNew(t.Path, t.Original); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("%s exists again", t.Original)
		}
		return err
	}
	return os.Remove(t.info)
}

// Delete removes something from the trash for good.
func (t *Trashed) Delete() error {
	if err := os.RemoveAll(t.Path); err != nil {
		return err
	}
	return os.Remove(t.info)
}

// trashes lists the trash folders of all disks.
func trashes() (list []Move) { // From: the trash, To: its base
	list = append(list, Move{homeTrash(), ""})
	uid := strconv.Itoa(os.Getuid())
	for _, m := range Mounts() {
		for _, d := range []string{filepath.Join(m, ".Trash", uid), filepath.Join(m, ".Trash-"+uid)} {
			if i, err := os.Lstat(d); err == nil && i.IsDir() {
				list = append(list, Move{d, m})
			}
		}
	}
	return list
}

// The lists of mounts write some letters of a path as octal numbers.
var unescapeMount = strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`)

// Mounts lists the folders where disks are, without those of the system.
func Mounts() (list []string) {
	b, err := os.ReadFile("/proc/self/mounts")
	if err != nil {
		return nil
	}
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || !strings.HasPrefix(f[0], "/dev/") && f[2] != "tmpfs" && !strings.HasPrefix(f[2], "fuse") {
			continue
		}
		p := unescapeMount.Replace(f[1])
		if !slices.Contains(list, p) && !within(p, "/proc") && !within(p, "/sys") {
			list = append(list, p)
		}
	}
	return list
}

// ListTrash lists what is in the trash, the newest first.
func ListTrash() (list []*Trashed) {
	for _, t := range trashes() {
		infos, _ := filepath.Glob(filepath.Join(escapeGlob(t.From), "info", "*.trashinfo"))
		for _, info := range infos {
			if e := readTrashed(t, info); e != nil {
				list = append(list, e)
			}
		}
	}
	slices.SortStableFunc(list, func(a, b *Trashed) int { return b.When.Compare(a.When) })
	return list
}

func readTrashed(t Move, info string) *Trashed {
	path := filepath.Join(t.From, "files", strings.TrimSuffix(filepath.Base(info), ".trashinfo"))
	if _, err := os.Lstat(path); err != nil {
		return nil
	}
	b, err := os.ReadFile(info)
	if err != nil {
		return nil
	}
	e := &Trashed{Path: path, info: info}
	for _, line := range strings.Split(string(b), "\n") {
		k, v, _ := strings.Cut(line, "=")
		switch k {
		case "Path":
			e.Original = trashOriginal(t, v)
		case "DeletionDate":
			e.When, _ = time.ParseInLocation("2006-01-02T15:04:05", v, time.Local)
		}
	}
	if e.Original == "" {
		return nil
	}
	return e
}

func trashOriginal(t Move, v string) string {
	p, err := url.PathUnescape(v)
	if err != nil || p == "" {
		return ""
	}
	if filepath.IsAbs(p) {
		return p
	}
	p = filepath.Join(t.To, p)
	if t.To == "" || !within(p, t.To) {
		return "" // it would lead out of the disk
	}
	return p
}

func escapeGlob(s string) string {
	return strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`).Replace(s)
}
