package apps

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/unra73d/x11-aura-go/internal/conf"
)

// --- the type of a file ---

type glob struct {
	weight  int
	mime    string
	pattern string
}

type mimeData struct {
	ext     map[string]glob // ".tar.gz" and the like, in lower case
	names   map[string]string
	globs   []glob
	parents map[string][]string
}

var mimes = sync.OnceValue(func() *mimeData {
	d := &mimeData{ext: map[string]glob{}, names: map[string]string{}, parents: map[string][]string{}}
	for _, dir := range slices.Backward(dataDirs()) {
		b, _ := os.ReadFile(filepath.Join(dir, "mime/globs2"))
		for _, l := range strings.Split(string(b), "\n") {
			f := strings.Split(l, ":")
			if len(f) < 3 || strings.HasPrefix(l, "#") {
				continue
			}
			w, _ := strconv.Atoi(f[0])
			g := glob{w, f[1], f[2]}
			rest, star := strings.CutPrefix(g.pattern, "*.")
			switch {
			case star && !strings.ContainsAny(rest, "*?["):
				k := "." + strings.ToLower(rest)
				if d.ext[k].weight <= w {
					d.ext[k] = g
				}
			case !strings.ContainsAny(g.pattern, "*?["):
				d.names[strings.ToLower(g.pattern)] = g.mime
			default:
				d.globs = append(d.globs, g)
			}
		}
		b, _ = os.ReadFile(filepath.Join(dir, "mime/subclasses"))
		for _, l := range strings.Split(string(b), "\n") {
			if c, p, ok := strings.Cut(l, " "); ok {
				d.parents[c] = append(d.parents[c], p)
			}
		}
	}
	return d
})

func dataDirs() (list []string) {
	for _, d := range appDirs() {
		list = append(list, filepath.Dir(d))
	}
	return list
}

// MimeByName guesses the type from the name alone; "" is unknown.
func MimeByName(name string) string {
	d := mimes()
	low := strings.ToLower(name)
	if m := d.names[low]; m != "" {
		return m
	}
	for i := 0; i < len(low); { // the longest ending wins: .tar.gz before .gz
		k := strings.IndexByte(low[i:], '.')
		if k < 0 {
			break
		}
		i += k
		if g, ok := d.ext[low[i:]]; ok {
			return g.mime
		}
		i++
	}
	for _, g := range d.globs {
		if ok, _ := filepath.Match(g.pattern, name); ok {
			return g.mime
		}
	}
	return ""
}

// Mime finds the type of a file, if needed from its first bytes.
func Mime(path string) string {
	i, err := os.Stat(path)
	if err != nil {
		return "application/octet-stream"
	}
	if i.IsDir() {
		return "inode/directory"
	}
	if m := MimeByName(filepath.Base(path)); m != "" {
		return m
	}
	if !i.Mode().IsRegular() {
		return "application/octet-stream"
	}
	if i.Size() == 0 {
		return "text/plain"
	}
	f, err := os.Open(path)
	if err != nil {
		return "application/octet-stream"
	}
	defer f.Close()
	b := make([]byte, 1024)
	n, _ := f.Read(b)
	return sniff(b[:n])
}

func sniff(b []byte) string {
	for _, m := range []struct{ head, mime string }{
		{"\x89PNG\r\n", "image/png"}, {"\xff\xd8\xff", "image/jpeg"}, {"GIF8", "image/gif"}, {"%PDF-", "application/pdf"},
		{"PK\x03\x04", "application/zip"}, {"\x1f\x8b", "application/gzip"}, {"\x7fELF", "application/x-executable"},
		{"OggS", "application/ogg"}, {"fLaC", "audio/flac"}, {"ID3", "audio/mpeg"}, {"\x1a\x45\xdf\xa3", "video/x-matroska"},
		{"SQLite format 3", "application/vnd.sqlite3"}, {"#!", "application/x-shellscript"},
	} {
		if bytes.HasPrefix(b, []byte(m.head)) {
			return m.mime
		}
	}
	for cut := 0; cut < 4 && cut < len(b); cut++ { // the end may split a character
		if utf8.Valid(b[:len(b)-cut]) && !bytes.ContainsRune(b, 0) {
			return "text/plain"
		}
	}
	return "application/octet-stream"
}

// ancestors lists a type and the more general ones, such as text/plain for a program source.
func ancestors(m string) (list []string) {
	add := func(s string) {
		if !slices.Contains(list, s) {
			list = append(list, s)
		}
	}
	add(m)
	for i := 0; i < len(list) && len(list) < 50; i++ {
		for _, p := range mimes().parents[list[i]] {
			add(p)
		}
	}
	if strings.HasPrefix(m, "text/") {
		add("text/plain")
	}
	return list
}

// --- which program opens it ---

// mimeappsFiles lists where choices are kept, the strongest first. In each folder a desktop can have its own.
func mimeappsFiles() (list []string) {
	add := func(dir string) {
		for _, d := range strings.Split(strings.ToLower(os.Getenv("XDG_CURRENT_DESKTOP")), ":") {
			if d != "" && !strings.Contains(d, "/") {
				list = append(list, filepath.Join(dir, d+"-mimeapps.list"))
			}
		}
		list = append(list, filepath.Join(dir, "mimeapps.list"))
	}
	add(conf.UserDir())
	add("/etc/xdg")
	for _, d := range appDirs() {
		add(d)
		list = append(list, filepath.Join(d, "defaults.list"))
	}
	return list
}

// section reads one key of one section of a file like mimeapps.list.
func section(data, name, key string) []string {
	in := false
	for _, l := range strings.Split(data, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "[") {
			in = l == "["+name+"]"
			continue
		}
		if k, v, ok := strings.Cut(l, "="); in && ok && strings.TrimSpace(k) == key {
			return strings.FieldsFunc(v, func(r rune) bool { return r == ';' || r == ' ' })
		}
	}
	return nil
}

// Handlers lists the programs that open a type, the usual one first.
func Handlers(mime string) (list []*App) {
	var files []string
	for _, f := range mimeappsFiles() {
		b, _ := os.ReadFile(f)
		files = append(files, string(b))
	}
	var caches []string
	for _, d := range appDirs() {
		b, _ := os.ReadFile(filepath.Join(d, "mimeinfo.cache"))
		caches = append(caches, string(b))
	}
	seen, removed := map[string]bool{}, map[string]bool{}
	add := func(ids []string) {
		for _, id := range ids {
			id = strings.TrimSuffix(id, ".desktop")
			if seen[id] || removed[id] {
				continue
			}
			seen[id] = true
			if a := Find(id); a != nil && !a.Hidden && a.Installed() {
				list = append(list, a)
			}
		}
	}
	for _, m := range ancestors(mime) {
		if m == "application/octet-stream" && m != mime {
			continue
		}
		for _, f := range files {
			for _, id := range section(f, "Removed Associations", m) {
				removed[strings.TrimSuffix(id, ".desktop")] = true
			}
		}
		for _, f := range files {
			add(section(f, "Default Applications", m))
		}
		for _, f := range files {
			add(section(f, "Added Associations", m))
		}
		for _, c := range caches {
			add(section(c, "MIME Cache", m))
		}
	}
	return list
}

// SetDefault makes a program the usual one for a type.
func SetDefault(mime, id string) error {
	path := filepath.Join(conf.UserDir(), "mimeapps.list")
	b, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return conf.WriteFile(path, []byte(withDefault(string(b), mime, id+".desktop")))
}

func withDefault(data, mime, file string) string {
	const head = "[Default Applications]"
	line := mime + "=" + file
	var out []string
	in, done := false, false
	for _, l := range strings.Split(strings.TrimRight(data, "\n"), "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "[") {
			if in && !done {
				out, done = append(out, line), true
			}
			in = t == head
		} else if k, _, ok := strings.Cut(t, "="); in && ok && strings.TrimSpace(k) == mime {
			if !done {
				out, done = append(out, line), true
			}
			continue
		}
		out = append(out, l)
	}
	if !done {
		if !in {
			if len(out) == 1 && out[0] == "" {
				out = nil
			}
			out = append(out, head)
		}
		out = append(out, line)
	}
	return strings.Join(out, "\n") + "\n"
}

// Open starts the app with files.
func (a *App) Open(paths []string, dir string) error {
	for _, args := range expandExec(a.Line, a, paths) {
		if a.Terminal {
			args = append([]string{Terminal, "-e"}, args...)
		}
		if err := Start(dir, args...); err != nil {
			return err
		}
	}
	return nil
}

// expandExec puts files into an Exec line. A program that takes only one file gives one command per file.
func expandExec(line string, a *App, paths []string) (cmds [][]string) {
	const mark = "\x00"
	// The codes are hidden from SplitExec, which drops them.
	words := SplitExec(strings.NewReplacer("%%", "%%", "%f", mark+"f", "%F", mark+"F", "%u", mark+"u", "%U", mark+"U", "%c", mark+"c", "%i", "", "%k", "").Replace(line))
	build := func(files []string) (args []string, used, many bool) {
		for _, w := range words {
			switch {
			case w == mark+"F" || w == mark+"U":
				args, used, many = append(args, files...), true, true
			case strings.Contains(w, mark+"f") || strings.Contains(w, mark+"u"):
				used = true
				if len(files) > 0 {
					w = strings.NewReplacer(mark+"f", files[0], mark+"u", files[0]).Replace(w)
					args = append(args, w)
				}
			default:
				args = append(args, strings.ReplaceAll(w, mark+"c", a.Name))
			}
		}
		return args, used, many
	}
	args, used, many := build(paths)
	if !used {
		return [][]string{append(args, paths...)}
	}
	if many || len(paths) < 2 {
		return [][]string{args}
	}
	for _, p := range paths {
		one, _, _ := build([]string{p})
		cmds = append(cmds, one)
	}
	return cmds
}
