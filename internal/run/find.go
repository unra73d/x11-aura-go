package run

import (
	"bufio"
	"cmp"
	"fmt"
	"image"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/unra73d/x11-aura-go/internal/apps"
	"github.com/unra73d/x11-aura-go/internal/conf"
)

// group is one of the four headings of the list.
type group int

const (
	groupPrograms group = iota
	groupWindows
	groupFiles
	groupActions
)

var groupNames = [4]string{"Programs", "Windows", "Files", "Actions"}
var moreNames = [4]string{"More programs", "More windows", "More files", "More actions"}

// choice is one line of the list.
type choice struct {
	id, name, hint string
	key            string // for the swarm, unique among choices
	group          group
	icon           string
	words          []string // other names to find it by
	confirm        string   // asked before it runs, if not empty
	run            func() error
	text           string // is typed instead
	picture        func(size int) *image.RGBA
}

func (c *choice) ident() string {
	if c.key != "" {
		return c.key
	}
	return c.id
}

func appChoices() (list []*choice) {
	for _, a := range apps.All() {
		c := &choice{id: a.ID, name: a.Local, group: groupPrograms, icon: a.Icon, run: a.Launch}
		if a.Generic != "" && a.Generic != a.Local {
			c.hint = a.Generic
		}
		c.words = append([]string{a.Name, a.Generic, a.ID, filepath.Base(a.Exec[0])}, a.Keywords...)
		if a.ID == "aura-settings" {
			c.words = append(c.words, settingsWords...)
		}
		list = append(list, c)
	}
	return list
}

var settingsWords = []string{"preferences", "налаштування"}

func sessionChoices() []*choice {
	cmd := func(arg string) func() error {
		return func() error { return apps.Start("", "aura-session", arg) }
	}
	return []*choice{
		{id: ":settings", name: "Aura settings", group: groupActions, words: settingsWords,
			run: func() error { return apps.Start("", "aura-settings") }},
		{id: ":shot", name: "Take a screenshot", group: groupActions, words: []string{"screenshot", "скріншот", "знімок"},
			run: func() error { return apps.Start("", "aura-shot", "-delay", "1") }},
		{id: ":lock", name: "Lock the screen", group: groupActions, words: []string{"заблокувати", "блокування"}, run: cmd("lock")},
		{id: ":switch-user", name: "Switch user", group: groupActions, words: []string{"login", "змінити користувача", "перемкнути"}, run: cmd("switch-user")},
		{id: ":suspend", name: "Sleep", group: groupActions, words: []string{"suspend", "сон", "заснути"}, run: cmd("suspend")},
		{id: ":logout", name: "Log out", group: groupActions, words: []string{"logout", "exit", "вийти"},
			confirm: "Log out?", run: cmd("logout")},
		{id: ":reboot", name: "Restart the computer", group: groupActions, words: []string{"reboot", "перезавантажити"},
			confirm: "Restart?", run: cmd("reboot")},
		{id: ":poweroff", name: "Shut down", group: groupActions, words: []string{"poweroff", "turn off", "вимкнути"},
			confirm: "Shut down?", run: cmd("poweroff")},
	}
}

// allChoices leaves out our entry for the settings if they are installed as a program.
func allChoices() []*choice {
	list := appChoices()
	installed := slices.ContainsFunc(list, func(c *choice) bool { return c.id == "aura-settings" })
	for _, c := range sessionChoices() {
		if !installed || c.id != ":settings" {
			list = append(list, c)
		}
	}
	return list
}

// commandChoice runs what was typed, if it starts with a program that exists.
func commandChoice(text string) *choice {
	f := strings.Fields(text)
	if len(f) == 0 {
		return nil
	}
	if p, err := exec.LookPath(conf.Expand(f[0])); err != nil || p == "" {
		return nil
	}
	return &choice{name: "Run command: " + text, group: groupActions, key: "command", icon: "utilities-terminal",
		run: func() error { return apps.Start("", "/bin/sh", "-c", text) }}
}

// match rates how well a name fits what was typed; 0 is no match. Both are lower case.
func match(query, name string) int {
	if query == "" || name == "" {
		return 0
	}
	if query == name {
		return 100
	}
	if strings.HasPrefix(name, query) {
		return 90
	}
	n, q := []rune(name), []rune(query)
	starts := func(i int) bool { return i == 0 || !unicode.IsLetter(n[i-1]) && !unicode.IsDigit(n[i-1]) }
	for i := range n {
		if starts(i) && strings.HasPrefix(string(n[i:]), query) {
			return 80
		}
	}
	// First letters of the words: "vsc" for "visual studio code".
	k := 0
	for i := range n {
		if k < len(q) && starts(i) && n[i] == q[k] {
			k++
		}
	}
	if k == len(q) && k > 1 {
		return 70
	}
	if len(q) < 2 {
		return 0
	}
	if strings.Contains(name, query) {
		return 60
	}
	// The letters in order, close to each other.
	k, first, last := 0, 0, 0
	for i, r := range n {
		if k < len(q) && r == q[k] {
			if k == 0 {
				first = i
			}
			k, last = k+1, i
		}
	}
	if k == len(q) && k > 2 && last-first < 2*len(q) {
		return 30
	}
	return 0
}

type scored struct {
	c     *choice
	score int
}

// search returns the choices for what was typed, sorted into their groups and
// the best first in each. The other text is the same keys in the other layout.
func search(all []*choice, text, other string, used map[string]int) (list [4][]scored) {
	queries := []string{strings.ToLower(strings.TrimSpace(text)), strings.ToLower(strings.TrimSpace(other))}
	if queries[0] == "" {
		return list
	}
	for _, c := range all {
		best := 0
		for i, q := range queries {
			s := match(q, strings.ToLower(c.name))
			for _, w := range c.words {
				s = max(s, match(q, strings.ToLower(w))-5)
			}
			if s > 0 {
				best = max(best, s-10*i+max(0, min(used[c.id], 15)-8))
			}
		}
		if best > 0 {
			list[c.group] = append(list[c.group], scored{c, best})
		}
	}
	for g := range list {
		slices.SortStableFunc(list[g], func(a, b scored) int { return cmp.Compare(b.score, a.score) })
	}
	return list
}

// --- how often things were used ---

func loadUsed() map[string]int {
	used := map[string]int{}
	f, err := os.Open(conf.StatePath("run"))
	if err != nil {
		return used
	}
	defer f.Close()
	for sc := bufio.NewScanner(f); sc.Scan(); {
		var n int
		id := ""
		if _, err := fmt.Sscanf(sc.Text(), "%d %q", &n, &id); err == nil && n > 0 {
			used[id] = n
		}
	}
	return used
}

func saveUsed(used map[string]int, id string) error {
	used[id] += 2
	if used[id] > 40 { // let old habits fade
		for k := range used {
			used[k] /= 2
		}
	}
	var s strings.Builder
	for _, k := range slices.Sorted(func(yield func(string) bool) {
		for k, n := range used {
			if n > 0 && !yield(k) {
				return
			}
		}
	}) {
		fmt.Fprintf(&s, "%d %q\n", used[k], k)
	}
	p := conf.StatePath("run")
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return conf.WriteFile(p, []byte(s.String()))
}
