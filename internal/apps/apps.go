// Package apps finds and starts installed programs.
package apps

import (
	"bufio"
	"cmp"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

// App is the part of a .desktop file that Aura needs.
type App struct {
	ID, Name, Icon, WMClass, Dir string
	Exec                         []string // without the places for files
	Line                         string   // Exec as it is in the file
	Terminal                     bool

	Local             string // the name in the user's language
	Generic, TryExec  string
	Keywords          []string
	Hidden, NoDisplay bool
	OnlyIn, NotIn     []string
	NoAutostart       bool
}

func appDirs() []string {
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		data = filepath.Join(conf.Home(), ".local/share")
	}
	sys := os.Getenv("XDG_DATA_DIRS")
	if sys == "" {
		sys = "/usr/local/share:/usr/share"
	}
	dirs := []string{filepath.Join(data, "applications")}
	for _, d := range filepath.SplitList(sys) {
		dirs = append(dirs, filepath.Join(d, "applications"))
	}
	return dirs
}

func Read(path string) *App {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	a := &App{ID: strings.TrimSuffix(filepath.Base(path), ".desktop")}
	sc := bufio.NewScanner(f)
	in, rank := false, 0
	langs := languages()
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "[") {
			in = line == "[Desktop Entry]"
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !in || !ok {
			continue
		}
		v = strings.TrimSpace(v)
		k = strings.TrimSpace(k)
		if l, ok := strings.CutPrefix(k, "Name["); ok {
			if i := slices.Index(langs, strings.TrimSuffix(l, "]")); i >= 0 && len(langs)-i > rank {
				a.Local, rank = v, len(langs)-i
			}
			continue
		}
		list := func() []string { return strings.FieldsFunc(v, func(r rune) bool { return r == ';' }) }
		switch k {
		case "Name":
			a.Name = v
		case "GenericName":
			a.Generic = v
		case "Keywords":
			a.Keywords = list()
		case "TryExec":
			a.TryExec = v
		case "Hidden":
			a.Hidden = v == "true"
		case "NoDisplay":
			a.NoDisplay = v == "true"
		case "OnlyShowIn":
			a.OnlyIn = list()
		case "NotShowIn":
			a.NotIn = list()
		case "X-GNOME-Autostart-enabled":
			a.NoAutostart = v == "false"
		case "Icon":
			a.Icon = v
		case "StartupWMClass":
			a.WMClass = v
		case "Path":
			a.Dir = v
		case "Terminal":
			a.Terminal = v == "true"
		case "Exec":
			a.Exec, a.Line = SplitExec(v), v
		}
	}
	if len(a.Exec) == 0 && !a.Hidden {
		return nil
	}
	if a.Local == "" {
		a.Local = a.Name
	}
	return a
}

// languages lists what to look for in Name[...], the best match first.
func languages() (list []string) {
	l := cmp.Or(os.Getenv("LC_ALL"), os.Getenv("LC_MESSAGES"), os.Getenv("LANG"))
	l, _, _ = strings.Cut(l, ".")
	l, _, _ = strings.Cut(l, "@")
	if l == "" || l == "C" || l == "POSIX" {
		return nil
	}
	list = append(list, l)
	if short, _, ok := strings.Cut(l, "_"); ok {
		list = append(list, short)
	}
	return list
}

// Fits reports whether the app is meant for this desktop and is installed.
func (a *App) Fits() bool {
	if a.Hidden {
		return false
	}
	here := strings.Split(os.Getenv("XDG_CURRENT_DESKTOP"), ":")
	in := func(list []string) bool {
		return slices.ContainsFunc(list, func(d string) bool { return slices.Contains(here, d) })
	}
	if (len(a.OnlyIn) > 0 && !in(a.OnlyIn)) || in(a.NotIn) {
		return false
	}
	return a.Installed()
}

func (a *App) Installed() bool {
	if a.TryExec == "" {
		return true
	}
	_, err := exec.LookPath(a.TryExec)
	return err == nil
}

// All lists the programs to show in a menu, by name. A file in an earlier
// folder replaces the one with the same ID in a later folder.
func All() (list []*App) {
	seen := map[string]bool{}
	for _, d := range appDirs() {
		filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() || !strings.HasSuffix(p, ".desktop") {
				return nil
			}
			rel, _ := filepath.Rel(d, p)
			id := strings.ReplaceAll(strings.TrimSuffix(rel, ".desktop"), "/", "-")
			if seen[id] {
				return nil
			}
			seen[id] = true
			if a := Read(p); a != nil && !a.NoDisplay && a.Fits() {
				a.ID = id
				list = append(list, a)
			}
			return nil
		})
	}
	slices.SortFunc(list, func(a, b *App) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Local), strings.ToLower(b.Local)), strings.Compare(a.ID, b.ID))
	})
	return list
}

// SplitExec splits an Exec line into arguments and drops the %u-like field codes.
func SplitExec(s string) (args []string) {
	var cur strings.Builder
	quoted, has := false, false
	flush := func() {
		if has {
			args = append(args, cur.String())
		}
		cur.Reset()
		has = false
	}
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '"':
			quoted, has = !quoted, true
		case c == '\\' && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
			has = true
		case c == '%' && i+1 < len(s):
			i++
			if s[i] == '%' {
				cur.WriteByte('%')
				has = true
			}
		case c == ' ' && !quoted:
			flush()
		default:
			cur.WriteByte(c)
			has = true
		}
	}
	flush()
	return args
}

func Find(name string) *App {
	if filepath.IsAbs(conf.Expand(name)) {
		return Read(conf.Expand(name))
	}
	name = strings.TrimSuffix(name, ".desktop") + ".desktop"
	for _, d := range appDirs() {
		if a := Read(filepath.Join(d, name)); a != nil {
			return a
		}
		if i := strings.IndexByte(name, '-'); i > 0 { // kde-x.desktop can be kde/x.desktop
			if a := Read(filepath.Join(d, name[:i], name[i+1:])); a != nil {
				a.ID = strings.TrimSuffix(name, ".desktop")
				return a
			}
		}
	}
	return nil
}

var envAssign = regexp.MustCompile(`^\w+=`)

func (a *App) binary() string {
	for _, x := range a.Exec {
		if x == "env" || envAssign.MatchString(x) {
			continue
		}
		return filepath.Base(x)
	}
	return ""
}

// Score rates how well the app fits a window's WM_CLASS; 0 is no match.
func (a *App) Score(instance, class string) int {
	for i, key := range []string{a.WMClass, a.ID, a.binary()} {
		if key != "" && (strings.EqualFold(key, class) || strings.EqualFold(key, instance)) {
			return 3 - i
		}
	}
	return 0
}

// ForWindow searches every installed .desktop file.
func ForWindow(instance, class string) (best *App) {
	top := 0
	for _, d := range appDirs() {
		files, _ := filepath.Glob(filepath.Join(d, "*.desktop"))
		for _, f := range files {
			if a := Read(f); a != nil {
				if s := a.Score(instance, class); s > top {
					best, top = a, s
				}
			}
		}
	}
	return best
}

func (a *App) Launch() error {
	args := a.Exec
	if a.Terminal {
		args = append([]string{"x-terminal-emulator", "-e"}, args...)
	}
	return Start(a.Dir, args...)
}

var sizeDir = regexp.MustCompile(`/(\d+)x\d+/`)

// FindIcon resolves an icon name to a PNG no smaller than size when possible.
func FindIcon(name, theme string, size int) string {
	if name == "" {
		return ""
	}
	if filepath.IsAbs(name) {
		return name
	}
	name = strings.TrimSuffix(name, ".png")
	local := filepath.Join(conf.Home(), ".local/share/icons")
	user := filepath.Join(conf.Home(), ".icons")
	for _, d := range []string{filepath.Join(conf.Dir(), "icons"), user, local} {
		if p := filepath.Join(d, name+".png"); Exists(p) {
			return p
		}
	}
	for _, t := range []string{theme, "hicolor"} {
		best, bestSize := "", 0
		for _, root := range []string{user, local, "/usr/local/share/icons", "/usr/share/icons"} {
			files, _ := filepath.Glob(filepath.Join(root, t, "*x*", "*", name+".png"))
			for _, f := range files {
				m := sizeDir.FindStringSubmatch(f)
				if m == nil {
					continue
				}
				n, _ := strconv.Atoi(m[1])
				if best == "" || (bestSize < size && n > bestSize) || (n >= size && n < bestSize) {
					best, bestSize = f, n
				}
			}
		}
		if best != "" {
			return best
		}
	}
	if p := filepath.Join("/usr/share/pixmaps", name+".png"); Exists(p) {
		return p
	}
	return ""
}

func Exists(p string) bool { _, err := os.Stat(p); return err == nil }
