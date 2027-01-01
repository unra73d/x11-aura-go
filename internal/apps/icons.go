package apps

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

// iconDir is a folder of a theme with icons of one size.
type iconDir struct {
	path string
	size int // 0 for any
}

type iconTheme struct {
	dirs    []iconDir
	parents []string
}

func iconRoots() []string {
	list := []string{filepath.Join(conf.Home(), ".icons")}
	for _, d := range dataDirs() {
		list = append(list, filepath.Join(d, "icons"))
	}
	return list
}

var (
	sizeName  = regexp.MustCompile(`^(\d+)(x\d+)?(@(\d)x?)?$`)
	themes    = map[string]*iconTheme{}
	themeLock sync.Mutex
)

// readTheme looks at the folders of a theme once. Themes are laid out as
// 48x48/apps or as apps/48, and both are found.
func readTheme(name string) *iconTheme {
	themeLock.Lock()
	t := themes[name]
	themeLock.Unlock()
	if t != nil {
		return t
	}
	t = readThemeDirs(name)
	themeLock.Lock()
	if old := themes[name]; old != nil {
		t = old
	} else {
		themes[name] = t
	}
	themeLock.Unlock()
	return t
}

func readThemeDirs(name string) *iconTheme {
	t := &iconTheme{}
	if name == "" || strings.ContainsAny(name, "/") {
		return t
	}
	for _, root := range iconRoots() {
		readThemeRoot(filepath.Join(root, name), t)
	}
	return t
}

func readThemeRoot(base string, t *iconTheme) {
	b, _ := os.ReadFile(filepath.Join(base, "index.theme"))
	for _, l := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(l), "Inherits="); ok && t.parents == nil {
			t.parents = strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' })
		}
	}
	outer, _ := os.ReadDir(base)
	for _, o := range outer {
		readThemeFolder(base, o.Name(), t)
	}
}

func readThemeFolder(base, outer string, t *iconTheme) {
	inner, _ := os.ReadDir(filepath.Join(base, outer))
	for _, i := range inner {
		if strings.Contains(i.Name(), ".") { // an icon, not a folder
			break
		}
		if size, known := themeSize(outer, i.Name()); known {
			t.dirs = append(t.dirs, iconDir{filepath.Join(base, outer, i.Name()), size})
		}
	}
}

func themeSize(outer, inner string) (int, bool) {
	size, known := 0, outer == "scalable" || inner == "scalable"
	for _, n := range []string{outer, inner} {
		if m := sizeName.FindStringSubmatch(n); m != nil {
			size, _ = strconv.Atoi(m[1])
			if k, err := strconv.Atoi(m[4]); err == nil {
				size *= k
			}
			known = true
		}
	}
	return size, known
}

// find returns the icon that needs the least scaling: a picture that is large
// enough, or else a drawing, or else the largest picture.
func (t *iconTheme) find(name string, size int) string {
	small, smallSize, large, largeSize, drawing, drawingSize := "", 0, "", 0, "", 0
	for _, d := range t.dirs {
		if p := filepath.Join(d.path, name+".png"); d.size > 0 && conf.Exists(p) {
			if d.size >= size && (large == "" || d.size < largeSize) {
				large, largeSize = p, d.size
			} else if d.size < size && d.size > smallSize {
				small, smallSize = p, d.size
			}
		} else if p := filepath.Join(d.path, name+".svg"); conf.Exists(p) {
			// The drawing for the nearest size has the right amount of detail.
			far := func(n int) int {
				if n == 0 {
					n = 64
				}
				return max(n-size, size-n)
			}
			if drawing == "" || far(d.size) < far(drawingSize) {
				drawing, drawingSize = p, d.size
			}
		}
	}
	switch {
	case large != "" && (largeSize <= size*2 || drawing == ""):
		return large
	case drawing != "":
		return drawing
	}
	return small
}

// FindIcon resolves an icon name to a PNG or SVG file for a size.
func FindIcon(name, theme string, size int) string {
	if name == "" {
		return ""
	}
	if filepath.IsAbs(name) {
		return name
	}
	if strings.Contains(name, "/") {
		return ""
	}
	name = strings.TrimSuffix(strings.TrimSuffix(name, ".png"), ".svg")
	for _, d := range []string{filepath.Join(conf.Dir(), "icons"), filepath.Join(conf.Home(), ".icons"), filepath.Join(conf.DataDir(), "icons")} {
		for _, ext := range []string{".png", ".svg"} {
			if p := filepath.Join(d, name+ext); conf.Exists(p) {
				return p
			}
		}
	}
	return ThemeIcon(name, theme, size)
}

// ThemeIcon does not look at the user's own icons for single programs. One of them may be called "folder", and
// folders would look unlike the rest of the theme.
func ThemeIcon(name, theme string, size int) string {
	chain := []string{theme}
	for i := 0; i < len(chain) && len(chain) < 20; i++ {
		for _, p := range readTheme(chain[i]).parents {
			if !slices.Contains(chain, p) {
				chain = append(chain, p)
			}
		}
	}
	// hicolor is where programs put their own icons. Adwaita has the common ones, if it is installed.
	chain = append(slices.DeleteFunc(chain, func(s string) bool { return s == "hicolor" }), "hicolor", "Adwaita")
	names := []string{name}
	if strings.HasPrefix(name, "aura-") { // our own have a variant for light themes
		if t, _ := conf.LoadTheme(); t.Light() {
			names = []string{name + "-light", name}
		}
	}
	for _, n := range names {
		for _, t := range chain {
			if p := readTheme(t).find(n, size); p != "" {
				return p
			}
		}
	}
	for _, ext := range []string{".png", ".svg"} {
		if p := filepath.Join("/usr/share/pixmaps", name+ext); conf.Exists(p) {
			return p
		}
	}
	return ""
}

// ForgetIcons makes the themes be read again, after something was installed.
func ForgetIcons() {
	themeLock.Lock()
	themes = map[string]*iconTheme{}
	themeLock.Unlock()
}
