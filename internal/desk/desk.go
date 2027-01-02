// Package desk owns the file with the places, sizes and monitors of the desktop widgets.
package desk

import (
	"fmt"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

const (
	fileName  = "desktop-widgets"
	keyPrefix = "place."
)

// Size is how big a desktop widget is.
type Size int

const (
	Small Size = iota
	Medium
	Large
)

var sizeNames = [...]string{Small: "s", Medium: "m", Large: "l"}

// Placement is one desktop widget: what it is, where it stands on its monitor and how big it is.
type Placement struct {
	ID      string
	Widget  string
	Monitor string
	X, Y    int
	Size    Size
}

// Read returns the placements in the order of the file. It takes no lock because Save
// writes a new file atomically by rename.
func Read() ([]Placement, error) {
	f, err := conf.Open(conf.Path(fileName))
	if err != nil {
		return nil, err
	}
	var list []Placement
	for _, key := range f.Keys(keyPrefix) {
		id, _, ok := parseID(key)
		if !ok {
			continue
		}
		p, ok := parsePlacement(f.Get(key, ""))
		if !ok {
			continue
		}
		p.ID = id
		list = append(list, p)
	}
	return list, nil
}

// Add appends a placement with a new id and returns it.
func Add(p Placement) (Placement, error) {
	release, err := lock()
	if err != nil {
		return Placement{}, err
	}
	defer release()
	f, err := conf.Open(conf.Path(fileName))
	if err != nil {
		return Placement{}, err
	}
	next := 1
	for _, key := range f.Keys(keyPrefix) {
		if _, n, ok := parseID(key); ok {
			next = max(next, n+1)
		}
	}
	p.ID = strconv.Itoa(next)
	s, err := format(p)
	if err != nil {
		return Placement{}, err
	}
	f.Set(keyPrefix+p.ID, s)
	if err := f.Save(); err != nil {
		return Placement{}, err
	}
	return p, nil
}

// Set replaces the placement named by p.ID with p. It does not change p and returns an error
// when the id is gone or missing, the size is unknown or the stored line is malformed.
func Set(p Placement) error {
	key, ok := keyOf(p.ID)
	if !ok {
		return fmt.Errorf("bad placement id %q", p.ID)
	}
	s, err := format(p)
	if err != nil {
		return err
	}
	release, err := lock()
	if err != nil {
		return err
	}
	defer release()
	file, err := conf.Open(conf.Path(fileName))
	if err != nil {
		return err
	}
	if !file.Has(key) {
		return fmt.Errorf("there is no placement %s", p.ID)
	}
	if _, ok := parsePlacement(file.Get(key, "")); !ok {
		return fmt.Errorf("placement %s is malformed", p.ID)
	}
	file.Set(key, s)
	return file.Save()
}

// Remove removes the placement with the given id.
func Remove(id string) error {
	key, ok := keyOf(id)
	if !ok {
		return fmt.Errorf("bad placement id %q", id)
	}
	release, err := lock()
	if err != nil {
		return err
	}
	defer release()
	f, err := conf.Open(conf.Path(fileName))
	if err != nil {
		return err
	}
	if !f.Has(key) {
		return nil
	}
	f.Delete(key)
	return f.Save()
}

// lock takes the exclusive lock on the config folder for one read-change-save.
func lock() (func(), error) {
	dir := conf.Dir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	d, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(d.Fd()), syscall.LOCK_EX); err != nil {
		d.Close()
		return nil, err
	}
	return func() { d.Close() }, nil
}

// parseID returns the id and its number if the key is one of ours.
func parseID(key string) (id string, n int, ok bool) {
	id, ok = strings.CutPrefix(key, keyPrefix)
	if !ok || id == "" {
		return "", 0, false
	}
	for i := range len(id) {
		if id[i] < '0' || id[i] > '9' {
			return "", 0, false
		}
	}
	n, err := strconv.Atoi(id)
	if err != nil || n == math.MaxInt {
		return "", 0, false
	}
	return id, n, true
}

func keyOf(id string) (string, bool) {
	key := keyPrefix + id
	if _, _, ok := parseID(key); !ok {
		return "", false
	}
	return key, true
}

func parsePlacement(s string) (Placement, bool) {
	f := strings.Fields(s)
	if len(f) != 5 {
		return Placement{}, false
	}
	x, err := strconv.Atoi(f[2])
	if err != nil {
		return Placement{}, false
	}
	y, err := strconv.Atoi(f[3])
	if err != nil {
		return Placement{}, false
	}
	size := slices.Index(sizeNames[:], f[4])
	if size < 0 {
		return Placement{}, false
	}
	return Placement{Widget: f[0], Monitor: f[1], X: x, Y: y, Size: Size(size)}, true
}

func format(p Placement) (string, error) {
	if p.Size < 0 || int(p.Size) >= len(sizeNames) {
		return "", fmt.Errorf("unknown size %d", p.Size)
	}
	return fmt.Sprintf("%s %s %d %d %s", p.Widget, p.Monitor, p.X, p.Y, sizeNames[p.Size]), nil
}
