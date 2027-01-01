package key

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

// passkey is one account of a site. The handle is useless without the TPM of this computer.
type passkey struct {
	Handle      []byte    `json:"handle"`
	Site        string    `json:"site"`
	User        []byte    `json:"user"`
	Name        string    `json:"name"`
	DisplayName string    `json:"display_name"`
	Made        time.Time `json:"made"`
}

type store struct {
	path string
}

func (s *store) load() (list []passkey, err error) {
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &list)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", s.path, err)
	}
	return list, nil
}

// save replaces the file at once, so a crash leaves the old one or the new one.
func (s *store) save(list []passkey) error {
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return conf.WriteFile(s.path, b) // only the user may read it
}

// add keeps a passkey. A new one for the same account takes the place of the old one.
func (s *store) add(k passkey) error {
	return s.change(func(list []passkey) []passkey {
		list = slices.DeleteFunc(list, func(o passkey) bool { return o.Site == k.Site && bytes.Equal(o.User, k.User) })
		return append(list, k)
	})
}

func (s *store) change(f func([]passkey) []passkey) error {
	list, err := s.load()
	if err != nil {
		return err
	}
	return s.save(f(list))
}

// removeNumber forgets the passkey whose number is given by "aura-key list".
func (s *store) removeNumber(number string) (site string, err error) {
	err = s.change(func(list []passkey) []passkey {
		for i, k := range list {
			if fmt.Sprint(i+1) == number {
				site = k.Site
				return append(list[:i:i], list[i+1:]...)
			}
		}
		return list
	})
	return site, err
}

// of lists the passkeys of a site, the newest first.
func (s *store) of(site string) ([]passkey, error) {
	list, err := s.load()
	list = slices.DeleteFunc(list, func(k passkey) bool { return k.Site != site })
	slices.Reverse(list)
	return list, err
}
